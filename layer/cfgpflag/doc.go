// Package cfgpflag connects go-cfg to pflag, and so to cobra.
//
// [Define] adds flags from the schema before the command line is parsed, and [New]
// is the layer of the ones the user set:
//
//	s, err := b.Schema()
//	err = cfgpflag.Define(root.PersistentFlags(), s) // two keys on one name fail here
//	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
//		r, err := b.Layer("flags", cfgpflag.New(cmd.Flags())).Load(cmd.Context())
//		...
//	}
//
// The layer also reads flags the program defined itself, matched by name.
package cfgpflag
