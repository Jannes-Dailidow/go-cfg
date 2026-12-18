package cfg

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type schemaBase struct {
	LogLevel string `help:"level, one of debug, info"`
	Verbose  bool
}

type schemaDB struct {
	Type string
	DSN  string `cfg:"dsn,secret" env:"DB_DSN"`
}

type schemaPool struct {
	Type string
	DSN  string `cfg:"dsn"`
}

type schemaConfig struct {
	schemaBase `cfg:"-"`
	Base       schemaBase
	DB         schemaDB `cfg:"database"`
	Pool       *schemaPool
	HTTPPort   int  `cfg:",required"`
	Hidden     bool `cfg:"-"`
	NoEnv      int  `cfg:"no_env" env:"-"`
	//lint:ignore U1000 the walk must skip it
	unexported int
}

func mustSchema[T any](t *testing.T) *Schema {
	t.Helper()
	s, err := New[T]().Schema()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func paths(s *Schema) []string {
	var out []string
	for _, f := range s.Keys() {
		out = append(out, f.Path)
	}
	return out
}

func TestSchemaNestsNamedStructsAndSkipsDashedAndUnexported(t *testing.T) {
	got := paths(mustSchema[schemaConfig](t))
	want := []string{
		"base.log_level", "base.verbose",
		"database.type", "database.dsn",
		"pool.type", "pool.dsn",
		"http_port", "no_env",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

type Embedded struct {
	Level string
}

type flattened struct {
	Embedded
	Port int
}

type nestedEmbed struct {
	Embedded `cfg:"inner"`
	Port     int
}

func TestSchemaFlattensUntaggedEmbeddedStructs(t *testing.T) {
	if got := paths(mustSchema[flattened](t)); !slices.Equal(got, []string{"level", "port"}) {
		t.Fatalf("got %v", got)
	}
	if got := paths(mustSchema[nestedEmbed](t)); !slices.Equal(got, []string{"inner.level", "port"}) {
		t.Fatalf("got %v", got)
	}
}

func TestSchemaReadsTagOptionsAndKeepsTheTagForAdapters(t *testing.T) {
	s := mustSchema[schemaConfig](t)
	lvl, _ := s.Key("base.log_level")
	if lvl.Usage != "level, one of debug, info" {
		t.Fatalf("usage %q", lvl.Usage)
	}
	dsn, _ := s.Key("database.dsn")
	if !dsn.Secret || dsn.Tag.Get("env") != "DB_DSN" {
		t.Fatalf("dsn: %+v", dsn)
	}
	port, _ := s.Key("http_port")
	if !port.Required || port.Type != reflect.TypeFor[int]() {
		t.Fatalf("http_port: %+v", port)
	}
}

func TestSchemaRejectsBadConfigs(t *testing.T) {
	type badOpt struct {
		A int `cfg:"a,nope"`
	}
	type dotted struct {
		A int `cfg:"a.b"`
	}
	type dupPath struct {
		A int `cfg:"x"`
		B int `cfg:"x"`
	}
	type badType struct {
		C chan int
	}
	type groupOpts struct {
		D schemaDB `cfg:"d,secret"`
	}
	type groupHelp struct {
		D schemaDB `help:"a section"`
	}
	cases := map[string]func() error{
		"option":     func() error { _, err := New[badOpt]().Schema(); return err },
		"dot":        func() error { _, err := New[dotted]().Schema(); return err },
		"dup path":   func() error { _, err := New[dupPath]().Schema(); return err },
		"type":       func() error { _, err := New[badType]().Schema(); return err },
		"group opts": func() error { _, err := New[groupOpts]().Schema(); return err },
		"group help": func() error { _, err := New[groupHelp]().Schema(); return err },
		"not struct": func() error { _, err := New[int]().Schema(); return err },
	}
	for name, fn := range cases {
		if err := fn(); err == nil || !strings.HasPrefix(err.Error(), "cfg: ") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestSchemaReportsDefaultsAsPlainValues(t *testing.T) {
	type c struct {
		Port int
		Name string
		Tags []string
	}
	s, err := New[c]().Defaults(c{8080, "", []string{"a"}}).Schema()
	if err != nil {
		t.Fatal(err)
	}
	port, _ := s.Key("port")
	name, _ := s.Key("name")
	tags, _ := s.Key("tags")
	if port.Default != int64(8080) || name.Default != nil || !reflect.DeepEqual(tags.Default, []any{"a"}) {
		t.Fatalf("defaults %v %v %v", port.Default, name.Default, tags.Default)
	}
}

func TestFlattenSplitsKnownAndUnknownAndKeepsMapsWhole(t *testing.T) {
	type c struct {
		DB     schemaDB `cfg:"database"`
		Labels map[string]string
	}
	s := mustSchema[c](t)
	doc := map[string]any{
		"database": map[string]any{"dsn": "x", "extra": 1},
		"labels":   map[string]any{"a": "b"},
		"stray":    true,
	}
	f := s.flatten(doc)
	values, unknown := f.values, f.unknown
	want := map[string]any{"database.dsn": "x", "labels": map[string]any{"a": "b"}}
	if !reflect.DeepEqual(values, want) {
		t.Fatalf("values %v", values)
	}
	if !slices.Equal(unknown, []string{"database.extra", "stray"}) {
		t.Fatalf("unknown %v", unknown)
	}
	if back := Unflatten(values); !reflect.DeepEqual(back, map[string]any{
		"database": map[string]any{"dsn": "x"},
		"labels":   map[string]any{"a": "b"},
	}) {
		t.Fatalf("unflatten %v", back)
	}
}

func TestSnakeKeepsAcronymsWhole(t *testing.T) {
	for in, want := range map[string]string{
		"LogLevel": "log_level", "DSN": "dsn", "HTTPPort": "http_port",
		"DBType": "db_type", "Port2": "port2", "V2Mode": "v2_mode", "ID": "id",
	} {
		if got := snake(in); got != want {
			t.Errorf("snake(%q) = %q, want %q", in, got, want)
		}
	}
}

type recNode struct {
	Name string
	Next *recNode
}

func TestRecursiveTypesAreSchemaErrorsNotHangs(t *testing.T) {
	if _, err := New[recNode]().Schema(); err == nil {
		t.Fatal("recursive type accepted")
	}
	if h := Fields[recNode](); h.Next != nil {
		t.Fatal("handle allocated the recursion")
	}
}

func TestFlattenTakesAnEmptySectionAsNothingSet(t *testing.T) {
	type c struct {
		DB schemaDB `cfg:"database"`
	}
	f := mustSchema[c](t).flatten(map[string]any{"database": nil})
	if len(f.values) != 0 || len(f.unknown) != 0 || len(f.notSections) != 0 {
		t.Fatalf("%+v", f)
	}
}

func TestASectionMayBeAnyStringKeyedMap(t *testing.T) {
	type c struct {
		DB schemaPool `cfg:"database"`
	}
	r, err := New[c]().Layer("l", &doc{tree: map[string]any{"database": map[string]string{"dsn": "x"}}}).Load(t.Context())
	if err != nil || r.Value().DB.DSN != "x" || len(r.Unknown()) != 0 {
		t.Fatalf("%v %+v %v", err, r.Value(), r.Unknown())
	}
}

func TestAValueWhereASectionBelongsIsALayerError(t *testing.T) {
	type c struct {
		DB schemaPool `cfg:"database"`
	}
	r, err := New[c]().Layer("l", &doc{tree: map[string]any{"database": "x"}}).Load(t.Context())
	le, ok := errors.AsType[*LayerError](err)
	if r == nil || !ok || le.Path != "database" || le.Err.Error() != "is a section, got string" {
		t.Fatalf("%v", err)
	}
	if len(r.Unknown()) != 0 {
		t.Fatalf("unknown %v", r.Unknown())
	}
}
