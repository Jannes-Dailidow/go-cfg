// Command basic is a tour of go-cfg with the standard library only: tags,
// definitions, layers, flags, errors and writing back.
//
//	cd examples/basic
//	go run . -p 9000 -tags a,b
//	APP_DATABASE_DSN=postgres://x go run .
//	go run . -log-level loud      # rejected while parsing
//	go run . -theme light -save   # writes theme to a file in the temp dir
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgenv"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/jannes-dailidow/go-cfg/layer/cfgflag"
	"github.com/jannes-dailidow/go-cfg/parser/cfgjson"
)

// Base could live in a shared package, which exports its definitions too.
type Base struct {
	LogLevel string `flag:",short=l" help:"log level"`
	Verbose  bool   `flag:",short=v" help:"talk more"`
}

var base = cfg.Fields[Base]()

// BaseDefs apply wherever Base is embedded or nested.
func BaseDefs() []cfg.Def {
	return []cfg.Def{
		cfg.Field(&base.LogLevel).OneOf("debug", "info", "warn", "error"),
	}
}

type Database struct {
	Type string `help:"sqlite or postgres"`
	DSN  string `cfg:"dsn,secret" help:"connection string"`
	Pool int
}

type Config struct {
	Base                   // untagged embed: log_level, verbose
	DB       Database      `cfg:"database"` // nested: database.type, database.dsn, ...
	Replica  *Database     // pointer struct: allocated only when a layer sets it
	Theme    string        `env:"COLOR_THEME"` // env APP_COLOR_THEME, flag -theme
	Port     int           `flag:",short=p"`   // flag -port and -p
	Timeout  time.Duration // "1m30s" from text, a number of nanoseconds from files
	Tags     []string      // "a,b" from env and flags, a list from files
	Labels   map[string]string
	Internal string `cfg:"-"`                // never loaded
	NoFlag   string `cfg:"no_flag" flag:"-"` // files and env only
}

// C is the handle for typed definitions and writes.
var C = cfg.Fields[Config]()

func main() {
	save := flag.Bool("save", false, "write -theme to the saved layer")

	saved := filepath.Join(os.TempDir(), "go-cfg-basic.json")
	b := cfg.New[Config]().
		// bottom layer: non-zero fields only
		Defaults(Config{LogLevel: "info", DB: Database{Type: "sqlite", DSN: "./app.db", Pool: 4}, Port: 8080, Timeout: 30 * time.Second}).
		// definitions in code win over tags, later ones over earlier ones
		Define(BaseDefs()...).
		Define(
			cfg.Field(&C.Port).Check(func(p int) error {
				if p < 1 || p > 65535 {
					return fmt.Errorf("port %d out of range", p)
				}
				return nil
			}),
			cfg.Field(&C.DB.Pool).Name("pool_size").Usage("connections"),
			cfg.Field(&C.Replica.DSN).Secret(),
		).
		// layers, lowest first, each under a name; missing files are empty layers
		Layer("system", cfgfile.New(cfgfile.InDir(cfgfile.SystemDir("go-cfg-basic"), "config.json"), cfgjson.Parser)).
		Layer("user", cfgfile.New(cfgfile.InDir(cfgfile.UserDir("go-cfg-basic"), "config.json"), cfgjson.Parser)).
		Layer("local", cfgfile.New("app.json", cfgjson.Parser)).
		// writable, and outside the repo, so -save leaves app.json alone
		Layer("saved", cfgfile.New(saved, cfgjson.Parser), cfg.Writable()).
		Layer("env", cfgenv.New("APP"))

	// the schema needs no I/O, so flags exist before parsing
	s, err := b.Schema()
	if err != nil {
		log.Fatal(err)
	}
	if err := cfgflag.Define(flag.CommandLine, s); err != nil {
		log.Fatal(err)
	}
	flag.Usage = func() { cfgflag.PrintDefaults(flag.CommandLine) }
	flag.Parse()

	r, err := b.Layer("flags", cfgflag.New(flag.CommandLine)).Load(context.Background())
	if r == nil {
		log.Fatal(err) // only a broken setup ends up here
	}
	// everything else is reported, and the rest still applies
	if le, ok := errors.AsType[*cfg.LayerError](err); ok {
		fmt.Printf("warning: %s: %s ignored: %v\n", le.Layer, le.Path, le.Err)
	} else if err != nil {
		fmt.Println("warning:", err)
	}

	c := r.Value()
	fmt.Printf("listening on :%d with %s (%d connections), log level %s\n", c.Port, c.DB.Type, c.DB.Pool, c.LogLevel)
	fmt.Println("port came from", r.Origin("port"))
	fmt.Println()
	_ = r.Explain(os.Stdout)

	if *save {
		// typed write through the handle; only the saved layer takes it
		if err := r.Set("saved", &C.Theme, c.Theme); err != nil {
			log.Fatal(err)
		}
		if err := r.Set("env", &C.Theme, c.Theme); errors.Is(err, cfg.ErrReadOnly) {
			fmt.Println("\nenv is read-only, as expected")
		}
		if err := r.Save(context.Background()); err != nil {
			log.Fatal(err)
		}
		fmt.Println("saved theme to", saved)
	}
}
