package cfgyaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"go.yaml.in/yaml/v4"
)

// Parser is the YAML parser, for ".yaml" and ".yml" files. Saving patches the file
// in place, so comments and key order survive.
var Parser cfgfile.Parser = parser{}

type parser struct{}

// [parser] implements [cfgfile.Parser]
var _ cfgfile.Parser = parser{}

// [parser] implements [cfgfile.Patcher]
var _ cfgfile.Patcher = parser{}

func (parser) Extensions() []string {
	return []string{".yaml", ".yml"}
}

func (parser) Decode(data []byte) (map[string]any, error) {
	root, err := parse(data)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := root.Decode(&doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// parse reads the one document in data. A file of several documents is an error,
// since writing back only the first would drop the others.
func parse(data []byte) (*yaml.Node, error) {
	d := yaml.NewDecoder(bytes.NewReader(data))
	var root yaml.Node
	if err := d.Decode(&root); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	var next yaml.Node
	if err := d.Decode(&next); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("more than one document")
	}
	return &root, nil
}

func (parser) Encode(doc map[string]any) ([]byte, error) {
	return yaml.Dump(doc, yaml.WithIndent(2))
}

// Patch edits orig as a node tree: it replaces or adds the set values, removes the
// unset ones and the mappings they leave empty, and keeps everything else. The
// indent, sequence style, blank lines and line endings of orig are kept too.
func (parser) Patch(orig []byte, c cfg.Changes) ([]byte, error) {
	parsed, err := parse(orig)
	if err != nil {
		return nil, err
	}
	root := *parsed
	if root.Kind == 0 {
		root = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	m := root.Content[0]
	if m.Kind == yaml.ScalarNode && m.Tag == "!!null" {
		m = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", HeadComment: m.HeadComment, FootComment: m.FootComment}
		root.Content[0] = m
	}
	if m.Kind != yaml.MappingNode {
		return nil, errors.New("top level is not a mapping")
	}
	marked := blankAbove(orig, &root)
	aliased := map[*yaml.Node]bool{}
	eachNode(&root, func(n *yaml.Node) {
		if n.Kind == yaml.AliasNode {
			aliased[n.Alias] = true
		}
	})
	for _, path := range c.Unset {
		if err := remove(m, strings.Split(path, "."), aliased); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	for _, path := range slices.Sorted(maps.Keys(c.Set)) {
		if err := put(m, strings.Split(path, "."), c.Set[path]); err != nil {
			return nil, err
		}
	}
	out, err := yaml.Dump(&root, styleOf(orig)...)
	if err != nil {
		return nil, err
	}
	return restoreBlanks(out, &root, marked), nil
}

// put sets the value at keys below the mapping m, adding keys and mappings as
// needed and keeping the comments and quoting of a replaced scalar.
func put(m *yaml.Node, keys []string, v any) error {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != keys[0] {
			continue
		}
		old := m.Content[i+1]
		if len(keys) > 1 {
			switch {
			case old.Kind == yaml.AliasNode && old.Alias.Kind == yaml.MappingNode:
				// own copy, so the inherited keys stay and the anchor is untouched
				c := deepCopy(old.Alias)
				c.Anchor, c.LineComment = "", old.LineComment
				m.Content[i+1] = c
			case old.Kind != yaml.MappingNode:
				m.Content[i+1] = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			}
			return put(m.Content[i+1], keys[1:], v)
		}
		n, err := node(v)
		if err != nil {
			return err
		}
		n.HeadComment, n.LineComment, n.FootComment = old.HeadComment, old.LineComment, old.FootComment
		n.Anchor = old.Anchor
		if n.Kind == yaml.ScalarNode && old.Kind == yaml.ScalarNode && n.Tag == "!!str" && old.Tag == "!!str" {
			n.Style = old.Style
		}
		m.Content[i+1] = n
		return nil
	}
	key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: keys[0]}
	if len(keys) > 1 {
		sub := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		m.Content = append(m.Content, key, sub)
		return put(sub, keys[1:], v)
	}
	n, err := node(v)
	if err != nil {
		return err
	}
	m.Content = append(m.Content, key, n)
	return nil
}

// remove deletes the value at keys below the mapping m, and the mappings that
// leaves empty. It refuses to delete a node an alias points to.
func remove(m *yaml.Node, keys []string, aliased map[*yaml.Node]bool) error {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != keys[0] {
			continue
		}
		sub := m.Content[i+1]
		if len(keys) > 1 {
			if sub.Kind != yaml.MappingNode {
				return nil
			}
			if err := remove(sub, keys[1:], aliased); err != nil {
				return err
			}
			if len(sub.Content) > 0 {
				return nil
			}
		}
		inUse := false
		eachNode(sub, func(n *yaml.Node) { inUse = inUse || aliased[n] })
		if inUse {
			return errors.New("an alias still refers to it")
		}
		m.Content = slices.Delete(m.Content, i, i+2)
		return nil
	}
	return nil
}

// eachNode calls fn for n and every node below it.
func eachNode(n *yaml.Node, fn func(*yaml.Node)) {
	fn(n)
	for _, c := range n.Content {
		eachNode(c, fn)
	}
}

func deepCopy(n *yaml.Node) *yaml.Node {
	c := *n
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, e := range n.Content {
		c.Content[i] = deepCopy(e)
	}
	return &c
}

func node(v any) (*yaml.Node, error) {
	n := new(yaml.Node)
	if err := n.Encode(v); err != nil {
		return nil, err
	}
	return n, nil
}

var (
	indentRe = regexp.MustCompile(`(?m)^[^\s#-][^\r\n]*:[ \t]*\r?\n( +)[^\s#-]`)
	seqRe    = regexp.MustCompile(`(?m)^( *)[^\s#-][^\r\n]*:[ \t]*\r?\n( *)- `)
)

// styleOf reads the indent, sequence style and line endings orig uses.
func styleOf(orig []byte) []yaml.Option {
	indent := 2
	if m := indentRe.FindSubmatch(orig); m != nil && len(m[1]) >= 2 && len(m[1]) <= 9 {
		indent = len(m[1])
	}
	opts := []yaml.Option{yaml.WithIndent(indent)}
	if m := seqRe.FindSubmatch(orig); m != nil {
		opts = append(opts, yaml.WithCompactSeqIndent(len(m[1]) == len(m[2])))
	}
	if bytes.Contains(orig, []byte("\r\n")) {
		opts = append(opts, yaml.WithLineBreak(yaml.LineBreakCRLN))
	}
	return opts
}
