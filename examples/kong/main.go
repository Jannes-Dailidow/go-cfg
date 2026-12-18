// Command kong shows go-cfg with kong: flags from the schema and config commands.
//
//	go run ./kong -p 9000
//	go run ./kong --config demo.yaml config set theme dark
//	go run ./kong --config demo.yaml config show
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/alecthomas/kong"
	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgenv"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/jannes-dailidow/go-cfg/layer/cfgkong"
	"github.com/jannes-dailidow/go-cfg/parser/cfgyaml"
)

type Config struct {
	LogLevel string `flag:",short=l" help:"log level"`
	Theme    string `help:"ui theme"`
	Port     int    `flag:",short=p" help:"port to listen on"`
}

// cli is the program's own grammar; the config flags are added by cfgkong.Options.
type cli struct {
	Config string `help:"config file to use instead of the user one"`

	Serve struct{} `cmd:"" default:"1" help:"serve (the default)"`
	Cfg   struct {
		Show struct{} `cmd:"" help:"print every value and its origin"`
		Set  struct {
			Key   string `arg:""`
			Value string `arg:""`
		} `cmd:"" help:"write a value to the user file"`
	} `cmd:"" name:"config" help:"show or change the config"`
}

// builder lists the defaults and layers; a path from --config replaces the user
// file and must exist.
func builder(configPath string) cfg.Builder[Config] {
	user := cfgfile.New(cfgfile.InDir(cfgfile.UserDir("go-cfg-example"), "config.yaml"), cfgyaml.Parser)
	if configPath != "" {
		user = cfgfile.New(configPath, cfgyaml.Parser).Required()
	}
	return cfg.New[Config]().
		Defaults(Config{LogLevel: "info", Port: 8080}).
		Layer("user", user, cfg.Writable()).
		Layer("env", cfgenv.New("APP"))
}

func main() {
	s, err := builder("").Schema()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var c cli
	// flags from the schema, embedded into the grammar before parsing
	kctx := kong.Parse(&c, kong.Description("go-cfg with kong"), cfgkong.Options(s))

	ctx := context.Background()
	r, err := builder(c.Config).Layer("flags", cfgkong.New(kctx)).Load(ctx)
	if r == nil {
		kctx.FatalIfErrorf(err)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning:", err)
	}

	switch kctx.Command() {
	case "serve":
		v := r.Value()
		fmt.Printf("serving on :%d, theme %q, log level %s\n", v.Port, v.Theme, v.LogLevel)
	case "config show":
		err = r.Explain(os.Stdout)
	case "config set <key> <value>":
		if err = r.SetPath("user", c.Cfg.Set.Key, c.Cfg.Set.Value); err == nil {
			err = r.Save(ctx)
		}
	}
	kctx.FatalIfErrorf(err)
}
