package cfgpflag

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/jannes-dailidow/go-cfg/layer/cfgflag"
	"github.com/jannes-dailidow/go-cfg/parser/cfgjson"
	"github.com/spf13/pflag"
)

type config struct {
	LogLevel string `flag:",short=l" help:"log level"`
	Port     int    `flag:",short=p"`
	Verbose  bool   `flag:",short=v"`
	Tags     []string
	Labels   map[string]string
	Timeout  time.Duration
	Theme    string
	Secret   string `flag:"-"`
}

var def = config{"info", 8080, false, nil, nil, time.Second, "", ""}

func newFlags(t *testing.T, s *cfg.Schema) *pflag.FlagSet {
	t.Helper()
	fs := pflag.NewFlagSet("app", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if err := Define(fs, s); err != nil {
		t.Fatal(err)
	}
	return fs
}

func TestDefineBeforeLoadShowsNamesShortsUsageAndDefaults(t *testing.T) {
	C := cfg.Fields[config]()
	s, err := cfg.New[config]().Defaults(def).Define(cfg.Field(&C.LogLevel).OneOf("debug", "info")).Schema()
	if err != nil {
		t.Fatal(err)
	}
	fs := newFlags(t, s)
	for name, want := range map[string][3]string{
		"log-level": {"l", "info", "string"},
		"port":      {"p", "8080", "int"},
		"verbose":   {"v", "", "bool"},
		"tags":      {"", "", "strings"},
		"labels":    {"", "", "key=value"},
		"timeout":   {"", "1s", "duration"},
	} {
		fl := fs.Lookup(name)
		if fl == nil {
			t.Fatalf("no flag %s", name)
		}
		if got := [3]string{fl.Shorthand, fl.DefValue, fl.Value.Type()}; got != want {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	if fs.Lookup("secret") != nil {
		t.Error(`flag:"-" got a flag`)
	}
	if !strings.Contains(fs.FlagUsages(), "log level (one of: debug, info)") {
		t.Error(fs.FlagUsages())
	}
}

func TestOnlyChangedFlagsOverrideLowerLayers(t *testing.T) {
	b := cfg.New[config]().Defaults(def)
	s, _ := b.Schema()
	fs := newFlags(t, s)
	err := fs.Parse([]string{"-p", "9000", "-v", "--tags", "a,b", "--tags", "c", "--labels", "x=1", "--labels", "y=2"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(path, []byte(`{"log_level": "warn", "theme": "dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := b.Layer("file", cfgfile.New(path, cfgjson.Parser)).Layer("flags", New(fs)).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c := r.Value()
	if c.Port != 9000 || !c.Verbose || !reflect.DeepEqual(c.Tags, []string{"a", "b", "c"}) ||
		!reflect.DeepEqual(c.Labels, map[string]string{"x": "1", "y": "2"}) {
		t.Fatalf("flags: %+v", c)
	}
	if c.LogLevel != "warn" || c.Theme != "dark" || c.Timeout != time.Second {
		t.Fatalf("unchanged flags overrode: %+v", c)
	}
	if r.Origin("port") != "flags" || r.Origin("log_level") != "file" {
		t.Fatalf("origins %s %s", r.Origin("port"), r.Origin("log_level"))
	}
}

func TestBadValuesFailWhileParsing(t *testing.T) {
	s, _ := cfg.New[config]().Schema()
	if err := newFlags(t, s).Parse([]string{"--port", "x"}); err == nil {
		t.Fatal("bad int accepted")
	}
	if err := newFlags(t, s).Parse([]string{"--timeout", "soon"}); err == nil {
		t.Fatal("bad duration accepted")
	}
}

func TestNewReadsTheProgramsOwnFlags(t *testing.T) {
	fs := pflag.NewFlagSet("app", pflag.ContinueOnError)
	fs.IntP("port", "p", 1, "")
	fs.StringSlice("tags", nil, "")
	fs.StringToString("labels", nil, "")
	fs.Bool("other", false, "")
	if err := fs.Parse([]string{"-p", "7", "--tags", "a,b", "--labels", "k=v", "--other"}); err != nil {
		t.Fatal(err)
	}
	r, err := cfg.New[config]().Defaults(def).Layer("flags", New(fs)).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c := r.Value()
	if c.Port != 7 || !reflect.DeepEqual(c.Tags, []string{"a", "b"}) || c.Labels["k"] != "v" {
		t.Fatalf("%+v", c)
	}
	if _, err := cfg.New[config]().Layer("flags", New(pflag.NewFlagSet("x", pflag.ContinueOnError))).Load(t.Context()); err == nil {
		t.Fatal("unparsed flag set accepted")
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
	fs := pflag.NewFlagSet("app", pflag.ContinueOnError)
	if err := Define(fs, s); err == nil {
		t.Fatal("clashing names accepted")
	}
	if err := Define(fs, s, cfgflag.Separator(".")); err != nil {
		t.Fatal(err)
	}
	if err := fs.Parse([]string{"--log.level", "debug", "--log-level", "warn"}); err != nil {
		t.Fatal(err)
	}
	r, err := b.Layer("flags", New(fs, cfgflag.Separator("."))).Load(t.Context())
	if c := r.Value(); err != nil || c.Log.Level != "debug" || c.LogLevel != "warn" {
		t.Fatalf("%v %+v", err, c)
	}
}

func TestFlagsFromDefineAreMatchedByKeyWhateverTheirName(t *testing.T) {
	type c struct{ Log struct{ Level string } }
	b := cfg.New[c]()
	s, err := b.Schema()
	if err != nil {
		t.Fatal(err)
	}
	fs := pflag.NewFlagSet("app", pflag.ContinueOnError)
	if err := Define(fs, s, cfgflag.Separator(".")); err != nil {
		t.Fatal(err)
	}
	if err := fs.Parse([]string{"--log.level", "debug"}); err != nil {
		t.Fatal(err)
	}
	r, err := b.Layer("flags", New(fs)).Load(t.Context())
	if err != nil || r.Value().Log.Level != "debug" {
		t.Fatalf("%v %+v", err, r.Value())
	}
}

func TestConvertedValuesTakeAnArgumentAndShowAsValue(t *testing.T) {
	type point struct{ X, Y int }
	type conv struct {
		On bool
		At point
	}
	onOff := cfg.NewConverter(func(plain any) (bool, error) { return plain == "on", nil },
		func(b bool) (any, error) { return map[bool]string{true: "on", false: "off"}[b], nil })
	points := cfg.NewConverter(func(plain any) (point, error) {
		var p point
		_, err := fmt.Sscanf(fmt.Sprint(plain), "%d,%d", &p.X, &p.Y)
		return p, err
	}, func(p point) (any, error) { return fmt.Sprintf("%d,%d", p.X, p.Y), nil })
	b := cfg.New[conv]().Convert(onOff, points)
	s, err := b.Schema()
	if err != nil {
		t.Fatal(err)
	}
	fs := newFlags(t, s)
	for _, want := range []string{"--on value", "--at value"} {
		if !strings.Contains(fs.FlagUsages(), want) {
			t.Errorf("help lacks %q:\n%s", want, fs.FlagUsages())
		}
	}
	if err := fs.Parse([]string{"--on", "on", "--at", "1,2"}); err != nil {
		t.Fatal(err)
	}
	r, err := b.Layer("flags", New(fs)).Load(t.Context())
	if err != nil || r.Value() != (conv{true, point{1, 2}}) {
		t.Fatalf("%v %+v", err, r.Value())
	}
}
