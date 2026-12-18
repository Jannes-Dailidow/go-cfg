# go-cfg examples

Runnable programs showing the syntax and the wiring. This folder is its own module,
so cobra, urfave and kong never reach the library's own `go.mod`.

| Example | Shows |
| --- | --- |
| [`basic/`](basic/main.go) | a tour of the whole syntax with the standard library only: tags, definitions, every layer kind, flags, errors, writing back |
| [`cobra/`](cobra/main.go) | cobra through `cfgpflag`: shared flags, a subcommand with flags of its own, `config show/set` |
| [`urfave/`](urfave/main.go) | urfave/cli v3 through `cfgurfave`: flags and `config show/set` |
| [`kong/`](kong/main.go) | kong through `cfgkong`: flags and `config show/set` |
| [`converter/`](converter/main.go) | converters: `time.Duration` reading bare numbers as seconds, and `url.URL`, which has no text methods |

Each example is one file that stands on its own, so it can be read and copied
without the others.

## Running

```sh
cd examples/basic
go run . -p 9000 -tags a,b          # flags over app.json over the defaults
go run . -log-level loud            # rejected while parsing: not one of debug,info,warn,error
APP_PORT=eighty go run .            # reported as a warning, the default stays
APP_DATABASE_DSN=postgres://x go run .   # the secret shows as ****** in the table
go run . -theme light -save         # writes theme to a file in the temp dir, the writable layer

cd examples/converter
go run .                            # timeout: 30 in app.json is 30s, not 30ns
go run . -timeout 90                # 1m30s from a flag
go run . -upstream ://bad           # rejected while parsing

cd examples
go run ./cobra --config demo.yaml config set theme dark
go run ./cobra --config demo.yaml config show
go run ./cobra --config demo.yaml serve -p 9200   # the flag wins for this run only
go run ./cobra serve --dry-run                    # serve's own flag: print the config
go run ./cobra serve --help                       # flags generated from the schemas
```

`urfave` and `kong` take the same `config` commands and serve without one
(`go run ./kong -p 9000`). Without `--config` the CLI examples write to the user
config directory (`~/.config/go-cfg-example`, or `%AppData%\go-cfg-example` on
Windows). A file passed with `--config` must exist, so create an empty `demo.yaml`
first, or one with comments to watch them survive.

## Syntax at a glance

### Tags

```go
type Config struct {
	Base                                        // untagged embed: fields flatten into the parent
	DB      Database `cfg:"database"`           // nested: database.type, database.dsn
	Replica *Database                           // pointer struct: allocated only when set
	Port    int      `flag:",short=p" help:"port to listen on"`
	Token   string   `cfg:",secret,required" env:"API_TOKEN" flag:"tok"`
	Theme   string   `env:"-"`                  // no env variable
	Local   string   `flag:"-"`                 // no flag
	Skip    string   `cfg:"-"`                  // not config at all
}
```

| Tag | Read by | Default |
| --- | --- | --- |
| `cfg:"name"` | core | field name in snake_case: `LogLevel` is `log_level` |
| `cfg:",secret,required"` | core | off |
| `help:"..."` | core | empty |
| `env:"X"` | `cfgenv` | path in upper case: `APP_DATABASE_DSN` with `cfgenv.New("APP")` |
| `flag:"x,short=x"` | `cfgflag` and the CLI adapters | path with dashes: `--database-dsn`, no short |

### Definitions in code

```go
var C = cfg.Fields[Config]()               // the handle: &C.Port names the field

b := cfg.New[Config]().
	Defaults(Config{Port: 8080}).             // the one place for defaults
	Define(
		cfg.Field(&C.Port).Check(func(p int) error { ... }),
		cfg.Field(&C.LogLevel).OneOf("debug", "info", "warn"),
		cfg.Field(&C.DB.DSN).Secret().Required().With(cfgenv.Name("DB_DSN")),
		cfg.Field(&C.Verbose).With(cfgflag.Short('v')),
		cfg.Field(&C.DB).Name("db"),            // renames the whole section
		cfg.Field(&C.Legacy).Skip(),
	)

// a shared base type exports its definitions; they apply wherever Base occurs
var base = cfg.Fields[Base]()

func BaseDefs() []cfg.Def {
	return []cfg.Def{cfg.Field(&base.LogLevel).OneOf("debug", "info", "warn")}
}

b = b.Define(BaseDefs()...)
```

### Layers, lowest first, each under a name

```go
b := cfg.New[Config]().
	Defaults(Config{Port: 8080}).
	Layer("system", cfgfile.New(cfgfile.InDir(cfgfile.SystemDir("app"), "config.yaml"), cfgyaml.Parser)).
	Layer("user", cfgfile.New(cfgfile.InDir(cfgfile.UserDir("app"), "config.yaml"), cfgyaml.Parser), cfg.Writable()).
	Layer("workdir", cfgfile.Auto("app.yaml", cfgjson.Parser, cfgyaml.Parser)).        // parser by extension
	Layer("explicit", cfgfile.New(explicit, cfgyaml.Parser).Required()).               // from a --config flag
	Layer("env", cfgenv.New("APP", cfgenv.Separator("__")))                            // APP_DATABASE__DSN
```

Any type with `Load(ctx, *cfg.Schema) (map[string]any, error)` is a layer; add `Save`
to make it a `cfg.Saver` that can be `Writable`. It may read a tag of its own, like
`vault:"kv/app#token"`.

### Flags before parsing, values after

```go
s, _ := b.Schema()                         // no I/O

cfgflag.Define(flag.CommandLine, s)        // stdlib; returns an error on clashing names
flag.Usage = func() { cfgflag.PrintDefaults(flag.CommandLine) }  // stdlib help with types
cfgpflag.Define(cmd.PersistentFlags(), s)  // pflag, cobra
cfgurfave.Flags(s)                         // urfave: put into cli.Command.Flags
cfgkong.Options(s)                         // kong: pass to kong.Parse
cfgpflag.Define(fs, s, cfgflag.Separator("."))  // --database.dsn; give New the same

r, err := b.Layer("flags", cfgflag.New(flag.CommandLine)).Load(ctx)   // or cfgpflag.New, cfgurfave.New, cfgkong.New
```

### Converters, for types you do not own

```go
seconds := cfg.NewConverter(
	func(plain any) (time.Duration, error) { ... },   // what a layer holds: int64, "30", "1m30s"
	func(d time.Duration) (any, error) { return d.String(), nil },   // what Set, Save and Explain show
).Named("seconds", "seconds")   // flag help: -timeout seconds, a list too
b := cfg.New[Config]().Convert(seconds)   // every time.Duration, in lists and maps too
```

### Reading, writing, explaining

```go
c := r.Value()
r.Origin("database.dsn")                  // "env"
r.Explain(os.Stdout)                      // table of path, value, origin

r.Set("user", &C.Theme, "dark")           // typed, checked
r.SetPath("user", "port", "9000")         // from text
r.Unset("user", &C.Theme)                 // the lower layer shows again
r.Save(ctx)                               // writes only the changes; YAML keeps comments
```

### One value first

```go
v, origin, err := b.Peek(ctx, &C.ConfigPath) // reads layers from the top until one sets it
r, err := b.Load(ctx)                        // reads every layer anew
```

### Errors

```go
r, err := b.Load(ctx)
if r == nil {
	log.Fatal(err)                        // only a broken setup
}
if le, ok := errors.AsType[*cfg.LayerError](err); ok {
	log.Printf("%s: %s ignored: %v", le.Layer, le.Path, le.Err)   // the rest still applies
}
errors.Is(err, cfg.ErrRequired)
errors.Is(err, cfg.ErrReadOnly)           // from Set on a layer that is not Writable
r.Unknown()                               // keys the schema lacks, per layer; not errors
```
