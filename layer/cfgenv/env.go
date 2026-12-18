package cfgenv

import (
	"context"
	"fmt"
	"os"
	"strings"

	cfg "github.com/jannes-dailidow/go-cfg"
)

// New returns the layer that reads each key from the variable prefix_NAME, or NAME
// with an empty prefix; see [Vars] for the names. A variable that is present sets
// the key, even when it is empty. When two keys share a variable the layer fails
// to load and reads nothing, while the other layers still apply.
func New(prefix string, opts ...Option) cfg.Layer {
	return layer{prefix, newNaming(opts)}
}

type layer struct {
	prefix string
	naming naming
}

// [layer] implements [cfg.Layer]
var _ cfg.Layer = layer{}

func (l layer) Load(_ context.Context, s *cfg.Schema) (map[string]any, error) {
	vars, err := l.naming.vars(s, l.prefix)
	if err != nil {
		return nil, err
	}
	values := map[string]any{}
	for path, name := range vars {
		if v, ok := os.LookupEnv(name); ok {
			values[path] = v
		}
	}
	return cfg.Unflatten(values), nil
}

// Option changes how variable names are derived.
type Option func(*naming)

// Separator sets what joins the segments of a derived name, "_" by default. It
// takes letters, digits and _, upper-cased with the rest. With "__", database.dsn
// is DATABASE__DSN and cannot clash with a field named database_dsn.
func Separator(sep string) Option {
	return func(n *naming) { n.sep = sep }
}

type nameKey struct{}

// Name sets the variable of a field, before the prefix, for [cfg.FieldDef.With]:
//
//	cfg.Field(&C.DB.DSN).With(cfgenv.Name("DB_DSN"))
//
// "-" reads no variable for it. The tag env:"DB_DSN" does the same.
func Name(name string) cfg.Attr {
	return cfg.Attr{nameKey{}, name}
}

// Vars returns the variable the layer New(prefix, opts...) reads for each key of
// s, by path. Keys without one are left out. Two keys sharing a variable, or a bad
// separator, are an error.
func Vars(s *cfg.Schema, prefix string, opts ...Option) (map[string]string, error) {
	return newNaming(opts).vars(s, prefix)
}

type naming struct {
	sep string
}

func newNaming(opts []Option) naming {
	n := naming{"_"}
	for _, opt := range opts {
		opt(&n)
	}
	return n
}

func (n naming) vars(s *cfg.Schema, prefix string) (map[string]string, error) {
	if n.sep == "" || strings.ContainsFunc(n.sep, func(r rune) bool { return r != '_' && !isAlnum(r) }) {
		return nil, fmt.Errorf("cfgenv: separator %q is not letters, digits and _", n.sep)
	}
	out := map[string]string{}
	owner := map[string]string{}
	for _, k := range s.Keys() {
		name := n.name(k)
		if name == "" {
			continue
		}
		if prefix != "" {
			name = prefix + "_" + name
		}
		if other, ok := owner[name]; ok {
			return nil, fmt.Errorf("cfgenv: variable %s used by both %s and %s", name, other, k.Path)
		}
		owner[name], out[k.Path] = k.Path, name
	}
	return out, nil
}

// name is the variable of k without the prefix, "" for none.
func (n naming) name(k cfg.Key) string {
	name, _ := k.Tag.Lookup("env")
	if v, ok := k.Attr(nameKey{}); ok {
		name, _ = v.(string)
	}
	switch name {
	case "-":
		return ""
	case "":
		return strings.ToUpper(strings.ReplaceAll(k.Path, ".", n.sep))
	}
	return name
}

func isAlnum(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}
