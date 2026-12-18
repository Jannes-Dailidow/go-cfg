package cfgyaml

import (
	"bytes"
	"strings"

	"go.yaml.in/yaml/v4"
)

// blankAbove counts the blank lines orig has above each key and sequence item of
// root, which the node tree does not keep.
func blankAbove(orig []byte, root *yaml.Node) map[*yaml.Node]int {
	lines := strings.Split(string(orig), "\n")
	marked := map[*yaml.Node]int{}
	eachEntry(root, func(n *yaml.Node) {
		for above := start(n) - 2; above >= 0 && above < len(lines) && strings.TrimSpace(lines[above]) == ""; above-- {
			marked[n]++
		}
	})
	return marked
}

// restoreBlanks puts the blank lines counted in the tree that was dumped as out back
// into out. It leaves out alone if out does not parse back into the same shape.
func restoreBlanks(out []byte, dumped *yaml.Node, marked map[*yaml.Node]int) []byte {
	if len(marked) == 0 {
		return out
	}
	var back yaml.Node
	if err := yaml.Unmarshal(out, &back); err != nil {
		return out
	}
	before := map[int]int{}
	if !pair(dumped, &back, func(a, b *yaml.Node) {
		if marked[a] > 0 {
			before[start(b)] = marked[a]
		}
	}) {
		return out
	}
	eol := []byte("\n")
	if bytes.Contains(out, []byte("\r\n")) {
		eol = []byte("\r\n")
	}
	var buf bytes.Buffer
	for i, line := range bytes.SplitAfter(out, []byte("\n")) {
		if i > 0 {
			buf.Write(bytes.Repeat(eol, before[i+1]))
		}
		buf.Write(line)
	}
	return buf.Bytes()
}

// eachEntry calls fn for every mapping key and sequence item below n.
func eachEntry(n *yaml.Node, fn func(*yaml.Node)) {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			fn(n.Content[i])
			eachEntry(n.Content[i+1], fn)
		}
	case yaml.SequenceNode:
		for _, c := range n.Content {
			fn(c)
			eachEntry(c, fn)
		}
	case yaml.DocumentNode:
		for _, c := range n.Content {
			eachEntry(c, fn)
		}
	}
}

// pair walks two trees of the same shape together, calling fn for every pair of
// entries, and reports whether the shapes matched.
func pair(a, b *yaml.Node, fn func(a, b *yaml.Node)) bool {
	if a.Kind != b.Kind || len(a.Content) != len(b.Content) {
		return false
	}
	for i := range a.Content {
		if (a.Kind == yaml.MappingNode && i%2 == 0) || a.Kind == yaml.SequenceNode {
			fn(a.Content[i], b.Content[i])
		}
		if !pair(a.Content[i], b.Content[i], fn) {
			return false
		}
	}
	return true
}

// start is the first line of n, its head comment included.
func start(n *yaml.Node) int {
	if n.HeadComment == "" {
		return n.Line
	}
	return n.Line - strings.Count(n.HeadComment, "\n") - 1
}
