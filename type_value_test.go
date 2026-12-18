package cfg

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// endpoint reads "host:port" or {host, port} and stores itself as a mapping.
type endpoint struct {
	Host string
	Port int
}

// [endpoint] implements [Scanner]
var _ Scanner = (*endpoint)(nil)

// [endpoint] implements [Valuer]
var _ Valuer = endpoint{}

func (e *endpoint) ScanCfg(plain any) error {
	switch v := plain.(type) {
	case string:
		host, port, ok := strings.Cut(v, ":")
		n, err := strconv.Atoi(port)
		if !ok || err != nil {
			return fmt.Errorf("endpoint %q is not host:port", v)
		}
		*e = endpoint{host, n}
		return nil
	case map[string]any:
		host, _ := v["host"].(string)
		port, _ := v["port"].(int64)
		*e = endpoint{host, int(port)}
		return nil
	}
	return fmt.Errorf("endpoint from %T", plain)
}

func (e endpoint) CfgValue() (any, error) {
	return map[string]any{"host": e.Host, "port": e.Port}, nil
}

// badValue stores something no layer can hold.
type badValue struct{ X int }

func (b *badValue) ScanCfg(any) error { return nil }

func (badValue) CfgValue() (any, error) { return make(chan int), nil }

// [badValue] implements [Scanner]
var _ Scanner = (*badValue)(nil)

// [badValue] implements [Valuer]
var _ Valuer = badValue{}

type withEndpoints struct {
	Main    endpoint
	Backups []endpoint
	Spare   *endpoint
	Bad     badValue
}

var withC = Fields[withEndpoints]()

func TestAScannerIsOneKeyNotASection(t *testing.T) {
	got := slices.Collect(func(yield func(string) bool) {
		for _, k := range mustSchema[withEndpoints](t).Keys() {
			if !yield(k.Path) {
				return
			}
		}
	})
	if !slices.Equal(got, []string{"main", "backups", "spare", "bad"}) {
		t.Fatalf("paths %v", got)
	}
	k, _ := mustSchema[withEndpoints](t).Key("backups")
	if !k.IsList() {
		t.Error("a slice of scanners is not a list")
	}
}

func TestScannerTakesTextAndDecodedValues(t *testing.T) {
	r := load(t, New[withEndpoints]().
		Layer("file", &doc{tree: map[string]any{
			"main":    map[string]any{"host": "db", "port": int64(5432)},
			"backups": []any{"b1:1", map[string]any{"host": "b2", "port": int64(2)}},
		}}).
		Layer("env", values{"spare": "s:9"}))
	c := r.Value()
	if c.Main != (endpoint{"db", 5432}) || !slices.Equal(c.Backups, []endpoint{{"b1", 1}, {"b2", 2}}) ||
		c.Spare == nil || *c.Spare != (endpoint{"s", 9}) {
		t.Fatalf("%+v", c)
	}
	_, err := New[withEndpoints]().Layer("env", values{"main": "nope"}).Load(t.Context())
	if le, ok := errors.AsType[*LayerError](err); !ok || le.Path != "main" || !strings.Contains(err.Error(), "not host:port") {
		t.Fatalf("bad text: %v", err)
	}
}

func TestValuerDecidesWhatAWriteStores(t *testing.T) {
	user := &doc{}
	r := load(t, New[withEndpoints]().Layer("user", user, Writable()))
	if err := r.Set("user", &withC.Main, endpoint{"h", 1}); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"main": map[string]any{"host": "h", "port": int64(1)}}
	if !reflect.DeepEqual(user.tree, want) {
		t.Fatalf("saved %#v", user.tree)
	}
	if r.Value().Main != (endpoint{"h", 1}) {
		t.Fatalf("read back %+v", r.Value().Main)
	}
	if got := r.Entries()[0].Value; got != "host=h,port=1" {
		t.Fatalf("explain %q", got)
	}
}

func TestAValuerResultNoLayerCanHoldIsAnError(t *testing.T) {
	r := load(t, New[withEndpoints]().Layer("user", &doc{}, Writable()))
	err := r.Set("user", &withC.Bad, badValue{1})
	if le, ok := errors.AsType[*LayerError](err); !ok || le.Path != "bad" || r.Pending() {
		t.Fatalf("set: %v", err)
	}
	if _, err := New[withEndpoints]().Defaults(withEndpoints{Bad: badValue{1}}).Schema(); err == nil {
		t.Error("Defaults accepted it")
	}
	if _, err := New[withEndpoints]().Define(Field(&withC.Bad).OneOf(badValue{1})).Schema(); err == nil {
		t.Error("OneOf accepted it")
	}
}

func TestPlainNormalizesGoValues(t *testing.T) {
	got, err := converters(nil).plain(map[string]any{"n": 3, "l": []string{"a"}, "d": time.Second, "e": endpoint{"h", 1}})
	want := map[string]any{"n": int64(3), "l": []any{"a"}, "d": "1s", "e": map[string]any{"host": "h", "port": int64(1)}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%#v, %v", got, err)
	}
	if _, err := converters(nil).plain(make(chan int)); err == nil {
		t.Fatal("chan accepted")
	}
}

func TestLoadTakesGoValuesAndDropsWhatNoWriteCouldStore(t *testing.T) {
	r, err := New[loadConfig]().Defaults(loadDefaults).Layer("odd", values{"port": make(chan int), "theme": "dark"}).Load(t.Context())
	le, ok := errors.AsType[*LayerError](err)
	if !ok || le.Layer != "odd" || le.Path != "port" || !strings.Contains(err.Error(), "cannot store a chan int") {
		t.Fatalf("error %v", err)
	}
	if c := r.Value(); c.Port != 8080 || c.Theme != "dark" || r.Origin("port") != DefaultsLayer {
		t.Fatalf("%+v", c)
	}
	user := &doc{}
	r = load(t, New[loadConfig]().Defaults(loadDefaults).Layer("user", user, Writable()))
	user.tree = map[string]any{"port": struct{}{}}
	if err := r.Set("user", &loadC.Theme, "x"); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err == nil || r.Value().Port != 8080 {
		t.Fatalf("reload after save: %v, port %d", err, r.Value().Port)
	}
}

// bag is a list that scans itself, counting its scans.
type bag []any

// [bag] implements [Scanner]
var _ Scanner = (*bag)(nil)

func (b *bag) ScanCfg(plain any) error {
	l, _ := plain.([]any)
	*b = append(bag{"scanned"}, l...)
	return nil
}

func TestAScannerOverAPlainKindIsStillAsked(t *testing.T) {
	type c struct{ Bag bag }
	r := load(t, New[c]().Layer("f", values{"bag": []any{int64(1)}}))
	if got := r.Value().Bag; len(got) != 2 || got[0] != "scanned" {
		t.Fatalf("%v", got)
	}
}

// ptrEndpoint has its methods on the pointer only.
type ptrEndpoint struct{ Host string }

// [ptrEndpoint] implements [Scanner]
var _ Scanner = (*ptrEndpoint)(nil)

// [ptrEndpoint] implements [Valuer]
var _ Valuer = (*ptrEndpoint)(nil)

func (e *ptrEndpoint) ScanCfg(plain any) error {
	s, _ := plain.(string)
	e.Host = s
	return nil
}

func (e *ptrEndpoint) CfgValue() (any, error) { return e.Host, nil }

func TestPointerValuersWorkWhereValuesAreNotAddressable(t *testing.T) {
	type c struct{ M map[string]ptrEndpoint }
	h := Fields[c]()
	if _, err := New[c]().Defaults(c{map[string]ptrEndpoint{"a": {"x"}}}).Schema(); err != nil {
		t.Fatal(err)
	}
	r := load(t, New[c]().Layer("user", &doc{}, Writable()))
	if err := r.Set("user", &h.M, map[string]ptrEndpoint{"a": {"y"}}); err != nil {
		t.Fatal(err)
	}
	if got, err := converters(nil).plain(ptrEndpoint{"z"}); err != nil || got != "z" {
		t.Fatalf("plain of a copy: %v, %v", got, err)
	}
}

func TestNaNAndInfinityAreNotPlain(t *testing.T) {
	if _, err := converters(nil).plain([]any{math.Inf(1)}); err == nil {
		t.Fatal("plain took infinity")
	}
	type c struct{ F float64 }
	h := Fields[c]()
	r := load(t, New[c]().Layer("user", &doc{}, Writable()))
	if err := r.Set("user", &h.F, math.NaN()); err == nil || r.Pending() {
		t.Fatalf("Set took NaN: %v", err)
	}
}

// shared returns its own map, not a copy.
type shared map[string]any

func (s shared) Load(context.Context, *Schema) (map[string]any, error) { return s, nil }

// [shared] implements [Layer]
var _ Layer = shared{}

// sharedSaver is a shared map that can save, for writes.
type sharedSaver struct{ shared }

func (sharedSaver) Save(context.Context, Changes) error { return nil }

// [sharedSaver] implements [Saver]
var _ Saver = sharedSaver{}

func TestLoadAndWritesLeaveTheLayersMapAlone(t *testing.T) {
	m := shared{"port": make(chan int), "theme": "x"}
	if _, err := New[loadConfig]().Layer("m", m).Load(t.Context()); err == nil {
		t.Fatal("chan accepted")
	}
	if len(m) != 2 {
		t.Fatalf("layer map changed on load: %v", m)
	}
	w := shared{"theme": "x"}
	r := load(t, New[loadConfig]().Layer("w", sharedSaver{w}, Writable()))
	if err := r.Set("w", &loadC.Theme, "y"); err != nil {
		t.Fatal(err)
	}
	if w["theme"] != "x" {
		t.Fatalf("layer map changed on Set: %v", w)
	}
}

type goValues struct {
	Port    int
	Tags    []string
	Timeout time.Duration
	Addr    netip.Addr
}

func TestLoadTakesWhatAGoProgramHolds(t *testing.T) {
	r, err := New[goValues]().Layer("l", values{
		"port": 9, "tags": []string{"a", "b"}, "timeout": time.Second, "addr": netip.MustParseAddr("::1"),
	}).Load(t.Context())
	c := r.Value()
	if err != nil || c.Port != 9 || !slices.Equal(c.Tags, []string{"a", "b"}) || c.Timeout != time.Second || c.Addr.String() != "::1" {
		t.Fatalf("%v %+v", err, c)
	}
}

func TestTheCoreKeepsACopyOfNestedLayerValues(t *testing.T) {
	type c struct {
		DB     struct{ DSN string } `cfg:"database"`
		Tags   []string
		Labels map[string]string
	}
	h := Fields[c]()
	tags := []any{"a"}
	labels := map[string]any{"k": "v"}
	r := load(t, New[c]().
		Layer("m", shared{"tags": tags, "labels": labels}).
		Layer("user", &doc{}, Writable()))
	tags[0], labels["k"] = "z", "w"
	if err := r.Set("user", &h.DB.DSN, "x"); err != nil {
		t.Fatal(err)
	}
	if v := r.Value(); v.Tags[0] != "a" || v.Labels["k"] != "v" {
		t.Fatalf("a change to the layer's values reached the result: %+v", v)
	}
}
