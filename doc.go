// Package cfg loads a config struct from layers stacked over each other, like a
// system file, a user file, a file in the working directory, the environment and
// the command line, and writes changes back to the layers allowed to take them.
//
// The config is a plain struct, tagged with `cfg`:
//
//	type Config struct {
//		Base                  // untagged embedded structs flatten into the parent
//		DB   DB     `cfg:"database"`
//		Port int    `cfg:"port" flag:",short=p" help:"port to listen on"`
//	}
//
// A [Builder] lists the layers, lowest first, each under a name. Each layer is
// sparse: it sets only the paths it has, so a later layer overrides an earlier one
// field by field, and a field set to zero is still set.
//
//	b := cfg.New[Config]().
//		Defaults(Config{Port: 8080}).
//		Layer("system", cfgfile.New("/etc/app/config.json", cfgjson.Parser)).
//		Layer("env", cfgenv.New("APP"))
//
// A layer is anything that implements [Layer]; one that is also a [Saver] can be
// made [Writable]. The subpackages under layer/ hold the file, environment and
// command line layers, and those under parser/ the file formats.
//
// [Builder.Schema] resolves the fields without reading anything, so flags can be
// added to a command before it parses. [Builder.Load] reads the layers and returns
// a [Result]. [Builder.Peek] reads one value first, like a config path, reading
// layers only as far down as it needs.
//
// The cfg tag reads `name,secret,required`. Every part is optional; the name
// defaults to the field name in snake_case, and cfg:"-" skips the field. The help
// tag holds the help text. Everything about one kind of source, like an env name
// or a short flag, lives in that adapter's own tag (env:"DB_DSN", flag:",short=p")
// or attribute ([FieldDef.With]), so the core knows nothing of env or flags.
//
// Beyond tags, fields are defined in code through handles: a registered value whose
// field addresses name fields, so a typo or a wrong value type fails to compile.
//
//	var C = cfg.Fields[Config]()
//
//	b := cfg.New[Config]().Define(
//		cfg.Field(&C.DB.DSN).With(cfgenv.Name("DB_DSN")).Secret(),
//		cfg.Field(&C.Port).Check(validPort),
//	)
//
// A definition made on a handle of a nested type applies wherever that type occurs,
// so a shared base config can export its definitions for every program to Define.
// Definitions win over tags, and later ones over earlier ones.
//
// A type of your own reads and stores itself as a [Scanner] and [Valuer]. A type
// you do not own, or a standard one that should read differently, like a
// time.Duration taking bare numbers as seconds, gets a [Converter] through
// [Builder.Convert].
package cfg
