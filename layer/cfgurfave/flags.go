package cfgurfave

import (
	"context"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgflag"
	"github.com/urfave/cli/v3"
)

// Flags returns a flag for every key of s that has one, named as
// [cfgflag.Flags] says, for a command's Flags. Help shows each key's default and
// choices. A list key takes the flag repeatedly or comma separated. Values are
// checked as they are parsed.
func Flags(s *cfg.Schema, opts ...cfgflag.Option) ([]cli.Flag, error) {
	flags, err := cfgflag.Flags(s, opts...)
	if err != nil {
		return nil, err
	}
	var out []cli.Flag
	for _, f := range flags {
		var aliases []string
		if f.Short != 0 {
			aliases = []string{string(f.Short)}
		}
		k := f.Key
		if k.IsBool() {
			def, _ := k.Default.(bool)
			check := func(b bool) error { _, err := k.Parse(b); return err }
			out = append(out, &cli.BoolFlag{Name: f.Name, Aliases: aliases, Usage: cfgflag.Help(k), Value: def, Validator: check})
			continue
		}
		out = append(out, &cli.GenericFlag{Name: f.Name, Aliases: aliases, Usage: cfgflag.Help(k), Value: cfgflag.NewValue(k)})
	}
	return out, nil
}

// New returns the layer of the flags of cmd that were set, matched to keys by name
// as opts derive it; give it the options [Flags] got. Flags left at their default
// never override a lower layer. It reads flags the program defined itself too, so a
// flag with its own Sources counts as set when one of them is.
func New(cmd *cli.Command, opts ...cfgflag.Option) cfg.Layer {
	return layer{cmd, opts}
}

type layer struct {
	cmd  *cli.Command
	opts []cfgflag.Option
}

// [layer] implements [cfg.Layer]
var _ cfg.Layer = layer{}

func (l layer) Load(_ context.Context, s *cfg.Schema) (map[string]any, error) {
	flags, err := cfgflag.Flags(s, l.opts...)
	if err != nil {
		return nil, err
	}
	values := map[string]any{}
	for _, f := range flags {
		if !l.cmd.IsSet(f.Name) {
			continue
		}
		v := l.cmd.Value(f.Name)
		if fv, ok := v.(*cfgflag.Value); ok {
			v = fv.Get()
		}
		values[f.Key.Path] = v
	}
	return cfg.Unflatten(values), nil
}
