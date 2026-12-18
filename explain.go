package cfg

import (
	"fmt"
	"io"
	"reflect"
	"text/tabwriter"
)

// Redacted stands in for the value of a secret field that is set.
const Redacted = "******"

// Entry is one field of a loaded config, for showing where values come from.
type Entry struct {
	Path string
	// Value is the value as text, [Redacted] for a set secret.
	Value string
	// Origin is the layer that set the field, "" for none.
	Origin string
}

// Entries returns every field with its value and origin, in schema order.
func (r *Result[T]) Entries() []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rv := reflect.ValueOf(&r.value).Elem()
	out := make([]Entry, 0, len(r.schema.keys))
	for _, k := range r.schema.keys {
		v := ""
		if fv, ok := fieldAt(rv, k.index, false); ok {
			plain, err := k.conv.toPlain(fv)
			v = display(plain)
			if err != nil {
				v = "error: " + err.Error()
			}
		}
		if k.Secret && r.origin[k.Path] != "" {
			v = Redacted
		}
		out = append(out, Entry{k.Path, v, r.origin[k.Path]})
	}
	return out
}

// Explain writes a table of every field, its value and the layer it came from, with
// secrets redacted.
func (r *Result[T]) Explain(w io.Writer) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PATH\tVALUE\tORIGIN")
	for _, e := range r.Entries() {
		origin := e.Origin
		if origin == "" {
			origin = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", e.Path, e.Value, origin)
	}
	return tw.Flush()
}
