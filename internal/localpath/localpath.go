// Package localpath resolves the user-owned directories used by the
// unprivileged provider and lighthouse.
package localpath

import (
	"errors"
	"os"
	"path/filepath"
)

// appName is the directory shared by every friendsnet component.
const appName = "friendsnet"

// DefaultDir returns the default data directory for a component.
//
// Precedence:
//  1. the value of overrideEnv, when set (for example FND_DIR),
//  2. $XDG_DATA_HOME/friendsnet/<component>,
//  3. $HOME/.local/share/friendsnet/<component>,
//  4. ./data/<component> when no home directory can be determined.
//
// The last fallback keeps a shell without HOME usable; it matches the legacy
// relative defaults and remains writable by the invoking user.
func DefaultDir(component, overrideEnv string) string {
	if overrideEnv != "" {
		if v := os.Getenv(overrideEnv); v != "" {
			return v
		}
	}
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, appName, component)
	}
	if home := os.Getenv("HOME"); home != "" {
		return filepath.Join(home, ".local", "share", appName, component)
	}
	return filepath.Join(".", "data", component)
}

// ConfigHome returns $XDG_CONFIG_HOME, falling back to $HOME/.config.
func ConfigHome() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return xdg, nil
	}
	home := os.Getenv("HOME")
	if home == "" {
		return "", errors.New("cannot determine a home directory; set HOME or XDG_CONFIG_HOME")
	}
	return filepath.Join(home, ".config"), nil
}

// UserUnitDir returns the systemd user unit directory
// ($XDG_CONFIG_HOME/systemd/user, normally ~/.config/systemd/user).
func UserUnitDir() (string, error) {
	cfg, err := ConfigHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "systemd", "user"), nil
}
