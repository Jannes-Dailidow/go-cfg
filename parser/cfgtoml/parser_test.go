package cfgtoml

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	cfg "github.com/jannes-dailidow/go-cfg"
	"github.com/jannes-dailidow/go-cfg/layer/cfgfile"
)

type config struct {
	Port    int
	Timeout time.Duration
	DB      struct {
		DSN string `cfg:"dsn"`
	} `cfg:"database"`
	Tags []string
}

var C = cfg.Fields[config]()

func TestLoadAndSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.toml")
	content := "port = 8080\ntimeout = \"5s\"\ntags = [\"a\"]\nkeep = true\n\n[database]\ndsn = \"x\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := cfg.New[config]().Layer("f", cfgfile.New(path, Parser), cfg.Writable()).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c := r.Value()
	if c.Port != 8080 || c.Timeout != 5*time.Second || c.DB.DSN != "x" || len(c.Tags) != 1 {
		t.Fatalf("%+v", c)
	}
	if err := r.Set("f", &C.DB.DSN, "y"); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	doc, err := Parser.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if doc["keep"] != true || doc["database"].(map[string]any)["dsn"] != "y" || doc["port"] != int64(8080) {
		t.Fatalf("file:\n%s", data)
	}
}
