package cfgjson

import (
	"encoding/json/jsontext"
	"reflect"
	"strings"
	"testing"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
)

func TestJSONRejectsTrailingData(t *testing.T) {
	if _, err := Parser.Decode([]byte(`{"a": 1} {"b": 2}`)); err == nil {
		t.Fatal("trailing document accepted")
	}
	if _, err := Parser.Decode([]byte("{\"a\": 1}\n\n")); err != nil {
		t.Fatal(err)
	}
}

func TestJSONKeepsHTMLCharactersReadable(t *testing.T) {
	b, err := Parser.Encode(map[string]any{"dsn": "host=a&user=<b>"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "host=a&user=<b>") {
		t.Fatalf("got %s", b)
	}
}

func TestDecodeGivesPlainValues(t *testing.T) {
	doc, err := Parser.Decode([]byte(`{"i": 3, "f": 1.5, "e": 1e3, "s": "x", "b": true, "n": null, "l": [1, "a"], "m": {"k": 2}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"i": int64(3), "f": 1.5, "e": 1000.0, "s": "x", "b": true, "n": nil,
		"l": []any{int64(1), "a"}, "m": map[string]any{"k": int64(2)}}
	if !reflect.DeepEqual(doc, want) {
		t.Fatalf("got %#v", doc)
	}
	for _, bad := range []string{`[1]`, `{"a": 1, "a": 2}`, `{"a": }`} {
		if _, err := Parser.Decode([]byte(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestNewTakesJSONOptions(t *testing.T) {
	doc := map[string]any{"b": 1, "a": map[string]any{"c": "<x>"}}
	for name, tc := range map[string]struct {
		p    cfgfile.Parser
		want string
	}{
		"default": {Parser, "{\n  \"a\": {\n    \"c\": \"<x>\"\n  },\n  \"b\": 1\n}\n"},
		"tabs":    {New(jsontext.WithIndent("\t")), "{\n\t\"a\": {\n\t\t\"c\": \"<x>\"\n\t},\n\t\"b\": 1\n}\n"},
		"compact": {New(jsontext.Multiline(false), jsontext.EscapeForHTML(true)), `{"a":{"c":"\u003cx\u003e"},"b":1}` + "\n"},
	} {
		b, err := tc.p.Encode(doc)
		if err != nil || string(b) != tc.want {
			t.Errorf("%s: got %q, %v", name, b, err)
		}
	}
}

func patch(t *testing.T, orig string, c cfg.Changes) string {
	t.Helper()
	out, err := Parser.(cfgfile.Patcher).Patch([]byte(orig), c)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestPatchKeepsWhatItDoesNotTouchAsWritten(t *testing.T) {
	orig := "{\n    \"zeta\": 1.50,\n    \"big\": 1e3,\n    \"db\": {\"dsn\": \"x\", \"type\": \"sqlite\"},\n    \"alpha\": \"a\"\n}\n"
	got := patch(t, orig, cfg.Changes{Set: map[string]any{"db.type": "postgres", "new.key": int64(2)}, Unset: []string{"alpha"}})
	want := "{\n    \"zeta\": 1.50,\n    \"big\": 1e3,\n    \"db\": {\"dsn\": \"x\", \"type\": \"postgres\"},\n    \"new\": {\n        \"key\": 2\n    }\n}\n"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestPatchKeepsOneLineFilesAndCRLF(t *testing.T) {
	if got := patch(t, `{"b": 1, "a": 2}`, cfg.Changes{Set: map[string]any{"b": int64(3)}}); got != `{"b": 3, "a": 2}` {
		t.Errorf("one line: %q", got)
	}
	if got := patch(t, "{\n}\n", cfg.Changes{Set: map[string]any{"a": int64(1)}}); got != "{\n  \"a\": 1\n}\n" {
		t.Errorf("no indent to copy: %q", got)
	}
	got := patch(t, "{\r\n  \"a\": 1\r\n}\r\n", cfg.Changes{Set: map[string]any{"b": "x"}})
	if got != "{\r\n  \"a\": 1,\r\n  \"b\": \"x\"\r\n}\r\n" {
		t.Errorf("crlf: %q", got)
	}
}

func TestPatchPrunesEmptiedObjectsAndReplacesScalarsOnTheWay(t *testing.T) {
	got := patch(t, `{"db": {"dsn": "x"}, "a": 1, "s": "flat"}`, cfg.Changes{Set: map[string]any{"s.deep": true}, Unset: []string{"db.dsn", "missing.key"}})
	if got != `{"a": 1, "s": {"deep": true}}` {
		t.Fatalf("got %q", got)
	}
	if _, err := Parser.(cfgfile.Patcher).Patch([]byte(`[1]`), cfg.Changes{}); err == nil {
		t.Fatal("array patched")
	}
}

func TestPatchCopiesUntouchedValuesByteForByte(t *testing.T) {
	orig := "{\n  \"tags\": [\"a\",   \"b\"],\n  \"keep\": {\n      \"odd\":   true\n  },\n  \"x\": 1\n}"
	got := patch(t, orig, cfg.Changes{Set: map[string]any{"x": []any{"c", "d"}}})
	want := "{\n  \"tags\": [\"a\",   \"b\"],\n  \"keep\": {\n      \"odd\":   true\n  },\n  \"x\": [\"c\", \"d\"]\n}"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if got := patch(t, orig, cfg.Changes{}); got != orig {
		t.Fatalf("no changes: %q", got)
	}
}

func TestPatchSpacingIgnoresStringsAndFallsBackToTheParser(t *testing.T) {
	for orig, want := range map[string]string{
		// no inline comma to copy: the parser's ", "
		`{"a": 1}`:           `{"a": 1, "m": {"j": "w", "k": "v"}, "t": [1, 2]}`,
		"{\n  \"a\": 1\n}\n": "{\n  \"a\": 1,\n  \"m\": {\n    \"j\": \"w\",\n    \"k\": \"v\"\n  },\n  \"t\": [1, 2]\n}\n",
		// commas and colons inside strings say nothing
		`{"n": "a,b:c", "x": ["p", "q"]}`: `{"n": "a,b:c", "x": ["p", "q"], "m": {"j": "w", "k": "v"}, "t": [1, 2]}`,
		`{"n":"a, b: c","x":["p","q"]}`:   `{"n":"a, b: c","x":["p","q"],"m":{"j":"w","k":"v"},"t":[1,2]}`,
	} {
		got := patch(t, orig, cfg.Changes{Set: map[string]any{"m.j": "w", "m.k": "v", "t": []any{int64(1), int64(2)}}})
		if got != want {
			t.Errorf("%q:\n got %q\nwant %q", orig, got, want)
		}
	}
}

func TestPatchKeepsHowKeysAreSpelled(t *testing.T) {
	got := patch(t, `{"caf\u00e9": 1, "a\/b": 2}`, cfg.Changes{Set: map[string]any{"x": int64(3)}})
	if got != `{"caf\u00e9": 1, "a\/b": 2, "x": 3}` {
		t.Fatalf("got %s", got)
	}
}

func TestPatchEditsTheRepeatedNameThatIsRead(t *testing.T) {
	p := New(jsontext.AllowDuplicateNames(true))
	orig := []byte(`{"a": 1, "a": 2}`)
	out, err := p.(cfgfile.Patcher).Patch(orig, cfg.Changes{Set: map[string]any{"a": int64(3)}})
	if err != nil {
		t.Fatal(err)
	}
	if doc, err := p.Decode(out); err != nil || doc["a"] != int64(3) {
		t.Fatalf("%s read back as %v, %v", out, doc, err)
	}
	out, err = p.(cfgfile.Patcher).Patch(orig, cfg.Changes{Unset: []string{"a"}})
	if err != nil || string(out) != `{}` {
		t.Fatalf("unset: %s, %v", out, err)
	}
}
