package cfgenv_test

import (
	"strings"
	"testing"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgenv"
)

type config struct {
	Theme string
	Tags  []string
	DB    struct{ DSN string } `cfg:"database"`
}

func TestPresentVariablesSetEvenWhenEmpty(t *testing.T) {
	t.Setenv("THEME", "")
	t.Setenv("TAGS", "a, b")
	r, err := cfg.New[config]().Defaults(config{Theme: "x"}).Layer("env", cfgenv.New("")).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if c := r.Value(); c.Theme != "" || r.Origin("theme") != "env" || len(c.Tags) != 2 {
		t.Fatalf("%+v", c)
	}
}

func TestPrefixAndVars(t *testing.T) {
	t.Setenv("APP_DATABASE_DSN", "x")
	b := cfg.New[config]().Layer("env", cfgenv.New("APP"))
	r, err := b.Load(t.Context())
	if err != nil || r.Value().DB.DSN != "x" {
		t.Fatalf("%v %+v", err, r.Value())
	}
	s, _ := b.Schema()
	with, _ := cfgenv.Vars(s, "APP")
	without, _ := cfgenv.Vars(s, "")
	if with["database.dsn"] != "APP_DATABASE_DSN" || without["database.dsn"] != "DATABASE_DSN" {
		t.Fatal(with, without)
	}
}

func TestSeparatorNamesNestedVariables(t *testing.T) {
	type c struct {
		LogLevel string
		Log      struct{ Level string }
	}
	t.Setenv("APP_LOG__LEVEL", "debug")
	t.Setenv("APP_LOG_LEVEL", "warn")
	r, err := cfg.New[c]().Layer("env", cfgenv.New("APP", cfgenv.Separator("__"))).Load(t.Context())
	if v := r.Value(); err != nil || v.Log.Level != "debug" || v.LogLevel != "warn" {
		t.Fatalf("%v %+v", err, v)
	}
}

func TestAPrefixEndingInUnderscoreGivesADoubleOne(t *testing.T) {
	type c struct{ Log struct{ Level string } }
	t.Setenv("APP__LOG__LEVEL", "debug")
	r, err := cfg.New[c]().Layer("env", cfgenv.New("APP_", cfgenv.Separator("__"))).Load(t.Context())
	if err != nil || r.Value().Log.Level != "debug" {
		t.Fatalf("%v %+v", err, r.Value())
	}
}

type named struct {
	DSN    string `env:"DB_DSN"`
	Token  string `env:"FROM_TAG"`
	Hidden string `env:"-"`
}

var n = cfg.Fields[named]()

func TestTagAndAttrNameAVariableAndDashReadsNone(t *testing.T) {
	t.Setenv("DB_DSN", "d")
	t.Setenv("FROM_TAG", "tag")
	t.Setenv("FROM_CODE", "code")
	t.Setenv("HIDDEN", "h")
	r, err := cfg.New[named]().Define(cfg.Field(&n.Token).With(cfgenv.Name("FROM_CODE"))).
		Layer("env", cfgenv.New("")).Load(t.Context())
	if v := r.Value(); err != nil || v.DSN != "d" || v.Token != "code" || v.Hidden != "" {
		t.Fatalf("%v %+v", err, v)
	}
}

func TestTwoKeysSharingAVariableOrABadSeparatorFailTheLayer(t *testing.T) {
	type c struct {
		LogLevel string
		Log      struct{ Level string }
	}
	s, err := cfg.New[c]().Schema()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfgenv.Vars(s, "APP"); err == nil || !strings.Contains(err.Error(), "APP_LOG_LEVEL") {
		t.Fatalf("collision: %v", err)
	}
	for _, sep := range []string{"", "-", "="} {
		if _, err := cfgenv.Vars(s, "APP", cfgenv.Separator(sep)); err == nil {
			t.Errorf("separator %q accepted", sep)
		}
	}
	if _, err := cfg.New[c]().Layer("env", cfgenv.New("APP")).Load(t.Context()); err == nil {
		t.Fatal("Load took the collision")
	}
}
