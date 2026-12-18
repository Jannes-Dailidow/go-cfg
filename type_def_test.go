package cfg

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

type DefBase struct {
	LogLevel string `help:"from tag"`
	Debug    bool
}

var defBase = Fields[DefBase]()

// baseDefs are what a shared package would export along with DefBase.
func baseDefs() []Def {
	return []Def{
		Field(&defBase.LogLevel).OneOf("debug", "info", "warn").Usage("from base"),
	}
}

type defDB struct {
	DSN  string `cfg:"dsn"`
	Pool int
}

type defConfig struct {
	DefBase
	DB      defDB `cfg:"database"`
	Replica *defDB
	Port    int
	Legacy  string
	Old     defDB
}

var defC = Fields[defConfig]()

func TestHandlesResolveThroughEmbeddedNestedAndPointerStructs(t *testing.T) {
	for _, tc := range []struct {
		d     Def
		owner string
		index string
	}{
		{Field(&defC.LogLevel), "defConfig", "0.0"},
		{Field(&defC.DB.DSN), "defConfig", "1.0"},
		{Field(&defC.Replica.Pool), "defConfig", "2.1"},
		{Field(&defC.DB), "defConfig", "1"},
		{Field(&defBase.Debug), "DefBase", "1"},
	} {
		b := tc.d.base()
		hf, ok := resolve(b.addr, b.typ)
		if !ok {
			t.Fatalf("%s %s not resolved", tc.owner, tc.index)
		}
		k := newDefKey(hf.owner, hf.index)
		if k.owner.Name() != tc.owner || k.index != tc.index {
			t.Errorf("got %v %s, want %s %s", k.owner, k.index, tc.owner, tc.index)
		}
	}
}

// newDef is a builder with the defaults and definitions DefBase's package exports.
func newDef() Builder[defConfig] {
	return New[defConfig]().Defaults(defConfig{LogLevel: "info"}).Define(baseDefs()...)
}

func TestDefinitionsOverrideTagsAndLaterOnesWin(t *testing.T) {
	s := mustSchema[defConfig](t)
	if lvl, _ := s.Key("log_level"); lvl.Usage != "from tag" {
		t.Fatalf("tag: %+v", lvl)
	}
	s, err := newDef().Schema()
	if err != nil {
		t.Fatal(err)
	}
	lvl, _ := s.Key("log_level")
	if lvl.Usage != "from base" || lvl.Default != "info" || !slices.Equal(lvl.Choices, []any{"debug", "info", "warn"}) {
		t.Fatalf("base definitions: %+v", lvl)
	}
	s, err = newDef().Define(Field(&defC.LogLevel).Usage("from builder")).Schema()
	if err != nil {
		t.Fatal(err)
	}
	if lvl, _ := s.Key("log_level"); lvl.Usage != "from builder" || lvl.Default != "info" {
		t.Fatalf("builder definitions: %+v", lvl)
	}
}

func TestDefinitionsForATypeApplyWhereverItOccurs(t *testing.T) {
	s, err := newDef().Define(
		Field(&defC.DB.Pool).Usage("pool"),
		Field(&defC.Replica.DSN).Secret(),
	).Schema()
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := s.Key("database.pool")
	rpool, _ := s.Key("replica.pool")
	rdsn, _ := s.Key("replica.dsn")
	dsn, _ := s.Key("database.dsn")
	if pool.Usage != "pool" || rpool.Usage != "" || !rdsn.Secret || dsn.Secret {
		t.Fatalf("defs leaked or missed: %+v %+v %+v %+v", pool, rpool, rdsn, dsn)
	}

	var dbHandle = Fields[defDB]()
	s, err = newDef().Define(Field(&dbHandle.Pool).Usage("any pool")).Schema()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"database.pool", "replica.pool", "old.pool"} {
		if k, _ := s.Key(p); k.Usage != "any pool" {
			t.Errorf("%s usage %q", p, k.Usage)
		}
	}
}

func TestDefinitionsRenameAndSkipLeavesAndStructs(t *testing.T) {
	s, err := newDef().Define(
		Field(&defC.Legacy).Skip(),
		Field(&defC.Old).Skip(),
		Field(&defC.DB).Name("db"),
		Field(&defC.Port).Name("listen"),
	).Schema()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"log_level", "debug", "db.dsn", "db.pool", "replica.dsn", "replica.pool", "listen"}
	if got := paths(s); !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestChecksRejectALayerValueAndKeepTheLowerOne(t *testing.T) {
	b := newDef().Defaults(defConfig{DefBase{"info", false}, defDB{}, nil, 80, "", defDB{}}).Define(Field(&defC.Port).Check(func(p int) error {
		if p > 65535 {
			return errors.New("port out of range")
		}
		return nil
	})).Layer("env", values{"log_level": "loud", "port": "70000"})
	r, err := b.Load(t.Context())
	if err == nil || !strings.Contains(err.Error(), "loud is not one of debug,info,warn") ||
		!strings.Contains(err.Error(), "port out of range") {
		t.Fatalf("error %v", err)
	}
	if c := r.Value(); c.LogLevel != "info" || c.Port != 80 {
		t.Fatalf("%+v", c)
	}
	s, _ := b.Schema()
	if k, _ := s.Key("log_level"); func() error { _, err := k.Parse("loud"); return err }() == nil {
		t.Fatal("Parse accepted a value outside OneOf")
	}
}

func TestALaterOneOfReplacesTheChoices(t *testing.T) {
	fd := Field(&defC.LogLevel).OneOf("debug", "info", "warn", "trace")
	b := newDef().Define(fd).Layer("env", values{"log_level": "trace"})
	fd.OneOf("x")
	r, err := b.Load(t.Context())
	if err != nil || r.Value().LogLevel != "trace" {
		t.Fatalf("load: %v, %+v", err, r.Value())
	}
	s, _ := b.Schema()
	k, _ := s.Key("log_level")
	if len(k.Choices) != 4 {
		t.Fatalf("choices %v", k.Choices)
	}
	if _, err := k.Parse("loud"); err == nil || err.Error() != "loud is not one of debug,info,warn,trace" {
		t.Fatalf("parse: %v", err)
	}
	chained := newDef().Define(Field(&defC.LogLevel).OneOf("x").OneOf("info", "trace")).Layer("env", values{"log_level": "trace"})
	if r, err := chained.Load(t.Context()); err != nil || r.Value().LogLevel != "trace" {
		t.Fatalf("chained OneOf: %v", err)
	}
}

func TestBadDefinitionsAreSchemaErrors(t *testing.T) {
	var loose defDB
	other := Fields[defDB]()
	type small struct{ X int }
	for name, defs := range map[string][]Def{
		"not a handle":   {Field(&loose.DSN)},
		"type not in T":  {Field(&Fields[small]().X)},
		"leaf on struct": {Field(&defC.DB).Usage("x")},
		"dot in name":    {Field(&defC.Port).Name("a.b")},
		"other is in T":  {Field(&other.DSN).Usage("ok")},
	} {
		_, err := newDef().Define(defs...).Schema()
		if fine := name == "other is in T"; fine != (err == nil) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDefineTakesASnapshot(t *testing.T) {
	d := Field(&defC.Port).Usage("before")
	b := newDef().Define(d)
	d.Usage("after")
	s, err := b.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := s.Key("port"); k.Usage != "before" {
		t.Fatalf("usage %q", k.Usage)
	}
}

type attrKey struct{}

func TestWithAttachesAttrsLaterOnesWinAndStructFieldsRefuseThem(t *testing.T) {
	s, err := newDef().Define(
		Field(&defC.Port).With(Attr{attrKey{}, "a"}),
		Field(&defC.Port).With(Attr{attrKey{}, "b"}),
	).Schema()
	if err != nil {
		t.Fatal(err)
	}
	port, _ := s.Key("port")
	if v, ok := port.Attr(attrKey{}); !ok || v != "b" {
		t.Fatalf("port attr %v %v", v, ok)
	}
	if other, _ := s.Key("legacy"); other.attrs != nil {
		t.Fatalf("legacy got attrs %v", other.attrs)
	}
	if _, err := newDef().Define(Field(&defC.DB).With(Attr{attrKey{}, 1})).Schema(); err == nil {
		t.Fatal("struct field took an attr")
	}
}
