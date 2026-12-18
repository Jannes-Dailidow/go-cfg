// Command cobra shows go-cfg with cobra: flags from the schema, config commands,
// and a subcommand with flags of its own.
//
//	go run ./cobra serve -p 9000
//	go run ./cobra serve --dry-run
//	go run ./cobra --config demo.yaml config set theme dark
//	go run ./cobra --config demo.yaml config show
package main

import (
	"fmt"
	"os"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgenv"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/jannes-dailidow/go-cfg/layer/cfgpflag"
	"github.com/jannes-dailidow/go-cfg/parser/cfgyaml"
	"github.com/spf13/cobra"
)

// Config is what every command shares; its flags are persistent.
type Config struct {
	LogLevel string   `flag:",short=l" help:"log level"`
	Theme    string   `help:"ui theme"`
	DB       Database `cfg:"database"`
}

type Database struct {
	Type string `help:"sqlite or postgres"`
	DSN  string `cfg:"dsn,secret" help:"connection string"`
}

// ServeOpts are the flags only serve has.
type ServeOpts struct {
	Port   int  `flag:",short=p" help:"port to listen on"`
	DryRun bool `help:"print the config and stop"`
}

// Serve is serve's config. Untagged embeds flatten, so the paths, and with them
// the flag names, stay those of Config and ServeOpts.
type Serve struct {
	Config
	ServeOpts
}

var (
	defaults  = Config{LogLevel: "info", DB: Database{"sqlite", "./app.db"}}
	serveOpts = ServeOpts{Port: 8080}

	// configPath comes from --config and replaces the user file.
	configPath string
)

// layers lists the layers once, for every command's config type.
func layers[T any](b cfg.Builder[T]) cfg.Builder[T] {
	user := cfgfile.New(cfgfile.InDir(cfgfile.UserDir("go-cfg-example"), "config.yaml"), cfgyaml.Parser)
	if configPath != "" {
		user = cfgfile.New(configPath, cfgyaml.Parser).Required()
	}
	return b.Layer("user", user, cfg.Writable()).Layer("env", cfgenv.New("APP"))
}

// load reads b's layers with the command's flags on top. cmd.Flags() holds the
// inherited persistent flags too. A bad single value is a warning; only a broken
// setup stops the command.
func load[T any](cmd *cobra.Command, b cfg.Builder[T]) (*cfg.Result[T], error) {
	r, err := layers(b).Layer("flags", cfgpflag.New(cmd.Flags())).Load(cmd.Context())
	if r != nil && err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "warning:", err)
		err = nil
	}
	return r, err
}

// all is the builder of every key, for serve and for the config commands.
func all() cfg.Builder[Serve] {
	return cfg.New[Serve]().Defaults(Serve{defaults, serveOpts})
}

func main() {
	root := &cobra.Command{Use: "app", Short: "go-cfg with cobra", SilenceUsage: true}
	root.PersistentFlags().StringVar(&configPath, "config", "", "config file to use instead of the user one")

	serve := &cobra.Command{
		Use:   "serve",
		Short: "serve, with flags of its own",
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := load(cmd, all())
			if err != nil {
				return err
			}
			c := r.Value()
			if c.DryRun {
				return r.Explain(cmd.OutOrStdout())
			}
			fmt.Fprintf(cmd.OutOrStdout(), "serving on :%d with %s, theme %q, log level %s\n", c.Port, c.DB.Type, c.Theme, c.LogLevel)
			return nil
		},
	}

	show := &cobra.Command{
		Use:   "show",
		Short: "print every value and its origin",
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := load(cmd, all())
			if err != nil {
				return err
			}
			return r.Explain(cmd.OutOrStdout())
		},
	}
	set := &cobra.Command{
		Use:   "set KEY VALUE",
		Short: "write a value to the user file",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := load(cmd, all())
			if err != nil {
				return err
			}
			if err := r.SetPath("user", args[0], args[1]); err != nil {
				return err
			}
			return r.Save(cmd.Context())
		},
	}
	config := &cobra.Command{Use: "config", Short: "show or change the config"}
	config.AddCommand(show, set)
	root.AddCommand(serve, config)

	// flags from the schemas, before anything is parsed: shared ones on root,
	// serve's own on serve
	shared, err := cfg.New[Config]().Defaults(defaults).Schema()
	must(err)
	must(cfgpflag.Define(root.PersistentFlags(), shared))
	own, err := cfg.New[ServeOpts]().Defaults(serveOpts).Schema()
	must(err)
	must(cfgpflag.Define(serve.Flags(), own))

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
