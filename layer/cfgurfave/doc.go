// Package cfgurfave connects go-cfg to urfave/cli v3.
//
// [Flags] builds flags from the schema for the command definition, and [New] is
// the layer of the ones the user set:
//
//	s, err := b.Schema()
//	flags, err := cfgurfave.Flags(s)
//	cmd := &cli.Command{
//		Flags: flags,
//		Action: func(ctx context.Context, cmd *cli.Command) error {
//			r, err := b.Layer("flags", cfgurfave.New(cmd)).Load(ctx)
//			...
//		},
//	}
package cfgurfave
