package linker

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/humbertovl/dotctl/internal/config"
)

// setup returns a dotfiles dir with one source file and a separate home dir.
func setup(t *testing.T) (src, home string) {
	t.Helper()
	root := t.TempDir()
	src = filepath.Join(root, "dotfiles", "git", ".gitconfig")
	home = filepath.Join(root, "home")
	mustWrite(t, src, "[user]\n")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	return src, home
}

func mustWrite(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func assertLinkedTo(t *testing.T, link, want string) {
	t.Helper()
	got, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("%s is not a symlink: %v", link, err)
	}
	if got != want {
		t.Fatalf("%s -> %s, want %s", link, got, want)
	}
}

func TestLinkCreatesSymlinkAndParents(t *testing.T) {
	src, home := setup(t)
	target := filepath.Join(home, ".config", "git", "config")

	r := Link("git", src, target, Options{})
	if r.Action != Created || r.Err != nil {
		t.Fatalf("got %v err=%v, want created", r.Action, r.Err)
	}
	assertLinkedTo(t, target, src)
	if got := readFile(t, target); got != "[user]\n" {
		t.Fatalf("content through link = %q", got)
	}
}

func TestLinkIsIdempotent(t *testing.T) {
	src, home := setup(t)
	target := filepath.Join(home, ".gitconfig")
	Link("git", src, target, Options{})

	if r := Link("git", src, target, Options{}); r.Action != AlreadyLinked {
		t.Fatalf("second link: got %v, want already linked", r.Action)
	}
}

func TestLinkRecognizesRelativeSymlink(t *testing.T) {
	src, home := setup(t)
	target := filepath.Join(home, ".gitconfig")
	rel, err := filepath.Rel(home, src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(rel, target); err != nil {
		t.Fatal(err)
	}
	if r := Link("git", src, target, Options{}); r.Action != AlreadyLinked {
		t.Fatalf("got %v, want already linked", r.Action)
	}
}

func TestLinkConflictWithoutForceLeavesFileAlone(t *testing.T) {
	src, home := setup(t)
	target := filepath.Join(home, ".gitconfig")
	mustWrite(t, target, "local")

	r := Link("git", src, target, Options{})
	if r.Action != Conflict {
		t.Fatalf("got %v, want conflict", r.Action)
	}
	if r.Detail != "existing file" {
		t.Fatalf("detail = %q", r.Detail)
	}
	if got := readFile(t, target); got != "local" {
		t.Fatalf("target modified: %q", got)
	}
}

func TestLinkConflictWithForeignSymlink(t *testing.T) {
	src, home := setup(t)
	target := filepath.Join(home, ".gitconfig")
	other := filepath.Join(home, "other")
	mustWrite(t, other, "x")
	if err := os.Symlink(other, target); err != nil {
		t.Fatal(err)
	}
	r := Link("git", src, target, Options{})
	if r.Action != Conflict || !strings.Contains(r.Detail, other) {
		t.Fatalf("got %v %q, want conflict mentioning %s", r.Action, r.Detail, other)
	}
}

func TestLinkForceBacksUpAndReplaces(t *testing.T) {
	src, home := setup(t)
	target := filepath.Join(home, ".gitconfig")
	mustWrite(t, target, "local")
	now := time.Date(2026, 12, 27, 10, 30, 0, 0, time.Local)

	r := Link("git", src, target, Options{Force: true, Now: func() time.Time { return now }})
	if r.Action != Replaced || r.Err != nil {
		t.Fatalf("got %v err=%v, want replaced", r.Action, r.Err)
	}
	wantBackup := target + BackupSuffix + "20261227-103000"
	if r.BackupPath != wantBackup {
		t.Fatalf("backup path = %s, want %s", r.BackupPath, wantBackup)
	}
	if got := readFile(t, wantBackup); got != "local" {
		t.Fatalf("backup content = %q", got)
	}
	assertLinkedTo(t, target, src)

	// A second conflict in the same second must not overwrite the first backup.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, target, "local2")
	r = Link("git", src, target, Options{Force: true, Now: func() time.Time { return now }})
	if r.BackupPath == wantBackup {
		t.Fatal("second backup reused the first backup's name")
	}
	if got := readFile(t, wantBackup); got != "local" {
		t.Fatalf("first backup overwritten: %q", got)
	}
}

func TestLinkForceReplacesDirectory(t *testing.T) {
	src, home := setup(t)
	target := filepath.Join(home, "zed")
	mustWrite(t, filepath.Join(target, "settings.json"), "{}")

	r := Link("zed", src, target, Options{Force: true})
	if r.Action != Replaced || r.Err != nil {
		t.Fatalf("got %v err=%v", r.Action, r.Err)
	}
	if got := readFile(t, filepath.Join(r.BackupPath, "settings.json")); got != "{}" {
		t.Fatalf("backed-up dir content = %q", got)
	}
}

func TestLinkDryRunChangesNothing(t *testing.T) {
	src, home := setup(t)
	fresh := filepath.Join(home, "a", ".gitconfig")
	conflict := filepath.Join(home, ".gitconfig")
	mustWrite(t, conflict, "local")

	if r := Link("a", src, fresh, Options{DryRun: true}); r.Action != Created || !r.DryRun {
		t.Fatalf("got %+v", r)
	}
	if _, err := os.Lstat(filepath.Dir(fresh)); !os.IsNotExist(err) {
		t.Fatal("dry run created the parent directory")
	}
	if r := Link("b", src, conflict, Options{DryRun: true, Force: true}); r.Action != Replaced {
		t.Fatalf("got %v, want replaced", r.Action)
	}
	if got := readFile(t, conflict); got != "local" {
		t.Fatal("dry run modified conflicting file")
	}
	entries, _ := os.ReadDir(home)
	if len(entries) != 1 {
		t.Fatalf("dry run left extra files in home: %v", entries)
	}
}

func TestLinkMissingSourceFails(t *testing.T) {
	_, home := setup(t)
	target := filepath.Join(home, ".gitconfig")
	r := Link("git", filepath.Join(home, "nope"), target, Options{})
	if r.Action != Failed || !errors.Is(r.Err, ErrSourceMissing) {
		t.Fatalf("got %v err=%v, want failed", r.Action, r.Err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("dangling link created")
	}
}

func TestUnlinkRemovesOnlyOurSymlink(t *testing.T) {
	src, home := setup(t)
	target := filepath.Join(home, ".gitconfig")
	Link("git", src, target, Options{})

	if r := Unlink("git", src, target, Options{DryRun: true}); r.Action != Removed {
		t.Fatalf("dry run: got %v", r.Action)
	}
	assertLinkedTo(t, target, src)

	if r := Unlink("git", src, target, Options{}); r.Action != Removed || r.Err != nil {
		t.Fatalf("got %v err=%v, want removed", r.Action, r.Err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("link still exists")
	}
	if got := readFile(t, src); got != "[user]\n" {
		t.Fatal("source was modified")
	}
	if r := Unlink("git", src, target, Options{}); r.Action != NotLinked {
		t.Fatalf("second unlink: got %v, want not linked", r.Action)
	}
}

func TestUnlinkLeavesForeignTargets(t *testing.T) {
	src, home := setup(t)

	file := filepath.Join(home, "file")
	mustWrite(t, file, "keep")
	if r := Unlink("x", src, file, Options{}); r.Action != Conflict {
		t.Fatalf("regular file: got %v, want conflict", r.Action)
	}
	if got := readFile(t, file); got != "keep" {
		t.Fatal("regular file touched")
	}

	link := filepath.Join(home, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if r := Unlink("x", src, link, Options{}); r.Action != Conflict {
		t.Fatalf("foreign symlink: got %v, want conflict", r.Action)
	}
	assertLinkedTo(t, link, file)
}

func TestInspect(t *testing.T) {
	src, home := setup(t)
	linked := filepath.Join(home, "linked")
	Link("x", src, linked, Options{})
	file := filepath.Join(home, "file")
	mustWrite(t, file, "")
	dir := filepath.Join(home, "dir")
	os.MkdirAll(dir, 0o755)

	tests := []struct {
		name, source, target string
		want                 State
	}{
		{"linked", src, linked, Linked},
		{"unlinked", src, filepath.Join(home, "missing"), Unlinked},
		{"file conflict", src, file, Conflicting},
		{"dir conflict", src, dir, Conflicting},
		{"source missing", filepath.Join(home, "gone"), linked, SourceMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := Inspect(tt.source, tt.target)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAdoptMovesAndLinks(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "home", ".config", "zed", "settings.json")
	source := filepath.Join(root, "dotfiles", "zed", "settings.json")
	mustWrite(t, target, `{"theme":"dark"}`)

	if err := Adopt(target, source); err != nil {
		t.Fatal(err)
	}
	assertLinkedTo(t, target, source)
	if got := readFile(t, source); got != `{"theme":"dark"}` {
		t.Fatalf("source content = %q", got)
	}
}

func TestAdoptRefusals(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "settings.json")
	source := filepath.Join(root, "dotfiles", "settings.json")

	if err := Adopt(target, source); err == nil {
		t.Fatal("adopting a missing file should fail")
	}

	mustWrite(t, target, "mine")
	mustWrite(t, source, "theirs")
	if err := Adopt(target, source); err == nil {
		t.Fatal("adopting onto an existing source should fail")
	}
	if readFile(t, target) != "mine" || readFile(t, source) != "theirs" {
		t.Fatal("files changed after refused adopt")
	}

	link := filepath.Join(root, "link")
	os.Symlink(target, link)
	if err := Adopt(link, filepath.Join(root, "dotfiles", "link")); err == nil {
		t.Fatal("adopting a symlink should fail")
	}
}

func TestLinkAllResolvesConfigPaths(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	t.Setenv("HOME", home)
	dotfiles := filepath.Join(root, "dotfiles")
	mustWrite(t, filepath.Join(dotfiles, "git", ".gitconfig"), "")

	cfg := &config.Config{
		DotfilesDir: dotfiles,
		Links: []config.Link{
			{Name: "git", Source: "git/.gitconfig", Target: "~/.gitconfig"},
			{Name: "rel", Source: "git/.gitconfig", Target: ".config/git/config"},
			{Name: "missing", Source: "nope", Target: "~/nope"},
		},
	}
	results := LinkAll(cfg, cfg.Links, Options{})
	want := []Action{Created, Created, Failed}
	for i, r := range results {
		if r.Action != want[i] {
			t.Errorf("%s: got %v, want %v (err=%v)", r.Name, r.Action, want[i], r.Err)
		}
	}
	assertLinkedTo(t, filepath.Join(home, ".gitconfig"), filepath.Join(dotfiles, "git", ".gitconfig"))
	assertLinkedTo(t, filepath.Join(home, ".config", "git", "config"), filepath.Join(dotfiles, "git", ".gitconfig"))

	statuses := StatusAll(cfg, cfg.Links)
	if statuses[0].State != Linked || statuses[2].State != SourceMissing {
		t.Fatalf("statuses = %+v", statuses)
	}
}
