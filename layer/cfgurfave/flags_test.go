package cfgurfave

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/jannes-dailidow/go-cfg/layer/cfgflag"
	"github.com/jannes-dailidow/go-cfg/parser/cfgjson"
	"github.com/urfave/cli/v3"
)

type config struct {
	LogLevel string `flag:",short=l" help:"log level"`
	Port     int    `flag:",short=p"`
	Verbose  bool
	Tags     []string
	Theme    string
	Debug    *bool
}

var def = config{"info", 8080, false, nil, "", nil}

func mustFlags(t *testing.T, s *cfg.Schema, opts ...cfgflag.Option) []cli.Flag {
	t.Helper()
	flags, err := Flags(s, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return flags
}

// run parses args with b's flags plus extra, and loads b with them as the top layer.
func run(t *testing.T, b cfg.Builder[config], args []string, extra ...cli.Flag) (*cfg.Result[config], error) {
	t.Helper()
	s, err := b.Schema()
	if err != nil {
		t.Fatal(err)
	}
	var r *cfg.Result[config]
	cmd := &cli.Command{
		Name:      "app",
		Flags:     append(mustFlags(t, s), extra...),
		Writer:    io.Discard,
		ErrWriter: io.Discard,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			var err error
			r, err = b.Layer("flags", New(cmd)).Load(ctx)
			return err
		},
	}
	err = cmd.Run(t.Context(), append([]string{"app"}, args...))
	return r, err
}

func TestFlagsShowShortsUsageChoicesAndDefaults(t *testing.T) {
	C := cfg.Fields[config]()
	s, _ := cfg.New[config]().Defaults(def).Define(cfg.Field(&C.LogLevel).OneOf("debug", "info")).Schema()
	var help strings.Builder
	cmd := &cli.Command{Name: "app", Flags: mustFlags(t, s), Writer: &help}
	if err := cmd.Run(t.Context(), []string{"app", "--help"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--log-level", "-l", "log level (one of: debug, info)", "(default: info)", "8080"} {
		if !strings.Contains(help.String(), want) {
			t.Errorf("help lacks %q:\n%s", want, help.String())
		}
	}
}

func TestOnlySetFlagsOverrideLowerLayers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(path, []byte(`{"log_level": "warn", "theme": "dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	b := cfg.New[config]().Defaults(def).Layer("file", cfgfile.New(path, cfgjson.Parser))
	r, err := run(t, b, []string{"-p", "9000", "--verbose", "--debug", "--tags", "a,b", "--tags", "c"})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Value()
	if c.Port != 9000 || !c.Verbose || c.Debug == nil || !*c.Debug || !reflect.DeepEqual(c.Tags, []string{"a", "b", "c"}) {
		t.Fatalf("flags: %+v", c)
	}
	if c.LogLevel != "warn" || c.Theme != "dark" {
		t.Fatalf("unset flags overrode: %+v", c)
	}
}

func TestBadValuesFailWhileParsing(t *testing.T) {
	if _, err := run(t, cfg.New[config](), []string{"--port", "x"}); err == nil {
		t.Fatal("bad int accepted")
	}
}

func TestBoolChecksFailWhileParsing(t *testing.T) {
	C := cfg.Fields[config]()
	b := cfg.New[config]().Define(cfg.Field(&C.Verbose).Check(func(v bool) error {
		if v {
			return errors.New("no verbose here")
		}
		return nil
	}))
	r, err := run(t, b, []string{"--verbose"})
	if err == nil || r != nil {
		t.Fatalf("check ran at load, not while parsing: %v", err)
	}
}

func TestNewReadsTheProgramsOwnFlags(t *testing.T) {
	var r *cfg.Result[config]
	cmd := &cli.Command{
		Name: "app",
		Flags: []cli.Flag{
			&cli.IntFlag{Name: "port"},
			&cli.StringSliceFlag{Name: "tags"},
			&cli.StringFlag{Name: "theme", Value: "blue"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			var err error
			r, err = cfg.New[config]().Defaults(def).Layer("flags", New(cmd)).Load(ctx)
			return err
		},
	}
	if err := cmd.Run(t.Context(), []string{"app", "--port", "7", "--tags", "a", "--tags", "b"}); err != nil {
		t.Fatal(err)
	}
	c := r.Value()
	if c.Port != 7 || !reflect.DeepEqual(c.Tags, []string{"a", "b"}) || c.Theme != "" {
		t.Fatalf("%+v", c)
	}
}

type dotted struct {
	LogLevel string
	Log      struct{ Level string }
}

func TestDottedFlagNames(t *testing.T) {
	b := cfg.New[dotted]()
	s, err := b.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Flags(s); err == nil {
		t.Fatal("clashing names accepted")
	}
	dots := cfgflag.Separator(".")
	var r *cfg.Result[dotted]
	cmd := &cli.Command{Name: "app", Flags: mustFlags(t, s, dots), Writer: io.Discard, ErrWriter: io.Discard,
		Action: func(ctx context.Context, cmd *cli.Command) error {
			r, err = b.Layer("flags", New(cmd, dots)).Load(ctx)
			return err
		}}
	if err := cmd.Run(t.Context(), []string{"app", "--log.level", "debug", "--log-level", "warn"}); err != nil {
		t.Fatal(err)
	}
	if c := r.Value(); c.Log.Level != "debug" || c.LogLevel != "warn" {
		t.Fatalf("%+v", c)
	}
}
