package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nested", "config.json")
	want := Sample()
	if err := Save(p, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.DotfilesDir != want.DotfilesDir || len(got.Links) != len(want.Links) ||
		got.Links[1] != want.Links[1] || got.Backup.Keep != want.Backup.Keep ||
		got.Backup.Entries[0].Exclude[1] != want.Backup.Entries[0].Exclude[1] {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", got, want)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %v, want 0644", info.Mode().Perm())
	}
	// No temp files left next to the config.
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("dir has %d entries, want 1", len(entries))
	}
}

func TestSaveWritesThroughSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "dotctl.json")
	link := filepath.Join(dir, "config.json")
	if err := Save(real, &Config{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}

	if err := Save(link, &Config{DotfilesDir: "~/x"}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		t.Fatal("config symlink was replaced by a regular file")
	}
	got, err := Load(real)
	if err != nil {
		t.Fatal(err)
	}
	if got.DotfilesDir != "~/x" {
		t.Fatalf("real file not updated: %+v", got)
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want ErrNotExist", err)
	}
}

func TestLoadRejectsUnknownFieldsAndInvalid(t *testing.T) {
	tests := map[string]string{
		"typo":         `{"links":[{"name":"git","source":"a","taget":"b"}]}`,
		"duplicate":    `{"links":[{"name":"a","source":"x","target":"y"},{"name":"a","source":"x","target":"z"}]}`,
		"dup target":   `{"links":[{"name":"a","source":"x","target":"~/t"},{"name":"b","source":"y","target":"~/t"}]}`,
		"missing dest": `{"backup":{"entries":[{"name":"d","path":"~/d"}]}}`,
		"bad glob":     `{"backup":{"destination":"/b","entries":[{"name":"d","path":"~/d","exclude":["["]}]}}`,
		"slash name":   `{"backup":{"destination":"/b","entries":[{"name":"a/b","path":"~/d"}]}}`,
		"bad json":     `{`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "c.json")
			os.WriteFile(p, []byte(body), 0o644)
			if _, err := Load(p); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestPathResolution(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DOTS", "/srv/dots")

	c := &Config{DotfilesDir: "~/dotfiles"}
	cases := []struct {
		name string
		fn   func(Link) (string, error)
		in   string
		want string
	}{
		{"relative source", c.SourcePath, "git/.gitconfig", filepath.Join(home, "dotfiles", "git", ".gitconfig")},
		{"absolute source", c.SourcePath, "/etc/x", "/etc/x"},
		{"env source", c.SourcePath, "$DOTS/zed", "/srv/dots/zed"},
		{"tilde target", c.TargetPath, "~/.gitconfig", filepath.Join(home, ".gitconfig")},
		{"relative target", c.TargetPath, ".config/zed", filepath.Join(home, ".config", "zed")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.fn(Link{Name: "x", Source: tc.in, Target: tc.in})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}

	if _, err := (&Config{}).SourcePath(Link{Source: "rel"}); err == nil {
		t.Fatal("relative source without dotfiles_dir should fail")
	}
}

func TestFindLinks(t *testing.T) {
	c := Sample()
	all, _ := c.FindLinks(nil)
	if len(all) != 3 {
		t.Fatalf("got %d links", len(all))
	}
	some, err := c.FindLinks([]string{"claude", "git"})
	if err != nil || len(some) != 2 || some[0].Name != "git" {
		t.Fatalf("got %v err=%v (want config order)", some, err)
	}
	_, err = c.FindLinks([]string{"git", "vim"})
	if err == nil || !strings.Contains(err.Error(), `"vim"`) {
		t.Fatalf("err = %v, want unknown vim", err)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv(EnvPath, "/x/dotctl.json")
	if p, _ := DefaultPath(); p != "/x/dotctl.json" {
		t.Fatalf("env override: %s", p)
	}
	t.Setenv(EnvPath, "")
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if p, _ := DefaultPath(); p != "/xdg/dotctl/config.json" {
		t.Fatalf("xdg: %s", p)
	}
}
