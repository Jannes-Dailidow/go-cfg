package cfg

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type validated struct {
	Name string `cfg:",required"`
	Min  int
	Max  int
}

var vC = Fields[validated]()

func (v validated) Validate() error {
	if v.Min > v.Max {
		return errors.New("min above max")
	}
	return nil
}

func TestLoadReportsRequiredFieldsNoLayerSet(t *testing.T) {
	r, err := New[validated]().Load(t.Context())
	if !errors.Is(err, ErrRequired) || !strings.Contains(err.Error(), "name") || r == nil {
		t.Fatalf("got %v", err)
	}
	if _, err := New[validated]().Layer("env", values{"name": ""}).Load(t.Context()); err != nil {
		t.Fatalf("an empty value set by a layer counts as set: %v", err)
	}
	if _, err := New[validated]().Defaults(validated{"x", 0, 0}).Load(t.Context()); err != nil {
		t.Fatalf("a default counts as set: %v", err)
	}
}

func TestLoadRunsTheTypesValidation(t *testing.T) {
	b := New[validated]().Defaults(validated{"x", 5, 1})
	if _, err := b.Load(t.Context()); err == nil || err.Error() != "min above max" {
		t.Fatalf("type validation: %v", err)
	}
}

func TestUnknownListsKeysTheSchemaLacksPerLayer(t *testing.T) {
	system := &doc{tree: map[string]any{"other_tool": 1}}
	user := &doc{tree: map[string]any{"name": "x", "nmae": "y", "deep": map[string]any{"a": 1}}}
	r, err := New[validated]().Layer("system", system).Layer("user", user, Writable()).Layer("env", values{"name": "z"}).Load(t.Context())
	if err != nil {
		t.Fatalf("unknown keys are not errors: %v", err)
	}
	want := map[string][]string{"system": {"other_tool"}, "user": {"deep", "nmae"}}
	if got := r.Unknown(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if err := r.Set("user", &vC.Name, "w"); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := r.Unknown()["user"]; !slices.Equal(got, []string{"deep", "nmae"}) || user.tree["nmae"] != "y" {
		t.Fatalf("after save: %v %v", got, user.tree)
	}
}
