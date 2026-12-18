package cfg_test

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgenv"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/jannes-dailidow/go-cfg/layer/cfgflag"
	"github.com/jannes-dailidow/go-cfg/parser/cfgjson"
)

// Base is shared by several tools, and its package exports its definitions.
type Base struct {
	LogLevel string `flag:",short=l" help:"log level"`
}

var base = cfg.Fields[Base]()

func BaseDefs() []cfg.Def {
	return []cfg.Def{
		cfg.Field(&base.LogLevel).OneOf("debug", "info", "warn"),
	}
}

type Database struct {
	Type string `help:"sqlite or postgres"`
	DSN  string `cfg:"dsn,secret"`
}

type Config struct {
	Base
	DB    Database `cfg:"database"`
	Theme string
	Port  int `flag:",short=p"`
}

var C = cfg.Fields[Config]()

func Example() {
	dir, _ := os.MkdirTemp("", "cfg-example")
	defer os.RemoveAll(dir)
	system := filepath.Join(dir, "system.json")
	user := filepath.Join(dir, "user.json")
	_ = os.WriteFile(system, []byte(`{"database": {"type": "postgres", "dsn": "postgres://db"}}`), 0o600)
	_ = os.WriteFile(user, []byte(`{"theme": "dark"}`), 0o600)
	os.Setenv("APP_DATABASE_DSN", "postgres://override")
	defer os.Unsetenv("APP_DATABASE_DSN")

	b := cfg.New[Config]().Define(BaseDefs()...).
		Defaults(Config{LogLevel: "info", DB: Database{Type: "sqlite", DSN: "./app.db"}, Port: 8080}).
		Define(cfg.Field(&C.Port).Check(func(p int) error {
			if p < 1 || p > 65535 {
				return fmt.Errorf("port %d out of range", p)
			}
			return nil
		})).
		Layer("system", cfgfile.New(system, cfgjson.Parser)).
		Layer("user", cfgfile.New(user, cfgjson.Parser), cfg.Writable()).
		Layer("env", cfgenv.New("APP"))

	// flags come from the schema, before anything is loaded
	s, _ := b.Schema()
	fs := flag.NewFlagSet("app", flag.ContinueOnError)
	_ = cfgflag.Define(fs, s)
	_ = fs.Parse([]string{"-p", "9000"})

	r, err := b.Layer("flags", cfgflag.New(fs)).Load(context.Background())
	if err != nil {
		fmt.Println(err)
		return
	}
	_ = r.Explain(os.Stdout)

	// a TUI changes the theme: only the user layer is written
	_ = r.Set("user", &C.Theme, "light")
	_ = r.Save(context.Background())
	data, _ := os.ReadFile(user)
	fmt.Print(string(data))

	// Output:
	// PATH           VALUE     ORIGIN
	// log_level      info      defaults
	// database.type  postgres  system
	// database.dsn   ******    env
	// theme          dark      user
	// port           9000      flags
	// {"theme": "light"}
}

func ExampleBuilder_Peek() {
	os.Setenv("APP_PORT", "9000")
	defer os.Unsetenv("APP_PORT")
	b := cfg.New[Config]().Define(BaseDefs()...).Defaults(Config{LogLevel: "info", Port: 8080}).Layer("env", cfgenv.New("APP"))

	// one value first: reads layers from the top down, checks nothing else
	port, origin, _ := b.Peek(context.Background(), &C.Port)
	fmt.Println(port, "from", origin)

	// the rest later, all layers read anew
	r, _ := b.Load(context.Background())
	fmt.Println(r.Value().Port, r.Value().LogLevel)
	// Output:
	// 9000 from env
	// 9000 info
}

func ExampleBuilder_Load_errors() {
	os.Setenv("APP_LOG_LEVEL", "loud")
	defer os.Unsetenv("APP_LOG_LEVEL")
	r, err := cfg.New[Config]().Define(BaseDefs()...).Defaults(Config{LogLevel: "info"}).Layer("env", cfgenv.New("APP")).Load(context.Background())
	fmt.Println(err)
	fmt.Println(r.Value().LogLevel, "from", r.Origin("log_level"))
	// Output:
	// cfg: layer env: log_level: loud is not one of debug,info,warn
	// info from defaults
}

// vault stands in for a secret store. It is a layer like any other: it fills the
// fields that carry its own tag, and the core knows nothing about it.
type vault map[string]string

// [vault] implements [cfg.Layer]
var _ cfg.Layer = vault{}

func (v vault) Load(_ context.Context, s *cfg.Schema) (map[string]any, error) {
	values := map[string]any{}
	for _, k := range s.Keys() {
		if ref, ok := k.Tag.Lookup("vault"); ok {
			if secret, ok := v[ref]; ok {
				values[k.Path] = secret
			}
		}
	}
	return cfg.Unflatten(values), nil
}

type Service struct {
	URL   string
	Token string `cfg:",secret" vault:"kv/app#token" env:"-"`
}

func Example_customLayer() {
	r, err := cfg.New[Service]().
		Defaults(Service{URL: "https://api.example.com"}).
		Layer("env", cfgenv.New("APP")).
		Layer("vault", vault{"kv/app#token": "s3cret"}).
		Load(context.Background())
	if err != nil {
		fmt.Println(err)
		return
	}
	_ = r.Explain(os.Stdout)
	fmt.Println(r.Value().Token == "s3cret")
	// Output:
	// PATH   VALUE                    ORIGIN
	// url    https://api.example.com  defaults
	// token  ******                   vault
	// true
}
