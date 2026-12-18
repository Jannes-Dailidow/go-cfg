package cfgfile

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestUserDirPrefersXDG(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	if got := UserDir("app"); got != filepath.Join(xdg, "app") {
		t.Fatal(got)
	}
}

func TestSystemDirPerPlatform(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("ProgramData", `C:\PD`)
		if got := SystemDir("app"); got != `C:\PD\app` {
			t.Fatal(got)
		}
		t.Setenv("ProgramData", "")
		if got := SystemDir("app"); got != "" {
			t.Fatal(got)
		}
		return
	}
	if got := SystemDir("app"); got != "/etc/app" {
		t.Fatal(got)
	}
}

func TestInDirKeepsAnUnknownDirEmpty(t *testing.T) {
	if InDir("", "c.json") != "" || InDir("d", "c.json") != filepath.Join("d", "c.json") {
		t.Fatal("InDir")
	}
}
