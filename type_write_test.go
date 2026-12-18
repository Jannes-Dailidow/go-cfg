package cfg

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

var loadC = Fields[loadConfig]()

func TestSaveWritesOnlyTheLayersOwnValues(t *testing.T) {
	user := &doc{tree: map[string]any{"port": int64(1)}}
	r := load(t, New[loadConfig]().Defaults(loadDefaults).
		Layer("user", user, Writable()).
		Layer("env", values{"database.dsn": "postgres://secret"}).
		Layer("flags", values{"verbose": "true"}))
	if err := r.Set("user", &loadC.Theme, "light"); err != nil {
		t.Fatal(err)
	}
	if r.Value().Theme != "light" || r.Origin("theme") != "user" || !r.Pending() {
		t.Fatalf("set not merged: %+v", r.Value())
	}
	if !reflect.DeepEqual(user.tree, map[string]any{"port": int64(1)}) {
		t.Fatalf("saved before Save: %v", user.tree)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"port": int64(1), "theme": "light"}
	if !reflect.DeepEqual(user.tree, want) {
		t.Fatalf("saved %v, want %v", user.tree, want)
	}
	if r.Pending() {
		t.Fatal("still pending after Save")
	}
}

func TestSaveKeepsWhatOthersWroteSinceLoadAndUnknownKeys(t *testing.T) {
	user := &doc{tree: map[string]any{"theme": "dark"}}
	r := load(t, New[loadConfig]().Layer("user", user, Writable()))
	user.tree = map[string]any{"theme": "dark", "port": int64(9), "plugin": map[string]any{"x": int64(1)}}
	if err := r.Set("user", &loadC.LogLevel, "debug"); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"theme": "dark", "port": int64(9), "log_level": "debug", "plugin": map[string]any{"x": int64(1)}}
	if !reflect.DeepEqual(user.tree, want) {
		t.Fatalf("saved %v", user.tree)
	}
	if r.Value().Port != 9 {
		t.Fatalf("save did not read the layer again: %+v", r.Value())
	}
}

func TestUnsetLetsTheLowerLayerShowAndPrunesEmptyMaps(t *testing.T) {
	user := &doc{tree: map[string]any{"database": map[string]any{"dsn": "mine"}, "theme": "dark"}}
	r := load(t, New[loadConfig]().Defaults(loadDefaults).Layer("user", user, Writable()))
	if err := r.Unset("user", &loadC.DB.DSN); err != nil {
		t.Fatal(err)
	}
	if r.Value().DB.DSN != "./app.db" || r.Origin("database.dsn") != DefaultsLayer {
		t.Fatalf("%+v", r.Value())
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(user.tree, map[string]any{"theme": "dark"}) {
		t.Fatalf("saved %v", user.tree)
	}
}

func TestSetPathConvertsAndStoresTheTypedValue(t *testing.T) {
	user := &doc{}
	r := load(t, New[loadConfig]().Layer("user", user, Writable()))
	if err := r.SetPath("user", "port", "8080"); err != nil {
		t.Fatal(err)
	}
	err := r.SetPath("user", "port", "x")
	if le, ok := errors.AsType[*LayerError](err); !ok || le.Path != "port" {
		t.Fatalf("bad value: %v", err)
	}
	if err := r.SetPath("user", "nope", 1); err == nil {
		t.Fatal("unknown path accepted")
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(user.tree, map[string]any{"port": int64(8080)}) {
		t.Fatalf("saved %v", user.tree)
	}
}

func TestWritesNeedAWritableLayer(t *testing.T) {
	r := load(t, New[loadConfig]().Defaults(loadDefaults).Layer("user", &doc{}).Layer("env", values{}))
	for _, layer := range []string{"user", "env", DefaultsLayer} {
		if err := r.Set(layer, &loadC.Theme, "x"); !errors.Is(err, ErrReadOnly) {
			t.Errorf("%s: %v", layer, err)
		}
	}
	if err := r.Set("nope", &loadC.Theme, "x"); err == nil || errors.Is(err, ErrReadOnly) {
		t.Errorf("unknown layer: %v", err)
	}
	if err := r.Set("user", &defC.Legacy, "x"); err == nil {
		t.Error("handle of another type accepted")
	}
	if _, err := New[loadConfig]().Layer("env", values{}, Writable()).Load(t.Context()); err == nil {
		t.Error("writable layer that cannot save accepted")
	}
}

func TestSetOnASectionSaysToSetItsFields(t *testing.T) {
	r := load(t, New[loadConfig]().Layer("user", &doc{}, Writable()))
	if err := r.Set("user", &loadC.DB, loadDB{}); err == nil || !strings.Contains(err.Error(), "section") {
		t.Fatalf("set: %v", err)
	}
}

func TestFailedSaveKeepsChangesPending(t *testing.T) {
	user := &doc{}
	r := load(t, New[loadConfig]().Layer("user", user, Writable()))
	user.err = errors.New("disk full")
	if err := r.Set("user", &loadC.Theme, "x"); err != nil {
		t.Fatal(err)
	}
	err := r.Save(t.Context())
	if le, ok := errors.AsType[*LayerError](err); !ok || le.Layer != "user" {
		t.Fatalf("save: %v", err)
	}
	if !r.Pending() || r.Value().Theme != "x" {
		t.Fatal("changes lost")
	}
}

func TestSaveReportsOnlyTheLayersItWrote(t *testing.T) {
	r, _ := New[loadConfig]().Layer("user", &doc{}, Writable()).Layer("env", values{"port": "eighty"}).Load(t.Context())
	if err := r.Set("user", &loadC.Theme, "x"); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatalf("a bad env value failed the save: %v", err)
	}
}

func TestReadOnlyComesBeforeTheValueCheck(t *testing.T) {
	r := load(t, New[loadConfig]().Layer("env", values{}))
	if err := r.SetPath("env", "port", "x"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("got %v", err)
	}
}

func TestResultIsSafeForConcurrentUse(t *testing.T) {
	user := &doc{}
	r := load(t, New[loadConfig]().Defaults(loadDefaults).Layer("user", user, Writable()))
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 20 {
				_ = r.Set("user", &loadC.Port, i*100+j)
				_ = r.Value()
				_ = r.Origin("port")
				_ = r.Entries()
				_ = r.Pending()
				if j%5 == 0 {
					_ = r.Save(t.Context())
				}
			}
		})
	}
	wg.Wait()
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := user.tree["port"]; got != int64(r.Value().Port) {
		t.Fatalf("saved %v, value %d", got, r.Value().Port)
	}
}
