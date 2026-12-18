package cfgflag

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	cfg "github.com/jannes-dailidow/go-cfg"
)

// Flag is the flag of one key.
type Flag struct {
	Key cfg.Key
	// Name is the long name.
	Name string
	// Short is the one-letter alias, 0 for none.
	Short rune
}

// Option changes how flag names are derived. Give [Define] and [New] the same.
type Option func(*naming)

// Separator sets what joins the segments of a derived name, "-" by default; it may
// not hold = or a space. The _ inside a name is always -. With ".", database.dsn
// is --database.dsn and cannot clash with a field named database_dsn.
func Separator(sep string) Option {
	return func(n *naming) { n.sep = sep }
}

type nameKey struct{}

type shortKey struct{}

// Name sets the long flag name of a field, for [cfg.FieldDef.With]. "-" gives it
// no flag. The tag flag:"name" does the same.
func Name(name string) cfg.Attr {
	return cfg.Attr{nameKey{}, name}
}

// Short sets the one-letter alias of a field, for [cfg.FieldDef.With]. The tag
// flag:",short=p" does the same.
func Short(r rune) cfg.Attr {
	return cfg.Attr{shortKey{}, r}
}

type naming struct {
	sep string
}

// Flags returns the flag of every key of s that has one, in schema order. A name
// comes from [Name], then the flag tag, then the path. Two keys sharing a name, a
// bad tag or a bad separator are an error.
func Flags(s *cfg.Schema, opts ...Option) ([]Flag, error) {
	n := naming{"-"}
	for _, opt := range opts {
		opt(&n)
	}
	if n.sep == "" || strings.ContainsFunc(n.sep, badRune) {
		return nil, fmt.Errorf("cfgflag: separator %q is empty or holds = or a space", n.sep)
	}
	var out []Flag
	owner := map[string]string{}
	claim := func(name, path string) error {
		if other, ok := owner[name]; ok && other != path {
			return fmt.Errorf("cfgflag: flag %q used by both %s and %s", name, other, path)
		}
		owner[name] = path
		return nil
	}
	for _, k := range s.Keys() {
		f, err := n.flag(k)
		if err != nil {
			return nil, fmt.Errorf("cfgflag: %s: %w", k.Path, err)
		}
		if f.Name == "" {
			continue
		}
		if err := claim(f.Name, k.Path); err != nil {
			return nil, err
		}
		if f.Short != 0 {
			if err := claim(string(f.Short), k.Path); err != nil {
				return nil, err
			}
		}
		out = append(out, f)
	}
	return out, nil
}

// Names maps every long and short flag name of s to its key.
func Names(s *cfg.Schema, opts ...Option) (map[string]cfg.Key, error) {
	flags, err := Flags(s, opts...)
	if err != nil {
		return nil, err
	}
	m := map[string]cfg.Key{}
	for _, f := range flags {
		m[f.Name] = f.Key
		if f.Short != 0 {
			m[string(f.Short)] = f.Key
		}
	}
	return m, nil
}

// flag reads the tag `name,short=x` and the attributes of k.
func (n naming) flag(k cfg.Key) (Flag, error) {
	f := Flag{k, "", 0}
	tag, opts, _ := strings.Cut(k.Tag.Get("flag"), ",")
	f.Name = tag
	for opt := range strings.SplitSeq(opts, ",") {
		key, val, _ := strings.Cut(strings.TrimSpace(opt), "=")
		switch {
		case opt == "":
		case key == "short" && utf8.RuneCountInString(val) == 1:
			f.Short, _ = utf8.DecodeRuneInString(val)
		default:
			return f, fmt.Errorf("bad flag tag option %q", opt)
		}
	}
	if v, ok := k.Attr(nameKey{}); ok {
		f.Name, _ = v.(string)
	}
	if v, ok := k.Attr(shortKey{}); ok {
		f.Short, _ = v.(rune)
	}
	switch f.Name {
	case "-":
		return Flag{k, "", 0}, nil
	case "":
		f.Name = strings.NewReplacer(".", n.sep, "_", "-").Replace(k.Path)
	}
	if strings.HasPrefix(f.Name, "-") || strings.ContainsFunc(f.Name, badRune) {
		return f, fmt.Errorf("bad flag name %q", f.Name)
	}
	if f.Short == '-' || badRune(f.Short) {
		return f, fmt.Errorf("bad short flag %q", f.Short)
	}
	return f, nil
}

// badRune reports a rune no flag name may hold.
func badRune(r rune) bool {
	return r == '=' || unicode.IsSpace(r)
}
