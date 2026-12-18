package cfg

import (
	"slices"
	"strings"
	"testing"
)

type explained struct {
	Name     string
	Password string `cfg:",secret"`
	Token    string `cfg:",secret"`
	Ports    []int
	Pin      int `cfg:",secret"`
}

func TestEntriesShowValuesOriginsAndRedactSetSecrets(t *testing.T) {
	r := load(t, New[explained]().Defaults(explained{"app", "", "", []int{1, 2}, 0}).Layer("env", values{"password": "hunter2"}))
	want := []Entry{
		{"name", "app", DefaultsLayer},
		{"password", Redacted, "env"},
		{"token", "", ""},
		{"ports", "1,2", DefaultsLayer},
		{"pin", "0", ""},
	}
	if got := r.Entries(); !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
	var b strings.Builder
	if err := r.Explain(&b); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "hunter2") || !strings.Contains(b.String(), "token") ||
		!strings.HasPrefix(b.String(), "PATH") {
		t.Fatalf("explain:\n%s", b.String())
	}
}
