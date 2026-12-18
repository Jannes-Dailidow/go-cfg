package cfgkong

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/alecthomas/kong"
	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgflag"
)

// Options adds a flag for every key of s that has one to the root of a kong CLI,
// named as [cfgflag.Flags] says, with its short name, usage, choices and default;
// a scalar or list without a default shows its type. Scalar values are checked as
// they are parsed; lists and maps when they are loaded. When the names clash, the
// option fails kong.New.
func Options(s *cfg.Schema, opts ...cfgflag.Option) kong.Option {
	flags, err := cfgflag.Flags(s, opts...)
	if err != nil {
		return kong.OptionFunc(func(*kong.Kong) error { return err })
	}
	var fields []reflect.StructField
	var keys []cfg.Key
	for _, f := range flags {
		k := f.Key
		tag := fmt.Sprintf(`name:%q help:%q`, f.Name, cfgflag.Help(k))
		if f.Short != 0 {
			tag += fmt.Sprintf(` short:%q`, string(f.Short))
		}
		if k.IsMap() {
			tag += ` mapsep:","`
		}
		if def := k.DefaultText(); def != "" {
			tag += ` default:` + strconv.Quote(def)
		} else if !k.IsBool() && !k.IsMap() {
			// help shows the placeholder in place of a default, a list's with ",..."
			tag += fmt.Sprintf(` placeholder:%q`, strings.ToUpper(k.ElemTypeName()))
		}
		fields = append(fields, reflect.StructField{
			Name: fmt.Sprintf("F%d", len(fields)),
			Type: fieldType(k),
			Tag:  reflect.StructTag(tag),
		})
		keys = append(keys, k)
	}
	return kong.OptionFunc(func(kg *kong.Kong) error {
		if len(fields) == 0 {
			return nil
		}
		dyn := reflect.New(reflect.StructOf(fields))
		for i, k := range keys {
			f := dyn.Elem().Field(i)
			if f.Kind() != reflect.String {
				continue
			}
			if err := kong.ValueMapper(f.Addr().Interface(), checked(k)).Apply(kg); err != nil {
				return err
			}
		}
		return kong.Embed(dyn.Interface()).Apply(kg)
	})
}

// fieldType is the type kong parses a key into: what it already knows for bools,
// lists and maps, a checked string for the rest.
func fieldType(k cfg.Key) reflect.Type {
	switch {
	case k.IsBool():
		return reflect.TypeFor[bool]()
	case k.IsList():
		return reflect.TypeFor[[]string]()
	case k.IsMap():
		return reflect.TypeFor[map[string]string]()
	}
	return reflect.TypeFor[string]()
}

// checked decodes one value into a string field, rejecting what k does not take.
func checked(k cfg.Key) kong.Mapper {
	return kong.MapperFunc(func(ctx *kong.DecodeContext, target reflect.Value) error {
		tok, err := ctx.Scan.PopValue("value")
		if err != nil {
			return err
		}
		s := fmt.Sprint(tok.Value)
		if _, err := k.Parse(s); err != nil {
			return err
		}
		target.SetString(s)
		return nil
	})
}

// New returns the layer of the flags of a parsed kong context that were given on
// the command line or by a kong resolver, matched to keys by long or short name as
// opts derive them; give it the options [Options] got. Flags left at their default
// never override a lower layer. It reads flags of the program's own grammar too.
func New(ctx *kong.Context, opts ...cfgflag.Option) cfg.Layer {
	return layer{ctx, opts}
}

type layer struct {
	ctx  *kong.Context
	opts []cfgflag.Option
}

// [layer] implements [cfg.Layer]
var _ cfg.Layer = layer{}

func (l layer) Load(_ context.Context, s *cfg.Schema) (map[string]any, error) {
	byName, err := cfgflag.Names(s, l.opts...)
	if err != nil {
		return nil, err
	}
	values := map[string]any{}
	// kong marks defaults as set too; only the trace holds what was parsed
	for _, p := range l.ctx.Path {
		f := p.Flag
		if f == nil {
			continue
		}
		k, ok := byName[f.Name]
		if !ok && f.Short != 0 {
			k, ok = byName[string(f.Short)]
		}
		if !ok {
			continue
		}
		values[k.Path] = f.Target.Interface()
	}
	return cfg.Unflatten(values), nil
}
