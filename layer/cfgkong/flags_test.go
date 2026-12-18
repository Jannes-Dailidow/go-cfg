package cfgkong

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
	"github.com/jannes-dailidow/go-cfg/layer/cfgflag"
	"github.com/jannes-dailidow/go-cfg/parser/cfgjson"
)

type config struct {
	LogLevel string `flag:",short=l" help:"log level"`
	Port     int    `flag:",short=p"`
	Verbose  bool
	Tags     []string
	Labels   map[string]string
	Theme    string
}

var def = config{"info", 8080, false, nil, nil, ""}

type cli struct {
	Name string `help:"the program's own flag"`
}

func parse(t *testing.T, b cfg.Builder[config], args ...string) (*kong.Context, error) {
	t.Helper()
	s, err := b.Schema()
	if err != nil {
		t.Fatal(err)
	}
	var c cli
	k, err := kong.New(&c, Options(s), kong.Writers(io.Discard, io.Discard), kong.Exit(func(int) {}))
	if err != nil {
		t.Fatal(err)
	}
	return k.Parse(args)
}

func TestOptionsAddFlagsWithShortsUsageAndDefaults(t *testing.T) {
	s, _ := cfg.New[config]().Defaults(def).Schema()
	var help strings.Builder
	var c cli
	k, err := kong.New(&c, Options(s), kong.Writers(&help, io.Discard), kong.Exit(func(int) {}))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = k.Parse([]string{"--help"})
	for _, want := range []string{"--log-level", "-l", "log level", `="info"`, "8080", "--name"} {
		if !strings.Contains(help.String(), want) {
			t.Errorf("help lacks %q:\n%s", want, help.String())
		}
	}
}

func TestOptionsShowTheTypeOfAFlagWithoutDefault(t *testing.T) {
	s, _ := cfg.New[config]().Schema()
	var help strings.Builder
	var c cli
	k, err := kong.New(&c, Options(s), kong.Writers(&help, io.Discard), kong.Exit(func(int) {}))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = k.Parse([]string{"--help"})
	if !strings.Contains(help.String(), "--port=INT") || !strings.Contains(help.String(), "--tags=STRING,...") {
		t.Errorf("help lacks the type:\n%s", help.String())
	}
	s, _ = cfg.New[config]().Defaults(config{"", 0, false, []string{"x", "y"}, nil, ""}).Schema()
	help.Reset()
	k, err = kong.New(&c, Options(s), kong.Writers(&help, io.Discard), kong.Exit(func(int) {}))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = k.Parse([]string{"--help"})
	if !strings.Contains(help.String(), "--tags=x,y") || strings.Contains(help.String(), "STRING,...") {
		t.Errorf("a list default is not shown:\n%s", help.String())
	}
}

func TestOnlySetFlagsOverrideLowerLayers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(path, []byte(`{"log_level": "warn", "port": 1, "theme": "dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	b := cfg.New[config]().Defaults(def).Layer("file", cfgfile.New(path, cfgjson.Parser))
	ctx, err := parse(t, b, "-p", "9000", "--verbose", "--tags", "a,b", "--labels", "x=1,y=2")
	if err != nil {
		t.Fatal(err)
	}
	r, err := b.Layer("flags", New(ctx)).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c := r.Value()
	if c.Port != 9000 || !c.Verbose || !reflect.DeepEqual(c.Tags, []string{"a", "b"}) || !reflect.DeepEqual(c.Labels, map[string]string{"x": "1", "y": "2"}) {
		t.Fatalf("flags: %+v", c)
	}
	if c.LogLevel != "warn" || c.Theme != "dark" {
		t.Fatalf("unset flags overrode: %+v", c)
	}
}

func TestBadScalarsFailWhileParsing(t *testing.T) {
	if _, err := parse(t, cfg.New[config](), "--port", "x"); err == nil {
		t.Fatal("bad int accepted")
	}
}

func TestNewReadsTheProgramsOwnFlags(t *testing.T) {
	var own struct {
		Port  int      `short:"p"`
		Tags  []string `name:"tags"`
		Theme string   `default:"blue"`
	}
	k, err := kong.New(&own, kong.Writers(io.Discard, io.Discard), kong.Exit(func(int) {}))
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := k.Parse([]string{"-p", "7", "--tags", "a,b"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := cfg.New[config]().Defaults(def).Layer("flags", New(ctx)).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if c := r.Value(); c.Port != 7 || !reflect.DeepEqual(c.Tags, []string{"a", "b"}) || c.Theme != "" {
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
	var c cli
	if _, err := kong.New(&c, Options(s), kong.Writers(io.Discard, io.Discard)); err == nil {
		t.Fatal("clashing names accepted")
	}
	dots := cfgflag.Separator(".")
	k, err := kong.New(&c, Options(s, dots), kong.Writers(io.Discard, io.Discard), kong.Exit(func(int) {}))
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := k.Parse([]string{"--log.level", "debug", "--log-level", "warn"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := b.Layer("flags", New(ctx, dots)).Load(t.Context())
	if v := r.Value(); err != nil || v.Log.Level != "debug" || v.LogLevel != "warn" {
		t.Fatalf("%v %+v", err, v)
	}
}
