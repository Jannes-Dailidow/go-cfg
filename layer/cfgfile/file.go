package cfgfile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	cfg "github.com/jannes-dailidow/go-cfg"
)

// Parser turns file contents into a document and back.
type Parser interface {
	// Extensions are the file extensions the parser reads, like ".yaml", for
	// [Auto].
	Extensions() []string
	// Decode parses data into nested maps. Values may be any Go values a
	// [cfg.Layer] may return, like int or time.Time.
	Decode(data []byte) (map[string]any, error)
	// Encode renders a document of plain values.
	Encode(doc map[string]any) ([]byte, error)
}

// Patcher is a parser that can edit a file in place, keeping what it does not
// touch, like comments and key order. A file whose parser is no Patcher is
// rewritten whole.
type Patcher interface {
	Patch(orig []byte, c cfg.Changes) ([]byte, error)
}

// File is a layer read from one file. A missing or empty file, or an empty path, is
// an empty layer unless the file is [File.Required]. Its methods return a changed
// copy.
type File struct {
	path     string
	parsers  []Parser
	auto     bool
	required bool
	perm     fs.FileMode
}

// [File] implements [cfg.Saver]
var _ cfg.Saver = File{}

// New returns the layer for the file at path, read with p.
func New(path string, p Parser) File {
	return File{path, []Parser{p}, false, false, 0o600}
}

// Auto returns the layer for the file at path, read with the parser among parsers
// that claims its extension. A path no parser claims fails to load, even when the
// file is missing.
//
//	cfgfile.Auto(path, cfgjson.Parser, cfgyaml.Parser, cfgtoml.Parser)
func Auto(path string, parsers ...Parser) File {
	return File{path, slices.Clone(parsers), true, false, 0o600}
}

// Required makes a missing file, or an empty path, an error.
func (f File) Required() File {
	f.required = true
	return f
}

// Perm sets the mode a new file is created with, 0o600 by default. An existing file
// keeps its mode.
func (f File) Perm(perm fs.FileMode) File {
	f.perm = perm
	return f
}

var errNoPath = errors.New("no file path")

func (f File) parser() (Parser, error) {
	if !f.auto {
		if len(f.parsers) == 0 || f.parsers[0] == nil {
			return nil, fmt.Errorf("%s: no parser", f.path)
		}
		return f.parsers[0], nil
	}
	ext := strings.ToLower(filepath.Ext(f.path))
	for _, p := range f.parsers {
		if p != nil && slices.Contains(p.Extensions(), ext) {
			return p, nil
		}
	}
	return nil, fmt.Errorf("%s: no parser for %q", f.path, ext)
}

// Load reads the file; a missing or empty file is an empty layer.
func (f File) Load(context.Context, *cfg.Schema) (map[string]any, error) {
	return f.read()
}

// read decodes the file, giving an empty document for a missing or empty one.
func (f File) read() (map[string]any, error) {
	if f.path == "" {
		if f.required {
			return nil, errNoPath
		}
		return map[string]any{}, nil
	}
	p, err := f.parser()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) && !f.required {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, nil
	}
	doc, err := p.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.path, err)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	return doc, nil
}

// Save applies c to the file as it is now. A parser that is a [Patcher] edits it in
// place; others decode it, apply c and encode it whole. The write is atomic, keeps
// the mode of an existing file and goes through a symlink.
func (f File) Save(_ context.Context, c cfg.Changes) error {
	if f.path == "" {
		return errNoPath
	}
	p, err := f.parser()
	if err != nil {
		return err
	}
	orig, err := os.ReadFile(f.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var data []byte
	if pt, ok := p.(Patcher); ok && len(bytes.TrimSpace(orig)) > 0 {
		data, err = pt.Patch(orig, c)
	} else {
		data, err = rewrite(p, orig, c)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}
	return writeAtomic(f.path, data, f.perm)
}

func rewrite(p Parser, orig []byte, c cfg.Changes) ([]byte, error) {
	doc := map[string]any{}
	if len(bytes.TrimSpace(orig)) > 0 {
		var err error
		if doc, err = p.Decode(orig); err != nil {
			return nil, err
		}
		if doc == nil {
			doc = map[string]any{}
		}
	}
	cfg.ApplyChanges(doc, c)
	return p.Encode(doc)
}

// writeAtomic replaces path with data through a temporary file in the same
// directory, creating the directory if needed. A symlink is written through, so
// the link stays.
func writeAtomic(path string, data []byte, perm fs.FileMode) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	err = errors.Join(werr, f.Chmod(perm), f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}
