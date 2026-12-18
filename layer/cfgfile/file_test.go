package cfgfile_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/jannes-dailidow/go-cfg/parser/cfgjson"
)

type config struct {
	Theme string
	Port  int
	Tags  []string
}

var C = cfg.Fields[config]()

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := cfgjson.Parser.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func load(t *testing.T, f cfgfile.File, opts ...cfg.Option) *cfg.Result[config] {
	t.Helper()
	r, err := cfg.New[config]().Defaults(config{Port: 8080}).Layer("user", f, opts...).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestMissingAndEmptyFilesAreEmptyLayers(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.json")
	for _, path := range []string{missing, writeFile(t, "empty.json", " \n"), cfgfile.InDir("", "c.json")} {
		if r := load(t, cfgfile.New(path, cfgjson.Parser)); r.Value().Port != 8080 {
			t.Fatalf("%s: %+v", path, r.Value())
		}
	}
	for _, path := range []string{missing, ""} {
		_, err := cfg.New[config]().Layer("user", cfgfile.New(path, cfgjson.Parser).Required()).Load(t.Context())
		if le, ok := errors.AsType[*cfg.LayerError](err); !ok || le.Layer != "user" {
			t.Fatalf("required %q: %v", path, err)
		}
		if path == missing && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("required missing file: %v", err)
		}
	}
}

func TestABrokenFileNamesItself(t *testing.T) {
	broken := writeFile(t, "broken.json", `{"port": `)
	_, err := cfg.New[config]().Layer("user", cfgfile.New(broken, cfgjson.Parser)).Load(t.Context())
	if !strings.Contains(err.Error(), "broken.json") {
		t.Fatalf("error %v", err)
	}
}

func TestAutoPicksTheParserByExtension(t *testing.T) {
	path := writeFile(t, "c.JSON", `{"theme": "dark"}`)
	if r := load(t, cfgfile.Auto(path, cfgjson.Parser)); r.Value().Theme != "dark" {
		t.Fatalf("%+v", r.Value())
	}
	dir := t.TempDir()
	for _, other := range []string{writeFile(t, "c.ini", `theme=dark`), filepath.Join(dir, "missing.ini"), filepath.Join(dir, "config")} {
		if _, err := cfg.New[config]().Layer("user", cfgfile.Auto(other, cfgjson.Parser)).Load(t.Context()); err == nil {
			t.Fatalf("%s: unclaimed extension accepted", other)
		}
	}
}

func TestSaveAppliesChangesToTheFileAsItIsNow(t *testing.T) {
	user := writeFile(t, "user.json", `{"theme": "dark"}`)
	r := load(t, cfgfile.New(user, cfgjson.Parser), cfg.Writable())
	if err := os.WriteFile(user, []byte(`{"theme": "dark", "port": 9, "plugin": {"x": 1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("user", &C.Tags, []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"theme": "dark", "port": int64(9), "tags": []any{"a"}, "plugin": map[string]any{"x": int64(1)}}
	if got := readJSON(t, user); !reflect.DeepEqual(got, want) {
		t.Fatalf("file %v", got)
	}
}

func TestSaveCreatesTheFileAndItsDirectory(t *testing.T) {
	user := filepath.Join(t.TempDir(), "sub", "dir", "user.json")
	r := load(t, cfgfile.New(user, cfgjson.Parser), cfg.Writable())
	if err := r.Set("user", &C.Port, 1); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := readJSON(t, user); !reflect.DeepEqual(got, map[string]any{"port": int64(1)}) {
		t.Fatalf("file %v", got)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(user); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", fi.Mode())
		}
	}
}

func TestSaveFailsForAnEmptyPathOrABlockedDirectory(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	for _, path := range []string{filepath.Join(blocker, "user.json"), ""} {
		r := load(t, cfgfile.New(path, cfgjson.Parser), cfg.Writable())
		if err := os.WriteFile(blocker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := r.Set("user", &C.Theme, "x"); err != nil {
			t.Fatal(err)
		}
		if err := r.Save(t.Context()); err == nil || !r.Pending() {
			t.Fatalf("%q: saved: %v", path, err)
		}
	}
}

// patchJSON is the JSON parser, counting its patches.
type patchJSON struct {
	cfgfile.Parser
	calls *int
}

func (p patchJSON) Patch(orig []byte, c cfg.Changes) ([]byte, error) {
	*p.calls++
	doc, err := p.Decode(orig)
	if err != nil {
		return nil, err
	}
	cfg.ApplyChanges(doc, c)
	b, err := json.Marshal(doc)
	return append(bytes.TrimSpace(b), '\n'), err
}

func TestSavePatchesThroughAPatcher(t *testing.T) {
	calls := 0
	user := writeFile(t, "user.json", `{"theme": "dark"}`)
	r := load(t, cfgfile.New(user, patchJSON{cfgjson.Parser, &calls}), cfg.Writable())
	if err := r.Set("user", &C.Tags, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(user)
	if calls != 1 || string(data) != `{"tags":["a","b"],"theme":"dark"}`+"\n" {
		t.Fatalf("calls %d, file %s", calls, data)
	}
}

func TestSaveWritesThroughASymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.json")
	link := filepath.Join(dir, "link.json")
	if err := os.WriteFile(target, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	r := load(t, cfgfile.New(link, cfgjson.Parser), cfg.Writable())
	if err := r.Set("user", &C.Theme, "x"); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link replaced: %v", err)
	}
	if got := readJSON(t, target); got["theme"] != "x" {
		t.Fatalf("target %v", got)
	}
}

func TestPermSetsTheModeOfANewFileOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	dir := t.TempDir()
	fresh := filepath.Join(dir, "new.json")
	old := writeFile(t, "old.json", `{}`)
	for path, want := range map[string]os.FileMode{fresh: 0o644, old: 0o600} {
		r := load(t, cfgfile.New(path, cfgjson.Parser).Perm(0o644), cfg.Writable())
		if err := r.Set("user", &C.Theme, "x"); err != nil {
			t.Fatal(err)
		}
		if err := r.Save(t.Context()); err != nil {
			t.Fatal(err)
		}
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: mode %v, want %v", path, fi.Mode(), want)
		}
	}
}

func TestANilParserIsALoadError(t *testing.T) {
	path := writeFile(t, "c.json", `{}`)
	for name, f := range map[string]cfgfile.File{
		"nil":  cfgfile.New(path, nil),
		"auto": cfgfile.Auto(path, nil),
	} {
		if _, err := cfg.New[config]().Layer("f", f).Load(t.Context()); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

// goValues decodes to Go values that are not plain yet.
type goValues struct{ cfgfile.Parser }

func (goValues) Decode([]byte) (map[string]any, error) {
	return map[string]any{"port": 7, "tags": []string{"a", "b"}, "theme": map[any]any{1: "x"}, "other": map[any]any{80: "http"}}, nil
}

func TestDecodedGoValuesAreMadePlainOneByOne(t *testing.T) {
	path := writeFile(t, "c.json", `{}`)
	r, err := cfg.New[config]().Layer("user", cfgfile.New(path, goValues{cfgjson.Parser})).Load(t.Context())
	if le, ok := errors.AsType[*cfg.LayerError](err); !ok || le.Path != "theme" {
		t.Fatalf("error %v", err)
	}
	if c := r.Value(); c.Port != 7 || strings.Join(c.Tags, "|") != "a|b" {
		t.Fatalf("%+v", c)
	}
}
