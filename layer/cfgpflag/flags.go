package cfgpflag

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgflag"
	"github.com/spf13/pflag"
)

// Define adds a flag to fs for every key of s that has one, named as
// [cfgflag.Flags] says, with its short name and usage. Help shows each key's
// default. A list key takes the flag repeatedly or comma separated. Values are
// checked as they are parsed. It adds nothing when the names clash.
func Define(fs *pflag.FlagSet, s *cfg.Schema, opts ...cfgflag.Option) error {
	flags, err := cfgflag.Flags(s, opts...)
	if err != nil {
		return err
	}
	for _, f := range flags {
		short := ""
		if f.Short != 0 {
			short = string(f.Short)
		}
		v := value{cfgflag.NewValue(f.Key)}
		fl := fs.VarPF(v, f.Name, short, f.Key.Usage)
		if v.IsBoolFlag() {
			fl.NoOptDefVal = "true"
		}
	}
	return nil
}

type value struct {
	*cfgflag.Value
}

// [value] implements [pflag.Value]
var _ pflag.Value = value{}

// Type names the value in help.
func (v value) Type() string {
	k := v.Key()
	t := k.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch {
	case k.IsBool():
		return "bool"
	case t == reflect.TypeFor[time.Duration]():
		return "duration"
	case k.IsList():
		return "strings"
	case k.IsMap():
		return "key=value"
	}
	switch t.Kind() {
	case reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return t.Kind().String()
	}
	return "value"
}

// New returns the layer of the flags of a parsed fs that were changed on the
// command line. Flags from [Define] are matched by their key, others by long name,
// as opts derive it. Flags left at their default never override a lower layer, and
// flags no key claims are ignored. For cobra, pass cmd.Flags(), which holds the
// inherited persistent flags too.
func New(fs *pflag.FlagSet, opts ...cfgflag.Option) cfg.Layer {
	return layer{fs, opts}
}

type layer struct {
	fs   *pflag.FlagSet
	opts []cfgflag.Option
}

// [layer] implements [cfg.Layer]
var _ cfg.Layer = layer{}

func (l layer) Load(_ context.Context, s *cfg.Schema) (map[string]any, error) {
	if !l.fs.Parsed() {
		return nil, errors.New("flag set not parsed")
	}
	byName, err := cfgflag.Names(s, l.opts...)
	if err != nil {
		return nil, err
	}
	values := map[string]any{}
	l.fs.Visit(func(fl *pflag.Flag) {
		if v, ok := fl.Value.(value); ok {
			values[v.Key().Path] = v.Get()
			return
		}
		k, ok := byName[fl.Name]
		if !ok {
			return
		}
		values[k.Path] = plain(fl.Value)
	})
	return cfg.Unflatten(values), nil
}

// plain gets a value from a pflag value of any kind.
func plain(v pflag.Value) any {
	switch v := v.(type) {
	case pflag.SliceValue:
		var out []any
		for _, s := range v.GetSlice() {
			out = append(out, s)
		}
		return out
	}
	s := v.String()
	if strings.HasPrefix(v.Type(), "stringTo") {
		s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	}
	return s
}
