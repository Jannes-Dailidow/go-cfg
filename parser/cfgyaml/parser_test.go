package cfgyaml

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
)

type db struct {
	Type string
	DSN  string `cfg:"dsn"`
}

type config struct {
	LogLevel string
	DB       db `cfg:"database"`
	Theme    string
	Tags     []string
	Port     int
}

var C = cfg.Fields[config]()

const original = `# app config
log_level: info # be quiet

database:
    # where data lives
    type: sqlite
    dsn: "./app.db"
tags:
    - a
    - b
plugin:
    x: 1 # kept though unknown
`

func save(t *testing.T, content string, edit func(r *cfg.Result[config])) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := cfg.New[config]().Layer("user", cfgfile.New(path, Parser), cfg.Writable()).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	edit(r)
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestPatchKeepsCommentsOrderIndentAndQuoting(t *testing.T) {
	got := save(t, original, func(r *cfg.Result[config]) {
		must(t, r.Set("user", &C.DB.DSN, "/var/lib/app.db"))
		must(t, r.Set("user", &C.Theme, "dark"))
		must(t, r.Set("user", &C.Port, 8080))
		must(t, r.Unset("user", &C.Tags))
	})
	want := `# app config
log_level: info # be quiet

database:
    # where data lives
    type: sqlite
    dsn: "/var/lib/app.db"
plugin:
    x: 1 # kept though unknown
port: 8080
theme: dark
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestPatchKeepsCompactSequencesAndCRLF(t *testing.T) {
	in := strings.ReplaceAll("a: 1\ntags:\n- x\n- y\n", "\n", "\r\n")
	got := save(t, in, func(r *cfg.Result[config]) {
		must(t, r.Set("user", &C.Tags, []string{"x", "z"}))
	})
	want := strings.ReplaceAll("a: 1\ntags:\n- x\n- z\n", "\n", "\r\n")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPatchKeepsBlankLinesWithoutTouchingBlockScalars(t *testing.T) {
	in := `motd: |
  hello

  world

theme: dark


port: 1
`
	got := save(t, in, func(r *cfg.Result[config]) {
		must(t, r.Set("user", &C.Port, 2))
	})
	want := strings.Replace(in, "port: 1", "port: 2", 1)
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestPatchRemovesMappingsLeftEmpty(t *testing.T) {
	got := save(t, "database:\n  dsn: x\ntheme: dark\n", func(r *cfg.Result[config]) {
		must(t, r.Unset("user", &C.DB.DSN))
	})
	if got != "theme: dark\n" {
		t.Fatalf("got %q", got)
	}
}

func TestNewFileIsEncodedWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.yaml")
	r, err := cfg.New[config]().Layer("user", cfgfile.New(path, Parser), cfg.Writable()).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	must(t, r.Set("user", &C.DB.Type, "postgres"))
	must(t, r.Save(t.Context()))
	data, _ := os.ReadFile(path)
	if string(data) != "database:\n  type: postgres\n" {
		t.Fatalf("got %q", data)
	}
}

func TestDecodeFeedsTheLayer(t *testing.T) {
	doc, err := Parser.Decode([]byte(original))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(doc["database"], map[string]any{"type": "sqlite", "dsn": "./app.db"}) {
		t.Fatalf("got %#v", doc)
	}
	if _, err := Parser.Decode([]byte("a: [")); err == nil {
		t.Fatal("broken yaml accepted")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
