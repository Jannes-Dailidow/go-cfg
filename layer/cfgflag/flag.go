package cfgflag

import (
	"context"
	"errors"
	"flag"
	"strings"

	cfg "github.com/jannes-dailidow/go-cfg"
)

// New returns the layer of the flags of a parsed fs that were set on the command
// line. Flags from [Define] are matched by their key, others by long or short name,
// as opts derive them. Flags left at their default never override a lower layer,
// and flags no key claims are ignored.
func New(fs *flag.FlagSet, opts ...Option) cfg.Layer {
	return layer{fs, opts}
}

type layer struct {
	fs   *flag.FlagSet
	opts []Option
}

// [layer] implements [cfg.Layer]
var _ cfg.Layer = layer{}

func (l layer) Load(_ context.Context, s *cfg.Schema) (map[string]any, error) {
	if !l.fs.Parsed() {
		return nil, errors.New("flag set not parsed")
	}
	byName, err := Names(s, l.opts...)
	if err != nil {
		return nil, err
	}
	values := map[string]any{}
	l.fs.Visit(func(fl *flag.Flag) {
		if v, ok := fl.Value.(*Value); ok {
			values[v.key.Path] = v.Get()
			return
		}
		k, ok := byName[fl.Name]
		if !ok {
			return
		}
		if g, ok := fl.Value.(flag.Getter); ok {
			values[k.Path] = g.Get()
			return
		}
		values[k.Path] = fl.Value.String()
	})
	return cfg.Unflatten(values), nil
}

// Define adds a flag to fs for every key of s that has one, with its short name as
// a second flag. Help shows each field's default; [PrintDefaults] shows types and
// choices too. A list field takes the flag repeatedly or comma separated. Values
// are checked as they are parsed. It adds nothing when [Flags] fails.
func Define(fs *flag.FlagSet, s *cfg.Schema, opts ...Option) error {
	flags, err := Flags(s, opts...)
	if err != nil {
		return err
	}
	for _, f := range flags {
		v := NewValue(f.Key)
		fs.Var(v, f.Name, Help(f.Key))
		if f.Short != 0 {
			fs.Var(v, string(f.Short), Help(f.Key))
		}
	}
	return nil
}

// Value is a flag value for one key, for CLI adapters to register. It keeps the
// text it was given and checks it against the key's type.
type Value struct {
	key  cfg.Key
	vals []string
}

// [Value] implements [flag.Getter]
var _ flag.Getter = (*Value)(nil)

// NewValue returns the flag value for k, showing k's default until it is set.
func NewValue(k cfg.Key) *Value {
	return &Value{k, nil}
}

// String is the value given, or the default before that.
func (v *Value) String() string {
	if v == nil {
		return ""
	}
	if v.vals == nil {
		return v.key.DefaultText()
	}
	return strings.Join(v.vals, ",")
}

// Set takes one occurrence of the flag. List and map keys collect every
// occurrence, others keep the last.
func (v *Value) Set(s string) error {
	vals := []string{s}
	if v.key.IsList() || v.key.IsMap() {
		vals = append(v.vals, s)
	}
	if _, err := v.key.Parse(get(v.key, vals)); err != nil {
		return err
	}
	v.vals = vals
	return nil
}

// Get is the text given, nil before any. A list gets the comma separated parts of
// every occurrence, a map its occurrences joined with commas.
func (v *Value) Get() any {
	return get(v.key, v.vals)
}

func get(k cfg.Key, vals []string) any {
	switch {
	case k.IsList():
		if vals == nil {
			return nil
		}
		out := []any{}
		for _, s := range vals {
			if strings.TrimSpace(s) == "" {
				continue
			}
			for p := range strings.SplitSeq(s, ",") {
				out = append(out, strings.TrimSpace(p))
			}
		}
		return out
	case len(vals) == 0:
		return nil
	case k.IsMap():
		return strings.Join(vals, ",")
	}
	return vals[len(vals)-1]
}

// IsBoolFlag lets a bool key's flag go without a value.
func (v *Value) IsBoolFlag() bool {
	return v.key.IsBool()
}

// Key is the key the value belongs to.
func (v *Value) Key() cfg.Key {
	return v.key
}
