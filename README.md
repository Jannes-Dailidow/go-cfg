# go-cfg

Layered, writable config for command-line programs: one struct of your own, filled
from defaults, a system file, a user file, a file in the working directory, the
environment and the command line, each layer over the ones before it. Changes go back
only to the layers you allow, and a YAML file keeps its comments.

```sh
go get github.com/jannes-dailidow/go-cfg
go get github.com/jannes-dailidow/go-cfg/parser/cfgyaml   # and any other adapter you use
```

Requires **Go 1.27**, for generic methods.

```go
type Config struct {
	Base                          // untagged embedded structs flatten
	DB    Database `cfg:"database"`
	Theme string
	Port  int      `flag:",short=p" help:"port to listen on"`
}

var C = cfg.Fields[Config]()      // a handle: &C.Port names the port field

b := cfg.New[Config]().
	Defaults(Config{Port: 8080}).
	Define(cfg.Field(&C.DB.DSN).With(cfgenv.Name("DB_DSN")).Secret()).
	Layer("system", cfgfile.New(cfgfile.InDir(cfgfile.SystemDir("app"), "config.yaml"), cfgyaml.Parser)).
	Layer("user", cfgfile.New(cfgfile.InDir(cfgfile.UserDir("app"), "config.yaml"), cfgyaml.Parser), cfg.Writable()).
	Layer("workdir", cfgfile.New("app.yaml", cfgyaml.Parser)).
	Layer("env", cfgenv.New("APP"))

s, err := b.Schema()                          // no I/O: flags exist before parsing
err = cfgpflag.Define(root.PersistentFlags(), s)

root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
	r, err := b.Layer("flags", cfgpflag.New(cmd.Flags())).Load(cmd.Context())
	...
	c := r.Value()
	r.Origin("database.dsn")                  // "env"
	r.Set("user", &C.Theme, "light")          // typed, checked, user layer only
	return r.Save(cmd.Context())              // comments in the YAML survive
}
```

Runnable versions live in `example_test.go` and in each adapter's tests, so they are
compiled and checked with the rest of the suite.

## Contents

- [Layers](#layers): what a layer is and how they stack
- [Defining fields](#defining-fields): the tag, custom types, converters, and definitions in code
- [Flags before parsing](#flags-before-parsing): the schema and the CLI adapters
- [Subcommands](#subcommands): flags only one command has
- [Writing back](#writing-back): writable layers, `Set`, `Save`
- [Checks and errors](#checks-and-errors)
- [Peeking before loading](#peeking-before-loading): one value before the rest
- [Your own source](#your-own-source): a layer the core knows nothing about
- [Seeing where values come from](#seeing-where-values-come-from)
- [Adapters](#adapters)
- [Extending](#extending): your own layers and parsers
- [Technical decisions](#technical-decisions): why it is shaped this way
- [Testing](#testing)
- [Project layout](#project-layout)
- [Releasing](#releasing)
- [Known gaps](#known-gaps)
- [License](#license)

## Layers

A layer is anything that implements `cfg.Layer`: it returns a sparse document, like
a decoded file. A key a layer lacks is not set by it, which is different from set to
zero: a user file with `port: 0` overrides a default of 8080, and an empty
`APP_THEME=` sets the theme to `""`. Layers merge field by field, lowest first, in
the order the builder lists them. The defaults are always the bottom layer, named
`defaults`.

The core knows paths, types and constraints, and nothing about files, env or flags.
Everything about one kind of source, like a variable name or a short flag, lives in
that source's package.

```go
b.Layer(name, layer, opts...)
```

The name comes first and is required: it is what `Origin`, errors and `Set` use. An
empty name, a repeated one or `defaults` fails `Load` before any layer is read. The
one option, `cfg.Writable()`, lets the layer take writes.

| Layer | Package | Reads |
| --- | --- | --- |
| `cfgfile.New(path, parser)` | `layer/cfgfile` | a file in the parser's format |
| `cfgfile.Auto(path, parsers...)` | `layer/cfgfile` | a file, the parser picked by its extension |
| `cfgenv.New(prefix, opts...)` | `layer/cfgenv` | `PREFIX_DATABASE_DSN` and so on |
| `cfgflag.New(fs)` | `layer/cfgflag` | stdlib flags that were set |
| `cfgpflag.New`, `cfgurfave.New`, `cfgkong.New` | adapter modules | the flags of a CLI library |

`cfgfile`, `cfgenv`, `cfgflag` and the JSON parser `parser/cfgjson` live in the core
module, so they add no dependencies.

Files:

- A file layer is a value with chainable options that return copies:
  `.Required()` makes a missing file or an empty path an error, `.Perm(mode)` sets
  the mode a new file is created with (0o600).
- A missing file, an empty file, or an empty path is an empty layer.
  `SystemDir`/`UserDir` return `""` when the platform has no answer, and `InDir`
  keeps that `""`, so an unknown home never falls back to the working directory.
- A file that does not parse is reported and skipped. The other layers still apply.
- Keys the schema does not know are ignored, and stay in the file when the layer is
  written. `r.Unknown()` lists them per layer, for a program that wants to refuse
  typos in its own file while a system file shared by several tools stays lax.

The `Builder` is an immutable value: every method returns a new one, so a base
builder can be branched per subcommand. The schema is computed once per builder.

## Defining fields

### Tags

The core reads two tags; each source reads its own.

```go
Field string `cfg:"name,secret,required" help:"text, commas allowed" env:"X" flag:"x,short=x"`
```

| Tag | Read by | Meaning |
| --- | --- | --- |
| `cfg:"name"` | core | the key in files and the last part of the path; default: the field name in snake_case (`HTTPPort` is `http_port`) |
| `cfg:",secret"` | core | redacted by `Explain` and `Entries` when a layer set it |
| `cfg:",required"` | core | an error when no layer sets it (a default counts) |
| `help:"..."` | core | help text, for flags and anything else that shows fields |
| `env:"X"` | `cfgenv` | variable name, after the prefix; default: the path in upper case joined with `_`; `env:"-"` reads none |
| `flag:"x,short=x"` | `cfgflag` and the CLI adapters | long name and one-letter alias; default: the path with dashes (`database-dsn`); `flag:"-"` gives no flag |

`cfg:"-"` skips a field. An untagged embedded struct flattens into its parent. A
tagged one, and every named struct field, nests. Pointer structs are allocated only
when a layer sets one of their fields. A struct field takes only a name: `help`,
`secret` and `required` go on its fields.

Derived env and flag names join the path's segments with `_` and `-`, the same
characters a snake_case name already holds, so `log_level` and `log.level` would
both be `LOG_LEVEL` and `--log-level`. The adapter refuses such a pair: the flag
adapters fail `Define`, and the env layer fails to load and reads nothing while the
other layers still apply. To keep
both, give the nesting its own separator, in the adapter:

```go
cfgenv.New("APP", cfgenv.Separator("__"))   // log_level: APP_LOG_LEVEL, log.level: APP_LOG__LEVEL
cfgflag.Separator(".")                       // log_level: --log-level,   log.level: --log.level
```

An env separator takes letters, digits and `_` and is upper-cased with the rest; a
flag separator may not hold `=` or a space, and the `_` inside a name always
becomes `-`. The env layer joins its prefix with one `_`: `cfgenv.New("APP")` reads
`APP_LOG_LEVEL`, and `cfgenv.New("APP_")` reads `APP__LOG_LEVEL`. Names set with a
tag or an attribute are used as given, after the prefix: with `cfgenv.New("APP")`,
`env:"PORT"` reads `APP_PORT`. For names without the prefix, like `PORT` or
`DATABASE_URL`, add a second layer, `cfgenv.New("")`, below the prefixed one. It
reads every field by its bare name, so a field `Home` reads `$HOME`; rename such
fields for it with `cfgenv.Name`. `cfgenv.Vars(s, prefix, opts...)` lists every
variable, for a `config show` that tells users what they can set.

Field types: strings, bools, all ints, uints and floats, `time.Duration`, anything
implementing `encoding.TextUnmarshaler` (`netip.Addr`, `time.Time`, your own enums)
or `cfg.Scanner`, pointers to these (nil means unset), slices of them, maps with
string keys, and `any`. Env and flag values are text. Lists split on commas and
maps read `k=v,k2=v2`. Ints read as Go literals do, like the `flag` package:
`0x1f`, `0o17` and `1_000` work, and a leading `0` means octal.

A `time.Duration` reads text like `1m30s`. A number is taken as nanoseconds, as
`time.Duration` itself counts, so `timeout: 10` in a file is 10ns. For a field that
should read plain numbers in another unit, add a converter (see Converters below).

### Custom types

A type that is more than text implements the pair `database/sql` uses for the same
job:

```go
type Endpoint struct{ Host string; Port int }

// reads "db:5432" from env or a flag, {host: db, port: 5432} from a file
func (e *Endpoint) ScanCfg(plain any) error { ... }

// what Set and Save store
func (e Endpoint) CfgValue() (any, error) {
	return map[string]any{"host": e.Host, "port": e.Port}, nil
}
```

`ScanCfg` gets what the layer holds: a string, bool, int64, uint64, float64,
`[]any` or `map[string]any`; nil sets the zero value without asking. A struct
with `ScanCfg` is one field, not a section. `CfgValue` may return any mix of
those kinds, with plain Go ints, slices and string-keyed maps normalized; a
result no layer can hold, like a struct or a channel, fails the `Set` or
`Defaults` that produced it. Both are asked before the text interfaces.

Layers never see these types. Conversion happens in core, on the way from a layer
and on the way to one, so every layer, parser and CLI adapter works with them
unchanged.

### Converters

A type you do not own, or a standard one that should read differently, gets a
converter on the builder. This one makes every `time.Duration` read a bare number
as seconds (runnable in [`examples/converter`](examples/converter/main.go), which
also reads `url.URL`):

```go
seconds := cfg.NewConverter(func(plain any) (time.Duration, error) {
	switch v := plain.(type) {
	case int64: // a number in a file
		return time.Duration(v) * time.Second, nil
	case string: // env and flags: "30" or "1m30s"
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return time.Duration(n) * time.Second, nil
		}
		return time.ParseDuration(v)
	}
	return 0, fmt.Errorf("want seconds or a duration, got %T", plain)
}, func(d time.Duration) (any, error) {
	return d.String(), nil // what Set, Save and Explain show
}).Named("seconds", "seconds") // what flag help calls one and a list

b := cfg.New[Config]().Convert(seconds)
```

The two funcs work as `ScanCfg` and `CfgValue` do. The first gets what a layer holds
for a field of the type, as plain data: a string from env and flags, a number or a
list from a file. What the second returns is stored as the built-in conversion
stores it, so it may return the type itself, or any plain value. A converter
applies to its type wherever it occurs in the config: as a field, through a
pointer, and as a list or map element. The type may be a pointer too, like
`*url.URL`, which `url.Parse` returns. It wins over every built-in conversion of
that type, `Scanner`, `Valuer` and the text interfaces included, and a later one
for the same type wins over an earlier one. A converted type is one value: a
struct is no section, a slice or map is no list or map to the flag adapters, and a
bool flag takes a value instead of being a switch. Both funcs may run
concurrently, from a `Result` shared between goroutines, so they keep no state. Converters belong to the
builder, so two builders in one program can read the same type differently, and a
shared package exports its converters as it exports its definitions.

`Named` gives the type its names in flag help, one value and a list:
`Named("url", "urls")` shows `-upstream url`, and `-mirrors urls` for a
`[]url.URL` field. A form left empty, or a converter not named at all, shows as
`value` or `values`, as `Scanner` and text types do, since the kind says nothing
about what a converter reads.

### Definitions in code

Tags cover names. For choices, checks and anything an adapter wants to attach,
define fields in code through handles, in the style of the
[ant](https://github.com/skudra-go/ant) ORM:

```go
var C = cfg.Fields[Config]()

b := cfg.New[Config]().Define(
	cfg.Field(&C.DB.DSN).Secret().Required().With(cfgenv.Name("DB_DSN")),
	cfg.Field(&C.Port).Check(validPort).With(cfgflag.Short('p')),
	cfg.Field(&C.LogLevel).OneOf("debug", "info", "warn"),
	cfg.Field(&C.Legacy).Skip(),
	cfg.Field(&C.DB).Name("db"),
)
```

`cfg.Fields[S]()` returns a registered `*S`. Its field addresses identify fields, so
`&C.Port` is checked by the compiler, and `OneOf` and `Check` take the field's own
type. A pointer from anywhere else is an error from `Schema`.

| Option | On |
| --- | --- |
| `Name(s)`, `Skip()` | fields and struct fields |
| `Usage(s)`, `Secret()`, `Required()` | fields |
| `OneOf(vs ...V)` | fields; exposed as `Key.Choices` for help; a later one replaces it |
| `Check(fn func(V) error)` | fields; checks add up |
| `With(attrs ...cfg.Attr)` | fields; data for an adapter, like `cfgenv.Name`, `cfgflag.Name`, `cfgflag.Short` |

Defaults have one place, `Builder.Defaults(T)`: every non-zero field of it.

A definition made on a handle of a nested type, like `cfg.Fields[Database]()`,
applies wherever that type occurs. One made on a handle of `T` applies only to the
field it points to. So a base config shared by several tools exports its
definitions, and each tool passes them on:

```go
// package base
var h = cfg.Fields[Base]()

func Defs() []cfg.Def {
	return []cfg.Def{cfg.Field(&h.LogLevel).OneOf("debug", "info", "warn")}
}

// each tool
b := cfg.New[Config]().Define(base.Defs()...)
```

A definition that matches no field is an error. Precedence, later winning: the
tag, then definitions from the innermost type out, each in the order given.

## Flags before parsing

`Builder.Schema()` resolves tags and definitions without reading any layer, so a
program can add the flags to its command definition at startup. Every `Key` carries
what a flag needs: path, usage, type, default and choices; `cfgflag.Flags(s)` adds
the long and short names, and refuses two keys that share one.

| CLI | Define flags | Read them as a layer |
| --- | --- | --- |
| `flag` (core) | `cfgflag.Define(fs, s)` | `cfgflag.New(fs)` |
| pflag, cobra | `cfgpflag.Define(fs, s)` | `cfgpflag.New(cmd.Flags())` |
| urfave/cli v3 | `flags, err := cfgurfave.Flags(s)` | `cfgurfave.New(cmd)` |
| kong | `kong.Parse(&cli, cfgkong.Options(s))` | `cfgkong.New(ctx)` |

Each takes `cfgflag.Option`s, like `cfgflag.Separator(".")`, on both sides: give
both the same. Every flag layer reads only flags the user actually gave, so the
default shown in help never overrides a file. Generated flags check their values
while parsing: a bad int, or a value outside `OneOf`, fails the parse with the
CLI's usual message. The layers also read flags the program defined itself, matched
by name.

Help shows each flag's usage, choices and default, and what it takes as
`Key.TypeName` names it: `int`, `duration`, `ints` for a list, a converter's names
from `Named`. pflag shows the type next to every flag. kong shows it in place of
the default when there is none, a list as one element that `Key.ElemTypeName`
names (`--port=INT`, `--tags=STRING,...`), so a converted list takes the
converter's one-value name. urfave shows `value`. The stdlib `flag` shows every generated flag as `value` on its own, so set
`fs.Usage = func() { cfgflag.PrintDefaults(fs) }`, which prints one entry per key
with its short name and type.

## Subcommands

A subcommand with flags of its own gets a config type of its own. Untagged embeds
flatten, so the combined type keeps the paths, and with them the flag and env
names, of its parts:

```go
type Config struct {                // what every command shares
	LogLevel string `flag:",short=l"`
	Theme    string
}

type ServeOpts struct {             // the flags only serve has
	Port   int  `flag:",short=p"`
	DryRun bool
}

type Serve struct {                 // serve's config: log_level, theme, port, dry_run
	Config
	ServeOpts
}

// one list of layers for every command's type
func layers[T any](b cfg.Builder[T]) cfg.Builder[T] {
	return b.Layer("user", userFile, cfg.Writable()).Layer("env", cfgenv.New("APP"))
}

// shared flags on root, serve's own on serve: no name is defined twice
shared, _ := cfg.New[Config]().Schema()
err = cfgpflag.Define(root.PersistentFlags(), shared)
own, _ := cfg.New[ServeOpts]().Schema()
err = cfgpflag.Define(serve.Flags(), own)

// in serve's RunE: cmd.Flags() holds serve's flags and the inherited ones
r, err := layers(cfg.New[Serve]()).Layer("flags", cfgpflag.New(cmd.Flags())).Load(cmd.Context())
```

Flags shared by every command, like a database DSN, belong on root as persistent
flags, defined once. A `config show` or `config set` command loads the widest type,
so it knows every key. `examples/cobra` runs this.

## Writing back

A layer takes writes only when added with `Writable()`, and it must implement
`cfg.Saver`. File layers do. Env, flags and defaults never take writes.

```go
r.Set("user", &C.Theme, "light")          // typed, through a handle of T
r.Unset("user", &C.DB.DSN)                // a lower layer shows through again
r.SetPath("user", "port", "9000")         // from text, for `app config set port 9000`
r.UnsetPath("user", "port")
r.Pending()                               // unsaved changes?
r.Save(ctx)
```

A write is converted and checked like a loaded value, stored in its typed form (the
`"9000"` above is written as a number), and shows in `Value()` at once. `Save` hands
each changed layer only its pending changes. For a file:

- The file is read fresh and the changes are applied to it, so keys another process
  wrote since `Load` survive, and so do keys the schema does not know.
- A parser that implements `cfgfile.Patcher` edits the file in place. `cfgyaml`
  keeps comments, key order, indent, sequence style, blank lines and CRLF.
  `cfgjson` keeps key order and copies every untouched value as written. `cfgtoml`
  decodes, changes and encodes the file whole.
- The write goes to a temporary file that is renamed over the original. A new file
  gets `Perm` (0o600) and missing directories are created. A symlinked file is
  written through, so the link stays.
- The layer is read again afterwards. A failed save keeps its changes pending.
- The error covers only the layers written. A bad value in another layer was
  reported by `Load` and does not fail a save.

## Checks and errors

`Load` reports problems without giving up. Every problem goes into one joined error,
and the result comes back with everything else applied:

| Problem | Error | Effect |
| --- | --- | --- |
| a layer fails to load (bad syntax, required file missing) | `*LayerError` with `Layer` | the layer is empty |
| a layer returns a value no write could store, like a channel | `*LayerError` with `Layer` and `Path` | the value is dropped, the lower layer's value stays |
| a value does not fit its field, or fails `OneOf`/`Check` | `*LayerError` with `Layer` and `Path` | the lower layer's value stays |
| a value stands where a section belongs, like `database: "x"` | `*LayerError` with `Layer` and `Path` | the section's fields keep the lower layers' values |
| a required field no layer set | wraps `ErrRequired` | |
| the config type's own `Validate() error`, for rules that span fields | as returned | |

```go
r, err := b.Load(ctx)
if le, ok := errors.AsType[*cfg.LayerError](err); ok {
	log.Printf("ignoring %s in %s", le.Path, le.Layer)  // run degraded
}
```

Only a broken setup returns a nil result: a bad schema, an empty or repeated layer
name, or a `Writable` layer that is no `Saver`. Keys the schema does not know are no
error; `r.Unknown()` lists them per layer for a program that wants them to be.

## Peeking before loading

A program that needs one value before the rest, like a config path, a log level for
early logging, or a profile that decides which layers to add, peeks:

```go
path, _, err := b.Peek(ctx, &C.ConfigPath)   // reads from the top layer down
if path != "" {
	b = b.Layer("explicit", cfgfile.New(path, cfgyaml.Parser).Required())
}
r, err := b.Load(ctx)
```

`Peek` reads layers from the top down and stops at the first one whose value fits
the field and passes `OneOf` and `Check`, so a value from flags or env opens no
file. A value that does not fit is reported and skipped, as in a merge. Unset, it
returns the default with origin `defaults`, or the zero value with origin `""`.
Required fields, unknown keys and `Validate` need the whole config, so they are left
to `Load`. Nothing is kept: `Load` reads every layer again.

A peeked value only decides what the program does next; `Load` does not check it
again. If the file a peeked profile picked sets the profile itself, the loaded
config can name another profile than the one whose file was read. Keep such a
field out of the files it chooses, or compare the two after `Load`:

```go
profile, _, err := b.Peek(ctx, &C.Profile)    // err: a layer value was skipped
if profile != "" {
	b = b.Layer("profile", cfgfile.New("app."+profile+".yaml", cfgyaml.Parser))
}
r, err := b.Load(ctx)
if r != nil && r.Value().Profile != profile {
	return fmt.Errorf("app.%s.yaml sets profile %q", profile, r.Value().Profile)
}
```

## Your own source

A layer is any type with `Load`. One that reads a secret store finds its fields by
its own tag, and the core needs no change for it (the runnable version is
`Example_customLayer`):

```go
type Service struct {
	Token string `cfg:",secret" vault:"kv/app#token" env:"-"`
}

func (v vault) Load(ctx context.Context, s *cfg.Schema) (map[string]any, error) {
	values := map[string]any{}
	for _, k := range s.Keys() {
		if ref, ok := k.Tag.Lookup("vault"); ok {
			values[k.Path] = v.read(ctx, ref)
		}
	}
	return cfg.Unflatten(values), nil
}
```

Data that is not a name, or that a program sets in code, goes in an attribute: the
adapter exports a constructor for `cfg.Attr` under a key type of its own, and reads
it back with `k.Attr(key)`, as `cfgenv.Name` and `cfgflag.Short` do.

A source that can be written to also implements `Save(ctx, cfg.Changes)`. The
changes are keyed by path, so a saver with names of its own keeps the schema `Load`
was given and maps each path back through it.

## Seeing where values come from

```go
r.Origin("database.dsn")   // "env"
r.Entries()                // []Entry{Path, Value, Origin}, set secrets as "******"
r.Explain(os.Stdout)
```

```
PATH           VALUE     ORIGIN
log_level      info      defaults
database.type  postgres  system
database.dsn   ******    env
theme          dark      user
port           9000      flags
```

## Adapters

Layers live under `layer/`, file parsers under `parser/`. Every package name starts
with `cfg`, so it does not clash with the library it adapts. Adapters with a
dependency are their own modules, so a program pulls in only what it uses.

| Package | For | Module | Writes keep comments |
| --- | --- | --- | --- |
| `layer/cfgfile` | files, with any parser | core | per parser |
| `layer/cfgenv` | environment variables | core | |
| `layer/cfgflag` | stdlib `flag` | core | |
| `parser/cfgjson` | JSON, through `encoding/json/v2` | core | no comments in JSON; untouched values stay byte for byte |
| `parser/cfgyaml` | YAML, through `go.yaml.in/yaml/v4` | own | yes |
| `parser/cfgtoml` | TOML, through `pelletier/go-toml/v2` | own | no: rewritten whole |
| `layer/cfgpflag` | pflag and cobra | own | |
| `layer/cfgurfave` | urfave/cli v3 | own | |
| `layer/cfgkong` | kong | own | |

## Extending

```go
// package cfg
type Layer interface {
	Load(ctx context.Context, s *Schema) (map[string]any, error)
}
type Saver interface { // optional, for Writable layers
	Layer
	Save(ctx context.Context, c Changes) error
}

// package cfgfile
type Parser interface {
	Extensions() []string // for cfgfile.Auto
	Decode(data []byte) (map[string]any, error)
	Encode(doc map[string]any) ([]byte, error)
}
type Patcher interface { // optional, for in-place edits
	Patch(orig []byte, c cfg.Changes) ([]byte, error)
}
```

A layer returns a nested document. A layer that finds values by path, like the
environment, builds it with `cfg.Unflatten`. The core flattens it against the
schema, notes the keys it does not know, and turns every value into a plain one,
path by path: `int`, `[]string`, `time.Duration`, text types and `Valuer` types all
work, so a parser or a CLI library may return what it gives. A value no write could
store is dropped and reported for its path, and one odd value does not cost the rest
of the layer. The core copies what it keeps, so it never writes to a layer's maps.

`Changes.Set` holds plain values: nil, `string`, `bool`, `int64`, `uint64`, finite
`float64`, and `[]any` or `map[string]any` of those. `ApplyChanges` applies changes
to a decoded document, and `Key.Parse` converts and checks one value the way a merge
does. `Key.IsBool`, `IsList`, `IsMap`, `TypeName`, `ElemTypeName` and
`DefaultText` tell a CLI adapter what kind of flag to make and how help shows it;
`Key.Tag` and `Key.Attr` carry what is yours. CLI adapters build on
`cfgflag.Value`, `cfgflag.Flags` and `cfgflag.Help`, which adds the choices to the
usage.

## Technical decisions

### Layers hold plain values, not copies of T

Decoding every layer into its own `T` cannot tell "unset" from "zero" without
pointer fields everywhere, or a separate "is it set" query per key. A layer here is a sparse document the core flattens into a map from
path to plain value, so absence is just a missing key, and the merge converts each
value once, into the field it lands in.

### The core knows no source

The core holds what every source shares: paths, types, conversion, the constraints
(`required`, `secret`, `OneOf`, `Check`, `Validate`), the merge, origins and writes
as changes. Env names, flag names, shorts and separators belong to one kind of
source each, so they live in that source's package, read from its own tag or from
an attribute set with `With`. A token vault, a keyring or a remote store then gets
the same treatment as env and flags without a change to the core, and a program
that uses no flags carries no flag options.

### Writes carry changes, not state

Saving by marshalling the merged config into the user file leaks env, flag and
default values into it, where they stick. Here a layer only ever holds its own
values, `Set` records a change, and `Save` applies just the changes to the file as
it is at save time. The writeback tests assert both: no foreign values in the file,
and a concurrent edit survives.

### Handles instead of string paths or closures

Field definitions and typed writes need to name a field. Strings break silently on a
rename. A closure (`func(c *Config) *string { return &c.Theme }`) is typed but noisy.
A registered handle, as ant does it, gives `&C.Theme`: short, compiler-checked, and
usable both at definition time and for `Set`. The registry maps the address and type
of every handle field to (owning type, index), so a definition made on a nested
type's handle also applies wherever that type is embedded.

The schema type is `Key`, not `Field`, so that `cfg.Field(&C.X)` stays the short
name for what users write most.

### Overrides are absolute, and collisions are errors

`env:"DB_DSN"` on a struct used twice would give two fields one variable. Rather than
prefixing overrides by position, the schema refuses duplicate paths, and each adapter
refuses duplicate names of its own: `cfgenv` two keys on one variable, `cfgflag` two
keys on one flag or short. Derived names collide only when a snake_case name meets
a nested path, which a separator option resolves.

### Lists and maps replace, they do not merge

A later layer's list or map replaces the lower one whole. Merging maps key by key
would need a way to delete a key from a lower layer, and appending lists makes the
result depend on the layer count. Replacing keeps "this layer says X" literal.

### Checks run per value, validation runs per load

`OneOf` and `Check` run on every value of every layer, and on `Set` and on generated
flags, so a bad value is rejected where it comes from and the lower value stays.
Whole-config validation (`Validate`) needs the merged result, so it runs only in
`Load`.

### Peeking reads from the top, and keeps nothing

A `Layer` returns all it holds at once, so `Peek` reads whole layers, but only from
the top down to the first that sets the field. Usually that is the flags or the env,
and no file is opened. It keeps nothing: a cache would be state next to an
immutable builder, and the value it saves, one more read of a small file, is not
worth a second loader type. `Load` always means "read now", which is how a program
reloads.

### Each CLI's own idea of "set"

pflag and stdlib `flag` report changed flags through `Visit`, and urfave through
`IsSet`. kong marks a flag as `Set` when it applies a `default` tag, which would let
help defaults override files. The kong layer therefore reads the parse trace
(`ctx.Path`), which holds only flags that were actually given.

### JSON options are json/v2's own

`cfgjson.New(opts ...json.Options)` passes its options straight to
`encoding/json/v2` after the defaults (two-space indent, sorted keys), so
`jsontext.WithIndent("\t")`, `jsontext.Multiline(false)` or
`jsontext.EscapeForHTML(true)` work as documented there, and no second option set
needs learning. Duplicate keys are an error, as in json/v2.

The options shape new files. A patched file keeps its own style: `Patch` copies
every value it does not change byte for byte, and lays out only the objects on a
changed path, with the file's indent, spacing and line endings. An inline object
stays inline. Only what the file does not show, like the indent of a file with no
nested lines, comes from the options.

### YAML keeps its blank lines by hand

`yaml.Node` keeps comments and order but not blank lines. `cfgyaml` counts the
blank lines above every key and sequence item before patching. After dumping, it
re-parses the output and walks both trees, which have the same shape, then puts the
lines back. Lines are only inserted before nodes, so block scalars are never touched.

### ScanCfg, not Scan

`Scanner` and `Valuer` mirror `database/sql`, but the methods are `ScanCfg` and
`CfgValue`. A type that already implements `sql.Scanner` for its column format can
then have a different config format without the two colliding.

### Converters belong to the builder

A converter changes how a type reads, which a global registry would change for every
config in the program, libraries included. On the builder it affects only the
configs built from it, so it is passed like definitions are, and nothing has to be
registered in an `init`. The schema and each `Key` carry the converters, so
`Key.Parse` and every CLI adapter use them without knowing they exist.

### Layers are values, named where they are added

The built-in layers implement the same `Layer` interface as anything a program
writes, so nothing about files, env or flags is special to the builder. A layer does
not name itself: the same `cfgfile.New(...)` can be "user" in one program and
"local" in another, and `Origin` and `Set` speak the program's names. Options that
only make sense for one kind of layer, like `Required` for files, sit on that
layer's value instead of on the builder.

### Explicit parsers, extension as a helper

`cfgfile.New(path, parser)` names the format, so a file called `config` or a
`--config` path with an odd suffix still works, and no parser is linked in unless it
is named. `cfgfile.Auto` picks among the parsers it is given by extension, for
programs that accept several formats.

### Submodules instead of build tags

Optional dependencies live in their own modules, so a program using only YAML and
cobra never sees kong or toml in its `go.sum`. The cost is a release step per module
(see [Releasing](#releasing)).

## Testing

```sh
just work               # once: a go.work, so the adapters use this checkout's core
just check              # fmt, fix, vet, test in the core module
just all check          # the same in every module, examples included
just all lint           # staticcheck in every module
```

The adapters require the released core. Without a `go.work` (git ignores it), they
build against that release, not against changes to the core next to them. CI
(`.github/workflows/ci.yml`) creates one too and runs gofmt, vet, staticcheck and
`go test -race` in every module, so the adapters build against the core of the same
commit.

`vet` runs with `-composites=false`, because complete structs are written as
positional literals on purpose. The race detector needs cgo. On a machine without it:

```sh
docker run --rm -v "$PWD":/src -w /src -e CGO_ENABLED=1 golang:1.27 go test -race ./...
```

Add `-w /src/parser/cfgyaml` and so on for the adapters. Mount the repository root,
so the container sees the `go.work` and the core next to them.

## Project layout

| File | Holds |
| --- | --- |
| `doc.go` | the package overview |
| `type_builder.go` | `Builder`, `Load` |
| `type_peek.go` | `Peek`: one value before the rest |
| `type_schema.go` | `Schema`, `Key`, the struct walk, tag parsing |
| `type_def.go` | `Fields` handles, `Field`/`FieldDef`, `Attr` |
| `type_layer.go` | `Layer`, `Saver`, `Changes`, `Writable`, reading a layer |
| `type_result.go` | `Result`, the merge, `Unknown` |
| `type_write.go` | `Set`/`Unset`/`Save`, `ApplyChanges` |
| `type_value.go` | `Scanner`, `Valuer` |
| `type_converter.go` | `Converter`, `Builder.Convert` |
| `convert.go` | plain values to fields and back |
| `errors.go` | `LayerError` |
| `validate.go` | required, `Validator` |
| `explain.go` | `Entries`, `Explain` |
| `layer/cfgfile/` | the file layer, `Parser`, `Patcher`, atomic writes, `SystemDir`/`UserDir`/`InDir` |
| `layer/cfgenv/`, `layer/cfgflag/` | the env and stdlib flag layers, with their naming; `cfgflag` names flags and writes help text for every CLI adapter |
| `parser/cfgjson/` | the JSON parser |
| `parser/cfgyaml/`, `parser/cfgtoml/` | parser modules |
| `layer/cfgpflag/`, `layer/cfgurfave/`, `layer/cfgkong/` | CLI adapter modules |
| `examples/` | runnable programs and a syntax cheat sheet, its own module |

## Releasing

Every adapter requires a released core, so a release goes in two steps:

1. Tag the core and push the tag: `git tag v0.2.0 && git push origin v0.2.0`.
2. Once the proxy has it, `just pin v0.2.0` makes each adapter require it (dropping
   any `replace`) and tidies every module. Commit that, then tag each adapter with
   its directory prefix (`parser/cfgyaml/v0.2.0`, `layer/cfgkong/v0.2.0` and so on)
   and push the tags.

An adapter that did not change may skip step 2's tag; it keeps working with a newer
core as long as the core stays compatible. `examples` is not published and keeps
its `replace` directives, so it always runs against the code next to it.

## Known gaps

- **Whole-config validation does not run on `Set`.** A write passes its field's
  checks, but a rule spanning fields is only checked by the next `Load`.
- **kong lists and maps are checked at load, not at parse.** Scalars fail the parse;
  a bad element in a list shows up as a `LayerError` from `Load`.
- **urfave help shows no types.** Every generated flag that takes a value shows as
  `value`; urfave has no per-flag slot for a type name.
- **No watching or reloading.** Call `Load` again.
- **`Value()` copies shallowly.** Maps, slices and pointers in it are shared with the
  result. Do not change them in place.
- **YAML limits.** A file holding only comments loses them on its first save, as it
  has no node to hang them on. A comment in a section whose keys are all commented
  out belongs to the next key for the YAML library, so writing into that section
  leaves it below. Files of several documents are refused rather than read in part.
  Removing a value an alias still points to is refused; replacing it keeps the
  anchor, and writing below an alias first copies the aliased mapping.
- **TOML saves drop comments.** Use YAML or JSON for files people edit by hand and
  the program writes to.
- **JSON layout is read from the first example.** The indent, spacing and line
  ending of the parts `cfgjson` writes itself follow the first of each the file
  shows. An object a save changes is laid out again, so unusual padding inside it,
  like `{ "a" : 1 }`, becomes the file's usual spacing; its keys keep their
  spelling and everything untouched stays byte for byte.

## License

Apache-2.0; see [LICENSE](LICENSE). Copies and forks, changed or not, keep the
license and [NOTICE](NOTICE), and changed files say that they were changed.
