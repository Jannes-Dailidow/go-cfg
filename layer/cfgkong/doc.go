// Package cfgkong connects go-cfg to kong.
//
// [Options] adds flags from the schema to the root of the CLI, and [New] is the
// layer of the ones the user gave:
//
//	s, err := b.Schema()
//	ctx := kong.Parse(&cli, cfgkong.Options(s))
//	r, err := b.Layer("flags", cfgkong.New(ctx)).Load(context.Background())
//
// The layer also reads flags of the program's own grammar, matched by name.
package cfgkong
