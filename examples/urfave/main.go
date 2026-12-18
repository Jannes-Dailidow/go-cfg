// Command urfave shows go-cfg with urfave/cli v3: flags from the schema and
// config commands.
//
//	go run ./urfave -p 9000
//	go run ./urfave --config demo.yaml config set theme dark
//	go run ./urfave --config demo.yaml config show
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgenv"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/jannes-dailidow/go-cfg/layer/cfgurfave"
	"github.com/jannes-dailidow/go-cfg/parser/cfgyaml"
	"github.com/urfave/cli/v3"
)

type Config struct {
	LogLevel string `flag:",short=l" help:"log level"`
	Theme    string `help:"ui theme"`
	Port     int    `flag:",short=p" help:"port to listen on"`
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
	flags, err := cfgurfave.Flags(s)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	var r *cfg.Result[Config]
	cmd := &cli.Command{
		Name:  "app",
		Usage: "go-cfg with urfave/cli",
		// flags from the schema go straight into the command definition
		Flags: append(flags, &cli.StringFlag{Name: "config", Usage: "config file to use instead of the user one"}),
		// runs after parsing, before any subcommand
		Before: func(ctx context.Context, cmd *cli.Command) (context.Context, error) {
			var err error
			r, err = builder(cmd.String("config")).Layer("flags", cfgurfave.New(cmd)).Load(ctx)
			if r == nil {
				return ctx, err
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, "warning:", err)
			}
			return ctx, nil
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			c := r.Value()
			fmt.Fprintf(cmd.Root().Writer, "serving on :%d, theme %q, log level %s\n", c.Port, c.Theme, c.LogLevel)
			return nil
		},
		Commands: []*cli.Command{{
			Name:  "config",
			Usage: "show or change the config",
			Commands: []*cli.Command{
				{
					Name:  "show",
					Usage: "print every value and its origin",
					Action: func(_ context.Context, cmd *cli.Command) error {
						return r.Explain(cmd.Root().Writer)
					},
				},
				{
					Name:      "set",
					Usage:     "write a value to the user file",
					ArgsUsage: "KEY VALUE",
					Action: func(ctx context.Context, cmd *cli.Command) error {
						if cmd.NArg() != 2 {
							return errors.New("need KEY VALUE")
						}
						if err := r.SetPath("user", cmd.Args().Get(0), cmd.Args().Get(1)); err != nil {
							return err
						}
						return r.Save(ctx)
					},
				},
			},
		}},
	}

	if err := cmd.Run(context.Background(), os.Args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
