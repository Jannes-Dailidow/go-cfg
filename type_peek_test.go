package cfg

import (
	"errors"
	"strings"
	"testing"
)

type versioned struct {
	Version int    `cfg:",required"`
	Name    string `cfg:",required"`
	Port    int
}

var vh = Fields[versioned]()

func TestPeekReadsOnlyTheLayersAboveTheValue(t *testing.T) {
	sys := &doc{tree: map[string]any{"version": int64(1), "port": int64(80)}}
	user := &doc{tree: map[string]any{"version": int64(2)}}
	b := New[versioned]().Layer("system", sys).Layer("user", user)
	v, origin, err := b.Peek(t.Context(), &vh.Version)
	if err != nil || v != 2 || origin != "user" {
		t.Fatalf("got %v from %q: %v", v, origin, err)
	}
	if sys.loads != 0 || user.loads != 1 {
		t.Fatalf("loads: system %d, user %d", sys.loads, user.loads)
	}
	p, origin, err := b.Peek(t.Context(), &vh.Port)
	if err != nil || p != 80 || origin != "system" {
		t.Fatalf("got %v from %q: %v", p, origin, err)
	}
	if sys.loads != 1 || user.loads != 2 {
		t.Fatalf("nothing is kept: system %d, user %d", sys.loads, user.loads)
	}
}

func TestPeekSkipsAValueThatDoesNotFit(t *testing.T) {
	b := New[versioned]().
		Layer("system", values{"version": int64(1)}).
		Layer("user", values{"version": "two", "port": "bad"})
	v, origin, err := b.Peek(t.Context(), &vh.Version)
	if v != 1 || origin != "system" || err == nil || !strings.Contains(err.Error(), "layer user: version") {
		t.Fatalf("got %v from %q: %v", v, origin, err)
	}
	if strings.Contains(err.Error(), "port") {
		t.Fatalf("reports another field: %v", err)
	}
}

func TestPeekReportsAValueWhereItsSectionBelongs(t *testing.T) {
	type c struct {
		DB schemaPool `cfg:"database"`
	}
	H := Fields[c]()
	b := New[c]().Layer("system", values{"database.dsn": "x"}).Layer("user", &doc{tree: map[string]any{"database": "y"}})
	v, origin, err := b.Peek(t.Context(), &H.DB.DSN)
	le, ok := errors.AsType[*LayerError](err)
	if v != "x" || origin != "system" || !ok || le.Layer != "user" || le.Path != "database" {
		t.Fatalf("got %v from %q: %v", v, origin, err)
	}
}

func TestPeekFallsBackToTheDefault(t *testing.T) {
	b := New[versioned]().Defaults(versioned{Port: 8080}).Layer("user", values{})
	if v, origin, err := b.Peek(t.Context(), &vh.Port); err != nil || v != 8080 || origin != DefaultsLayer {
		t.Fatalf("got %v from %q: %v", v, origin, err)
	}
	v, origin, err := b.Peek(t.Context(), &vh.Version)
	if err != nil || v != 0 || origin != "" {
		t.Fatalf("unset: got %v from %q: %v", v, origin, err)
	}
}

func TestPeekLeavesWholeConfigChecksToLoad(t *testing.T) {
	b := New[versioned]().Layer("user", values{"version": int64(2)})
	if _, _, err := b.Peek(t.Context(), &vh.Version); err != nil {
		t.Fatalf("peek: %v", err)
	}
	if _, err := b.Load(t.Context()); !errors.Is(err, ErrRequired) {
		t.Fatalf("load: %v", err)
	}
}

func TestPeekReportsAFailedLayerAndGoesOn(t *testing.T) {
	user := &doc{tree: map[string]any{"version": int64(2)}, err: errors.New("broken")}
	b := New[versioned]().Layer("system", values{"version": int64(1)}).Layer("user", user)
	v, origin, err := b.Peek(t.Context(), &vh.Version)
	if v != 1 || origin != "system" || err == nil || !strings.Contains(err.Error(), "layer user: broken") {
		t.Fatalf("got %v from %q: %v", v, origin, err)
	}
}

func TestPeekReportsABrokenSetupAndAForeignPointer(t *testing.T) {
	b := New[versioned]().Layer("user", values{}).Layer("user", values{})
	if _, _, err := b.Peek(t.Context(), &vh.Version); err == nil || !strings.Contains(err.Error(), "two layers") {
		t.Fatalf("setup: %v", err)
	}
	var loose versioned
	if _, _, err := New[versioned]().Peek(t.Context(), &loose.Version); err == nil {
		t.Fatal("a pointer outside the handle accepted")
	}
}
