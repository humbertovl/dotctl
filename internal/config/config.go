// Package config loads and saves dotctl's JSON configuration.
//
// The file is meant to be edited by hand as well as by the CLI, so loading is
// strict (unknown fields are rejected to catch typos) and saving keeps a
// stable, indented layout.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/humbertovl/dotctl/internal/paths"
)

// EnvPath overrides the default config location.
const EnvPath = "DOTCTL_CONFIG"

// Config is the whole configuration file.
type Config struct {
	// DotfilesDir is where the real config files live (usually a git repo).
	// Relative link sources are resolved against it.
	DotfilesDir string `json:"dotfiles_dir"`
	Links       []Link `json:"links"`
	Backup      Backup `json:"backup"`
}

// Link maps a file or directory in DotfilesDir to the place where a symlink
// pointing at it should exist.
type Link struct {
	Name string `json:"name"`
	// Source is the real file. Relative paths are resolved against DotfilesDir.
	Source string `json:"source"`
	// Target is where the symlink is created. Relative paths are resolved
	// against the home directory.
	Target string `json:"target"`
}

// Backup configures where and what to back up.
type Backup struct {
	// Destination is the directory that receives the archives.
	Destination string `json:"destination"`
	// Keep is how many archives to keep per entry; 0 keeps them all.
	Keep    int           `json:"keep"`
	Entries []BackupEntry `json:"entries"`
}

// BackupEntry is one file or directory to archive.
type BackupEntry struct {
	Name string `json:"name"`
	// Path to back up. Relative paths are resolved against the home directory.
	Path string `json:"path"`
	// Exclude holds glob patterns matched against each entry's base name and
	// its slash-separated path relative to Path (e.g. "node_modules", "*.log",
	// "cache/*").
	Exclude []string `json:"exclude,omitempty"`
}

// DefaultPath returns $DOTCTL_CONFIG, else $XDG_CONFIG_HOME/dotctl/config.json,
// else ~/.config/dotctl/config.json.
func DefaultPath() (string, error) {
	if p := os.Getenv(EnvPath); p != "" {
		return paths.FromHome(p)
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "dotctl", "config.json"), nil
	}
	return paths.FromHome("~/.config/dotctl/config.json")
}

// Load reads and validates the config at path. A missing file yields an error
// matching fs.ErrNotExist.
func Load(file string) (*Config, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", file, err)
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", file, err)
	}
	return &c, nil
}

// Save validates c and writes it atomically to path. If path is a symlink
// (e.g. the config itself lives in a dotfiles repo) the link's destination is
// written, so the link stays intact.
func Save(file string, c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(file); err == nil {
		file = resolved
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".dotctl-config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// Validate checks required fields, unique names and glob syntax.
func (c *Config) Validate() error {
	var errs []error
	seen := map[string]bool{}
	targets := map[string]string{}
	for i, l := range c.Links {
		switch {
		case l.Name == "":
			errs = append(errs, fmt.Errorf("links[%d]: name is required", i))
		case seen[l.Name]:
			errs = append(errs, fmt.Errorf("links[%d]: duplicate name %q", i, l.Name))
		}
		seen[l.Name] = true
		if l.Source == "" {
			errs = append(errs, fmt.Errorf("links[%d] (%s): source is required", i, l.Name))
		}
		if l.Target == "" {
			errs = append(errs, fmt.Errorf("links[%d] (%s): target is required", i, l.Name))
		} else if other, dup := targets[l.Target]; dup {
			errs = append(errs, fmt.Errorf("links[%d] (%s): target %q is already used by %q", i, l.Name, l.Target, other))
		} else {
			targets[l.Target] = l.Name
		}
	}

	seen = map[string]bool{}
	for i, e := range c.Backup.Entries {
		switch {
		case e.Name == "":
			errs = append(errs, fmt.Errorf("backup.entries[%d]: name is required", i))
		case seen[e.Name]:
			errs = append(errs, fmt.Errorf("backup.entries[%d]: duplicate name %q", i, e.Name))
		case e.Name != filepath.Base(e.Name) || e.Name == "." || e.Name == "..":
			errs = append(errs, fmt.Errorf("backup.entries[%d]: name %q must not contain path separators", i, e.Name))
		}
		seen[e.Name] = true
		if e.Path == "" {
			errs = append(errs, fmt.Errorf("backup.entries[%d] (%s): path is required", i, e.Name))
		}
		for _, pat := range e.Exclude {
			if _, err := path.Match(pat, ""); err != nil {
				errs = append(errs, fmt.Errorf("backup.entries[%d] (%s): bad exclude pattern %q", i, e.Name, pat))
			}
		}
	}
	if len(c.Backup.Entries) > 0 && c.Backup.Destination == "" {
		errs = append(errs, errors.New("backup.destination is required when backup entries exist"))
	}
	if c.Backup.Keep < 0 {
		errs = append(errs, errors.New("backup.keep must be >= 0"))
	}
	return errors.Join(errs...)
}

// SourcePath returns the absolute path of a link's real file.
func (c *Config) SourcePath(l Link) (string, error) {
	exp, err := paths.Expand(l.Source)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(exp) {
		return exp, nil
	}
	if c.DotfilesDir == "" {
		return "", fmt.Errorf("link %q: source %q is relative but dotfiles_dir is not set", l.Name, l.Source)
	}
	return paths.From(exp, c.DotfilesDir)
}

// TargetPath returns the absolute path where a link's symlink belongs.
func (c *Config) TargetPath(l Link) (string, error) {
	return paths.FromHome(l.Target)
}

// FindLinks returns the links with the given names, in config order, or all
// links when names is empty.
func (c *Config) FindLinks(names []string) ([]Link, error) {
	return pick(c.Links, names, func(l Link) string { return l.Name }, "link")
}

// FindBackups returns the backup entries with the given names, or all of them
// when names is empty.
func (c *Config) FindBackups(names []string) ([]BackupEntry, error) {
	return pick(c.Backup.Entries, names, func(e BackupEntry) string { return e.Name }, "backup entry")
}

func pick[T any](items []T, names []string, name func(T) string, kind string) ([]T, error) {
	if len(names) == 0 {
		return items, nil
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var out []T
	for _, it := range items {
		if want[name(it)] {
			out = append(out, it)
			delete(want, name(it))
		}
	}
	if len(want) > 0 {
		var missing []error
		for _, n := range names {
			if want[n] {
				missing = append(missing, fmt.Errorf("unknown %s %q", kind, n))
			}
		}
		return nil, errors.Join(missing...)
	}
	return out, nil
}

// Sample returns a starter config written by `dotctl init`.
func Sample() *Config {
	return &Config{
		DotfilesDir: "~/dotfiles",
		Links: []Link{
			{Name: "git", Source: "git/.gitconfig", Target: "~/.gitconfig"},
			{Name: "zed", Source: "zed/settings.json", Target: "~/.config/zed/settings.json"},
			{Name: "claude", Source: "claude/settings.json", Target: "~/.claude/settings.json"},
		},
		Backup: Backup{
			Destination: "~/Backups/dotctl",
			Keep:        5,
			Entries: []BackupEntry{
				{Name: "documents", Path: "~/Documents", Exclude: []string{".DS_Store", "node_modules"}},
			},
		},
	}
}
