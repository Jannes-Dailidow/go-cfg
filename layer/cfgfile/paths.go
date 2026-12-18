package cfgfile

import (
	"os"
	"path/filepath"
	"runtime"
)

// SystemDir is the system-wide config directory of app: %ProgramData%\app on
// Windows, /etc/app elsewhere. It is "" when %ProgramData% is not set.
func SystemDir(app string) string {
	if runtime.GOOS == "windows" {
		pd := os.Getenv("ProgramData")
		if pd == "" {
			return ""
		}
		return filepath.Join(pd, app)
	}
	return filepath.Join("/etc", app)
}

// UserDir is the per-user config directory of app: $XDG_CONFIG_HOME/app when set,
// else under [os.UserConfigDir]. It is "" when neither is known.
func UserDir(app string) string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, app)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, app)
}

// InDir joins dir and name, keeping "" for an unknown dir, so a [File] on
// it is an empty layer rather than a file in the working directory.
func InDir(dir, name string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, name)
}
