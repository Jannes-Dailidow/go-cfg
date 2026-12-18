package cfg

import (
	"errors"
	"strings"
	"testing"
)

type loadDB struct {
	Type string
	DSN  string `cfg:"dsn"`
}

type loadConfig struct {
	LogLevel string
	DB       loadDB `cfg:"database"`
	Port     int
	Theme    string
	Verbose  bool
	Tags     []string
	Opt      *loadDB
}

var loadDefaults = loadConfig{"info", loadDB{"sqlite", "./app.db"}, 8080, "", false, nil, nil}

func load[T any](t *testing.T, b Builder[T]) *Result[T] {
	t.Helper()
	r, err := b.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLoadMergesLayersFieldByFieldAndTracksOrigins(t *testing.T) {
	r := load(t, New[loadConfig]().
		Defaults(loadDefaults).
		Layer("system", &doc{tree: map[string]any{"database": map[string]any{"dsn": "/var/lib/app.db"}, "theme": "blue"}}).
		Layer("user", &doc{tree: map[string]any{"theme": "dark", "port": int64(0)}}).
		Layer("env", values{"database.dsn": "postgres://x"}).
		Layer("flags", values{"verbose": "true"}))
	c := r.Value()
	if c.LogLevel != "info" || c.DB.Type != "sqlite" || c.DB.DSN != "postgres://x" ||
		c.Theme != "dark" || c.Port != 0 || !c.Verbose {
		t.Fatalf("merged %+v", c)
	}
	for path, want := range map[string]string{
		"log_level": "defaults", "database.type": "defaults", "database.dsn": "env",
		"theme": "user", "port": "user", "verbose": "flags", "tags": "",
	} {
		if got := r.Origin(path); got != want {
			t.Errorf("origin of %s: %q, want %q", path, got, want)
		}
	}
	if c.Opt != nil {
		t.Errorf("untouched pointer group allocated: %+v", c.Opt)
	}
}

func TestLoadAllocatesPointerGroupsOnlyWhenSet(t *testing.T) {
	c := load(t, New[loadConfig]().Layer("f", values{"opt.dsn": "x"})).Value()
	if c.Opt == nil || c.Opt.DSN != "x" {
		t.Fatalf("opt %+v", c.Opt)
	}
}

func TestLoadReportsAFailedLayerAndKeepsTheOthers(t *testing.T) {
	r, err := New[loadConfig]().Defaults(loadDefaults).
		Layer("user", &doc{err: errors.New("broken")}).
		Layer("env", values{"theme": "dark"}).Load(t.Context())
	le, ok := errors.AsType[*LayerError](err)
	if !ok || le.Layer != "user" || le.Path != "" || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("error %v", err)
	}
	if r == nil || r.Value().Port != 8080 || r.Value().Theme != "dark" {
		t.Fatalf("result %+v", r)
	}
}

func TestLoadSkipsAValueThatDoesNotFitAndKeepsTheLowerOne(t *testing.T) {
	r, err := New[loadConfig]().Defaults(loadDefaults).Layer("env", values{"port": "eighty"}).Load(t.Context())
	le, ok := errors.AsType[*LayerError](err)
	if !ok || le.Layer != "env" || le.Path != "port" {
		t.Fatalf("error %v", err)
	}
	if r.Value().Port != 8080 || r.Origin("port") != "defaults" {
		t.Fatalf("port %d from %s", r.Value().Port, r.Origin("port"))
	}
}

func TestLoadRejectsBadLayerSetups(t *testing.T) {
	for want, b := range map[string]Builder[loadConfig]{
		"two layers named": New[loadConfig]().Layer("a", values{}).Layer("a", values{}),
		"without a name":   New[loadConfig]().Layer("", values{}),
		"is reserved":      New[loadConfig]().Layer(DefaultsLayer, values{}),
		`layer "a" is nil`: New[loadConfig]().Layer("a", nil),
		`layer "b" is nil`: New[loadConfig]().Layer("b", (*doc)(nil)),
		"writable but":     New[loadConfig]().Layer("c", values{}, Writable()),
	} {
		if r, err := b.Load(t.Context()); r != nil || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, %v", want, r, err)
		}
	}
}

func TestBuilderBranchesDoNotSeeEachOther(t *testing.T) {
	base := New[loadConfig]().Defaults(loadDefaults)
	a := base.Layer("a", values{})
	b := base.Layer("b", values{})
	if len(a.specs) != 1 || len(b.specs) != 1 || a.specs[0].name != "a" {
		t.Fatalf("branches share layers: %v %v", a.specs, b.specs)
	}
	sa, _ := a.Schema()
	sb, _ := b.Schema()
	if sa != sb {
		t.Error("branches with the same defaults should share the schema")
	}
	if sc, _ := base.Defaults(loadConfig{}).Schema(); sc == sa {
		t.Error("new defaults must not reuse the old schema")
	}
}

func TestSetupErrorsComeBeforeAnyLayerIsRead(t *testing.T) {
	d := &doc{}
	_, err := New[loadConfig]().Layer("d", d).Layer("a", values{}).Layer("a", values{}).Load(t.Context())
	if err == nil || d.loads != 0 {
		t.Fatalf("err %v after %d loads", err, d.loads)
	}
}
