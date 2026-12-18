// Package cfgflag is the command line layer for go-cfg on the standard flag
// package. [Define] adds flags for a schema before parsing; [New] reads the ones
// that were set:
//
//	s, err := b.Schema()
//	err = cfgflag.Define(flag.CommandLine, s) // two keys on one name fail here
//	flag.Usage = func() { cfgflag.PrintDefaults(flag.CommandLine) }
//	flag.Parse()
//	r, err := b.Layer("flags", cfgflag.New(flag.CommandLine)).Load(ctx)
//
// [Value] and [Help] are what other CLI adapters build on.
package cfgflag
