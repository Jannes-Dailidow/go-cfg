package cfgyaml

import (
	"strings"
	"testing"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
)

func patch(t *testing.T, orig string, set map[string]any, unset ...string) (string, error) {
	t.Helper()
	out, err := Parser.(cfgfile.Patcher).Patch([]byte(orig), cfg.Changes{Set: set, Unset: unset})
	return string(out), err
}

func TestPatchKeepsAnAnchorOnAReplacedValue(t *testing.T) {
	got, err := patch(t, "x: &a 1\ny: *a\n", map[string]any{"x": int64(5)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parser.Decode([]byte(got)); err != nil {
		t.Fatalf("wrote a broken file:\n%s\n%v", got, err)
	}
	if got != "x: &a 5\ny: *a\n" {
		t.Fatalf("got %q", got)
	}
}

func TestPatchBelowAnAliasKeepsTheInheritedKeys(t *testing.T) {
	orig := "base: &b\n  type: sqlite\n  dsn: x\ndatabase: *b\n"
	got, err := patch(t, orig, map[string]any{"database.dsn": "y"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Parser.Decode([]byte(got))
	if err != nil {
		t.Fatalf("broken:\n%s", got)
	}
	db := doc["database"].(map[string]any)
	base := doc["base"].(map[string]any)
	if db["type"] != "sqlite" || db["dsn"] != "y" || base["dsn"] != "x" {
		t.Fatalf("got:\n%s", got)
	}
}

func TestPatchRefusesToRemoveAnAnchorStillInUse(t *testing.T) {
	if _, err := patch(t, "x: &a 1\ny: *a\n", nil, "x"); err == nil {
		t.Fatal("removed an anchor an alias needs")
	}
}

func TestPatchRefusesMultiDocumentFiles(t *testing.T) {
	if _, err := patch(t, "a: 1\n---\nb: 2\n", map[string]any{"a": int64(3)}); err == nil {
		t.Fatal("dropped the second document")
	}
	if _, err := Parser.Decode([]byte("a: 1\n---\nb: 2\n")); err == nil {
		t.Fatal("read only the first document")
	}
}

func TestPatchFillsANullDocument(t *testing.T) {
	for _, orig := range []string{"---\n", "~\n", "null\n", "# only a comment\n"} {
		got, err := patch(t, orig, map[string]any{"a": int64(1)})
		if err != nil || !strings.Contains(got, "a: 1") {
			t.Errorf("%q: got %q, %v", orig, got, err)
		}
	}
}
