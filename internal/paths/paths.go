// Package paths expands and shortens user-facing paths (~, $VARS).
package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Expand replaces environment variables and a leading "~" with their values.
// It does not make the path absolute.
func Expand(p string) (string, error) {
	if p == "" {
		return "", fmt.Errorf("empty path")
	}
	p = os.ExpandEnv(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("expand %q: %w", p, err)
		}
		p = filepath.Join(home, p[1:])
	}
	return filepath.Clean(p), nil
}

// FromHome expands p and, when it is still relative, resolves it against the
// user's home directory.
func FromHome(p string) (string, error) {
	return From(p, "~")
}

// From expands p and, when it is still relative, resolves it against base
// (which is expanded too).
func From(p, base string) (string, error) {
	exp, err := Expand(p)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(exp) {
		return exp, nil
	}
	b, err := Expand(base)
	if err != nil {
		return "", err
	}
	return filepath.Join(b, exp), nil
}

// Contract replaces the home directory prefix with "~" for display and for
// storing portable paths in the config.
func Contract(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return p
}
