package cfgflag_test

import (
	"flag"
	"io"
	"strings"
	"testing"
	"time"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgflag"
)

type db struct {
	Type string
	DSN  string `cfg:"dsn"`
}

type config struct {
	LogLevel string
	DB       db  `cfg:"database"`
	Port     int `flag:",short=p"`
	Verbose  bool
	Tags     []string
	Labels   map[string]string
	Opt      *db
	Nums     []int
}

var C = cfg.Fields[config]()

var defaults = config{"info", db{"sqlite", "./app.db"}, 8080, false, nil, nil, nil, nil}

func newFlags(t *testing.T, s *cfg.Schema, args ...string) *flag.FlagSet {
	t.Helper()
	fs := flag.NewFlagSet("app", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if err := cfgflag.Define(fs, s); err != nil {
		t.Fatal(err)
	}
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	return fs
}

func TestDefineBeforeLoadAndOnlySetFlagsOverride(t *testing.T) {
	b := cfg.New[config]().Defaults(defaults)
	s, err := b.Schema()
	if err != nil {
		t.Fatal(err)
	}
	fs := newFlags(t, s, "-p", "9000", "-tags", "a,b", "-tags", "c", "-verbose",
		"-database-dsn", "x", "-labels", "a=1", "-labels", "b=2")
	if fl := fs.Lookup("port"); fl == nil || fl.DefValue != "8080" {
		t.Fatalf("port flag %+v", fl)
	}
	r, err := b.Layer("flags", cfgflag.New(fs)).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c := r.Value()
	if c.Port != 9000 || c.DB.DSN != "x" || !c.Verbose || strings.Join(c.Tags, "|") != "a|b|c" ||
		c.Labels["a"] != "1" || c.Labels["b"] != "2" {
		t.Fatalf("flags %+v", c)
	}
	if c.LogLevel != "info" || c.DB.Type != "sqlite" || r.Origin("log_level") != cfg.DefaultsLayer {
		t.Fatalf("unset flags overrode lower layers: %+v", c)
	}
}

func TestValuesAreCheckedWhileParsing(t *testing.T) {
	s, _ := cfg.New[config]().Schema()
	fs := flag.NewFlagSet("app", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	_ = cfgflag.Define(fs, s)
	if err := fs.Parse([]string{"-port", "x"}); err == nil {
		t.Fatal("bad int accepted")
	}
	s, _ = cfg.New[config]().Define(cfg.Field(&C.LogLevel).OneOf("info", "warn")).Schema()
	fs = flag.NewFlagSet("app", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	_ = cfgflag.Define(fs, s)
	if err := fs.Parse([]string{"-log-level", "loud"}); err == nil {
		t.Fatal("value outside OneOf accepted")
	}
}

func TestReadsTheProgramsOwnTypedFlags(t *testing.T) {
	fs := flag.NewFlagSet("app", flag.ContinueOnError)
	fs.Int("port", 1, "")
	fs.String("unrelated", "", "")
	if err := fs.Parse([]string{"-port", "7", "-unrelated", "y"}); err != nil {
		t.Fatal(err)
	}
	r, err := cfg.New[config]().Defaults(defaults).Layer("flags", cfgflag.New(fs)).Load(t.Context())
	if err != nil || r.Value().Port != 7 {
		t.Fatalf("%v %+v", err, r.Value())
	}
	_, err = cfg.New[config]().Layer("flags", cfgflag.New(flag.NewFlagSet("x", flag.ContinueOnError))).Load(t.Context())
	if err == nil {
		t.Fatal("unparsed flag set accepted")
	}
}

func TestNamesHasLongAndShortNames(t *testing.T) {
	s, _ := cfg.New[config]().Schema()
	n, err := cfgflag.Names(s)
	if err != nil || n["p"].Path != "port" || n["port"].Path != "port" || n["database-dsn"].Path != "database.dsn" {
		t.Fatalf("%v %v", n, err)
	}
}

type named struct {
	Token   string `flag:"tok,short=t"`
	Secret  string `flag:"-"`
	Level   string
	Verbose bool `flag:",short=v"`
	X       bool `flag:",short=x"`
}

var n = cfg.Fields[named]()

func TestAttrsWinOverTheTagAndDashGivesNoFlag(t *testing.T) {
	s, err := cfg.New[named]().Define(
		cfg.Field(&n.Level).With(cfgflag.Name("lvl"), cfgflag.Short('l')),
		cfg.Field(&n.Token).With(cfgflag.Name("token")),
	).Schema()
	if err != nil {
		t.Fatal(err)
	}
	m, err := cfgflag.Names(s)
	if err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"token": "token", "t": "token", "lvl": "level", "l": "level", "v": "verbose", "x": "x"} {
		if m[name].Path != path {
			t.Errorf("%s: %q", name, m[name].Path)
		}
	}
	if _, ok := m["secret"]; ok || len(m) != 7 {
		t.Fatalf("%v", m)
	}
}

func TestSeparatorKeepsNestingApartFromUnderscores(t *testing.T) {
	type c struct {
		LogLevel string
		Log      struct{ Level string }
	}
	s, _ := cfg.New[c]().Schema()
	if _, err := cfgflag.Flags(s); err == nil || !strings.Contains(err.Error(), "log-level") {
		t.Fatalf("collision: %v", err)
	}
	fs := flag.NewFlagSet("app", flag.ContinueOnError)
	if err := cfgflag.Define(fs, s); err == nil || fs.Lookup("log-level") != nil {
		t.Fatalf("Define took the collision: %v", err)
	}
	m, err := cfgflag.Names(s, cfgflag.Separator("."))
	if err != nil || m["log-level"].Path != "log_level" || m["log.level"].Path != "log.level" {
		t.Fatalf("%v %v", m, err)
	}
	for _, sep := range []string{"", "=", " "} {
		if _, err := cfgflag.Flags(s, cfgflag.Separator(sep)); err == nil {
			t.Errorf("separator %q accepted", sep)
		}
	}
}

func TestAShortMayNotEqualAnotherKeysNameAndTagsAreChecked(t *testing.T) {
	type dup struct {
		V    bool
		Verb bool `flag:",short=v"`
	}
	type bad struct {
		A int `flag:",short=ab"`
	}
	s, err := cfg.New[dup]().Schema()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfgflag.Flags(s); err == nil {
		t.Error("-v claimed twice")
	}
	if s, err = cfg.New[bad]().Schema(); err != nil {
		t.Fatal(err)
	}
	if _, err := cfgflag.Flags(s); err == nil {
		t.Error("two-letter short accepted")
	}
}

func TestFlagsFromDefineAreMatchedByKeyWhateverTheirName(t *testing.T) {
	type c struct{ Log struct{ Level string } }
	s, _ := cfg.New[c]().Schema()
	fs := flag.NewFlagSet("app", flag.ContinueOnError)
	if err := cfgflag.Define(fs, s, cfgflag.Separator(".")); err != nil {
		t.Fatal(err)
	}
	if err := fs.Parse([]string{"-log.level", "debug"}); err != nil {
		t.Fatal(err)
	}
	r, err := cfg.New[c]().Layer("flags", cfgflag.New(fs)).Load(t.Context())
	if err != nil || r.Value().Log.Level != "debug" {
		t.Fatalf("%v %+v", err, r.Value())
	}
}

func TestAnEmptyListOccurrenceAddsNothing(t *testing.T) {
	s, _ := cfg.New[config]().Schema()
	fs := newFlags(t, s, "-tags", "", "-tags", "a", "-nums", "", "-nums", "1", "-tags", "")
	r, err := cfg.New[config]().Layer("flags", cfgflag.New(fs)).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if c := r.Value(); strings.Join(c.Tags, "|") != "a" || len(c.Nums) != 1 || c.Nums[0] != 1 {
		t.Fatalf("%q %v", c.Tags, c.Nums)
	}
}

func TestNamesAndShortsFromAttrsAreCheckedLikeTags(t *testing.T) {
	for name, def := range map[string]cfg.Def{
		"short =":     cfg.Field(&n.Level).With(cfgflag.Short('=')),
		"short space": cfg.Field(&n.Level).With(cfgflag.Short(' ')),
		"short dash":  cfg.Field(&n.Level).With(cfgflag.Short('-')),
		"name =":      cfg.Field(&n.Level).With(cfgflag.Name("a=b")),
		"name space":  cfg.Field(&n.Level).With(cfgflag.Name("a b")),
		"name dash":   cfg.Field(&n.Level).With(cfgflag.Name("-a")),
	} {
		s, err := cfg.New[named]().Define(def).Schema()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cfgflag.Flags(s); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestPrintDefaultsShowsTypesShortsAndChoicesOnce(t *testing.T) {
	type app struct {
		Level   string `flag:",short=l" help:"log level"`
		Port    int    `flag:",short=p"`
		Verbose bool
		Nums    []int
		Quiet   bool
		Wait    time.Duration
	}
	A := cfg.Fields[app]()
	s, err := cfg.New[app]().
		Defaults(app{"info", 8080, true, nil, false, 0}).
		Define(cfg.Field(&A.Level).OneOf("debug", "info")).
		Schema()
	if err != nil {
		t.Fatal(err)
	}
	fs := flag.NewFlagSet("app", flag.ContinueOnError)
	var out strings.Builder
	fs.SetOutput(&out)
	if err := cfgflag.Define(fs, s); err != nil {
		t.Fatal(err)
	}
	fs.String("own", "x", "a flag of the program")
	if err := fs.Parse([]string{"-own", "y", "-p", "1"}); err != nil {
		t.Fatal(err)
	}
	cfgflag.PrintDefaults(fs)
	want := `  -l, -level string
    	log level (one of: debug, info) (default "info")
  -nums ints
  -own string
    	a flag of the program (default "x")
  -p, -port int
    	(default 8080)
  -quiet
  -verbose
    	(default true)
  -wait duration
`
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
}
