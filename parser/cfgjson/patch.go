package cfgjson

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	cfg "github.com/jannes-dailidow/go-cfg"
)

// node is a value as written. An object a change reaches is dirty and laid out
// again from its members; everything else is copied as it was.
type node struct {
	raw     jsontext.Value
	members []member
	dirty   bool
}

// member is a name, with its quoted form as written for one that was read.
type member struct {
	name   string
	quoted jsontext.Value
	val    *node
}

// layout is how the file writes what Patch has to write itself.
type layout struct {
	nl, indent, colon, comma string
}

// Patch edits orig in place: it replaces or adds the set values, removes the unset
// ones and the objects they leave empty, and keeps everything else byte for byte.
// An object it changes keeps its key order and is laid out in the file's style.
func (p parser) Patch(orig []byte, c cfg.Changes) ([]byte, error) {
	d := jsontext.NewDecoder(bytes.NewReader(orig), p.opts...)
	if d.PeekKind() != '{' {
		if _, err := d.ReadToken(); err != nil {
			return nil, err
		}
		return nil, errNotObject
	}
	raw, err := d.ReadValue()
	if err != nil {
		return nil, err
	}
	raw = bytes.Clone(raw)
	if _, err := d.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errors.New("data after the document")
	}
	root, err := p.parse(raw)
	if err != nil {
		return nil, err
	}
	lay := p.layoutOf(orig)
	for _, path := range c.Unset {
		remove(root, strings.Split(path, "."))
	}
	for _, path := range slices.Sorted(maps.Keys(c.Set)) {
		v, err := json.Marshal(c.Set[path], p.optsWith(jsontext.Multiline(false),
			jsontext.SpaceAfterColon(lay.colon != ":"), jsontext.SpaceAfterComma(lay.comma != ","))...)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		put(root, strings.Split(path, "."), v)
	}
	body := bytes.TrimLeft(orig, " \t\r\n")
	out := slices.Clip(orig[:len(orig)-len(body)])
	out = lay.write(out, root, 0, true)
	return append(out, body[len(bytes.TrimRight(body, " \t\r\n")):]...), nil
}

// parse splits an object into its members, keeping each as written.
func (p parser) parse(raw jsontext.Value) (*node, error) {
	n := &node{raw, nil, false}
	if raw.Kind() != '{' {
		return n, nil
	}
	d := jsontext.NewDecoder(bytes.NewReader(raw), p.opts...)
	if _, err := d.ReadToken(); err != nil {
		return nil, err
	}
	n.members = []member{}
	for d.PeekKind() != '}' {
		quoted, err := d.ReadValue()
		if err != nil {
			return nil, err
		}
		quoted = bytes.Clone(quoted)
		name, err := jsontext.AppendUnquote(nil, quoted)
		if err != nil {
			return nil, err
		}
		v, err := d.ReadValue()
		if err != nil {
			return nil, err
		}
		child, err := p.parse(bytes.Clone(v))
		if err != nil {
			return nil, err
		}
		n.members = append(n.members, member{string(name), quoted, child})
	}
	return n, nil
}

// layoutOf reads the file's line ending, indent and spacing. What the file does
// not show, the parser's own style gives, and an inline list ", ".
func (p parser) layoutOf(orig []byte) layout {
	lay := layout{"\n", "", ":", ", "}
	if probe, err := p.Encode(map[string]any{"a": []any{0, 0}}); err == nil {
		lay = layoutIn(probe, lay)
	}
	return layoutIn(orig, lay)
}

// layoutIn is lay with what data shows instead.
func layoutIn(data []byte, lay layout) layout {
	if bytes.Contains(data, []byte("\r\n")) {
		lay.nl = "\r\n"
	}
	colon, comma := spacing(data)
	if colon != "" {
		lay.colon = colon
	}
	if comma != "" {
		lay.comma = comma
	}
	if in := indentOf(data); in != "" {
		lay.indent = in
	}
	return lay
}

// spacing is how data spaces its first colon and first inline comma outside
// strings, "" for what it has none of.
func spacing(data []byte) (string, string) {
	colon, comma := "", ""
	inStr, esc := false, false
	for i, b := range data {
		switch {
		case inStr && esc:
			esc = false
		case inStr:
			esc, inStr = b == '\\', b != '"'
		case b == '"':
			inStr = true
		case i+1 == len(data):
		case b == ':' && colon == "":
			colon = ":"
			if data[i+1] == ' ' {
				colon = ": "
			}
		case b == ',' && comma == "" && data[i+1] != '\n' && data[i+1] != '\r':
			comma = ","
			if data[i+1] == ' ' {
				comma = ", "
			}
		}
		if colon != "" && comma != "" {
			break
		}
	}
	return colon, comma
}

// indentOf is the leading whitespace of the first indented line.
func indentOf(data []byte) string {
	for line := range bytes.Lines(bytes.TrimSpace(data)) {
		line = bytes.TrimRight(line, "\r\n")
		if trimmed := bytes.TrimLeft(line, " \t"); len(trimmed) > 0 && len(trimmed) < len(line) {
			return string(line[:len(line)-len(trimmed)])
		}
	}
	return ""
}

// write appends n at depth. A dirty object spans lines as it did; a new one as its
// parent does.
func (lay layout) write(out []byte, n *node, depth int, multi bool) []byte {
	if !n.dirty {
		return append(out, n.raw...)
	}
	if n.raw != nil {
		multi = bytes.Contains(n.raw, []byte("\n"))
	}
	if len(n.members) == 0 {
		return append(out, "{}"...)
	}
	out = append(out, '{')
	for i, m := range n.members {
		switch {
		case i > 0 && multi:
			out = append(out, ',')
		case i > 0:
			out = append(out, lay.comma...)
		}
		if multi {
			out = append(out, lay.nl+strings.Repeat(lay.indent, depth+1)...)
		}
		if m.quoted != nil {
			out = append(out, m.quoted...)
		} else {
			out, _ = jsontext.AppendQuote(out, m.name)
		}
		out = append(out, lay.colon...)
		out = lay.write(out, m.val, depth+1, multi)
	}
	if multi {
		out = append(out, lay.nl+strings.Repeat(lay.indent, depth)...)
	}
	return append(out, '}')
}

// put sets raw at keys below the object n, adding members and objects as needed.
// Of repeated names the last counts, as it does when the file is read.
func put(n *node, keys []string, raw jsontext.Value) {
	n.dirty = true
	i := last(n, keys[0])
	if i < 0 {
		n.members = append(n.members, member{keys[0], nil, &node{nil, []member{}, true}})
		i = len(n.members) - 1
	}
	if len(keys) == 1 {
		n.members[i].val = &node{raw, nil, false}
		return
	}
	if n.members[i].val.members == nil {
		n.members[i].val = &node{nil, []member{}, true}
	}
	put(n.members[i].val, keys[1:], raw)
}

// remove deletes keys below the object n, every repeat of the last name, and
// objects it leaves empty, and reports whether it removed anything.
func remove(n *node, keys []string) bool {
	i := last(n, keys[0])
	if i < 0 {
		return false
	}
	if len(keys) > 1 {
		child := n.members[i].val
		if child.members == nil || !remove(child, keys[1:]) {
			return false
		}
		if len(child.members) > 0 {
			n.dirty = true
			return true
		}
	}
	n.members = slices.DeleteFunc(n.members, func(m member) bool { return m.name == keys[0] })
	n.dirty = true
	return true
}

// last is the index of the last member named name, or -1.
func last(n *node, name string) int {
	for i, m := range slices.Backward(n.members) {
		if m.name == name {
			return i
		}
	}
	return -1
}
