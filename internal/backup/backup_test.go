package backup

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/humbertovl/dotctl/internal/config"
)

func mustWrite(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readArchive returns archive entry names mapped to their content
// ("<dir>" for directories, "-> target" for symlinks).
func readArchive(t *testing.T, p string) map[string]string {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]string{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			out[hdr.Name] = "<dir>"
		case tar.TypeSymlink:
			out[hdr.Name] = "-> " + hdr.Linkname
		default:
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			out[hdr.Name] = string(b)
		}
	}
}

func fixedNow(s string) func() time.Time {
	t, err := time.ParseInLocation(timeLayout, s, time.Local)
	if err != nil {
		panic(err)
	}
	return func() time.Time { return t }
}

// sampleTree builds:
//
//	notes/a.txt, notes/sub/b.md, notes/.DS_Store,
//	notes/node_modules/x.js, notes/cache/tmp, notes/link -> a.txt
func sampleTree(t *testing.T) (src, dest string) {
	t.Helper()
	root := t.TempDir()
	src = filepath.Join(root, "notes")
	mustWrite(t, filepath.Join(src, "a.txt"), "alpha")
	mustWrite(t, filepath.Join(src, "sub", "b.md"), "beta")
	mustWrite(t, filepath.Join(src, ".DS_Store"), "junk")
	mustWrite(t, filepath.Join(src, "node_modules", "x.js"), "junk")
	mustWrite(t, filepath.Join(src, "cache", "tmp"), "junk")
	if err := os.Symlink("a.txt", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	return src, filepath.Join(root, "backups")
}

func TestRunWritesArchiveWithExcludes(t *testing.T) {
	src, dest := sampleTree(t)
	job := Job{Name: "notes", Source: src, Destination: dest,
		Exclude: []string{".DS_Store", "node_modules", "cache/*"}}

	r := Run(job, Options{Now: fixedNow("20261227-120000")})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	wantPath := filepath.Join(dest, "notes", "notes-20261227-120000.tar.gz")
	if r.Archive != wantPath {
		t.Fatalf("archive = %s, want %s", r.Archive, wantPath)
	}
	if r.Files != 2 || r.Bytes != int64(len("alpha")+len("beta")) {
		t.Fatalf("files=%d bytes=%d", r.Files, r.Bytes)
	}

	got := readArchive(t, r.Archive)
	want := map[string]string{
		"notes/":         "<dir>",
		"notes/a.txt":    "alpha",
		"notes/sub/":     "<dir>",
		"notes/sub/b.md": "beta",
		"notes/link":     "-> a.txt",
		"notes/cache/":   "<dir>", // the dir itself is kept; only its contents match cache/*
	}
	if len(got) != len(want) {
		t.Fatalf("archive entries = %v\nwant %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}

	// No temp files left behind.
	entries, _ := os.ReadDir(filepath.Join(dest, "notes"))
	if len(entries) != 1 {
		t.Fatalf("destination contains %d files, want 1", len(entries))
	}
}

func TestRunSingleFile(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, ".zshrc")
	mustWrite(t, src, "export X=1")

	r := Run(Job{Name: "zsh", Source: src, Destination: filepath.Join(root, "b")}, Options{})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	got := readArchive(t, r.Archive)
	if len(got) != 1 || got[".zshrc"] != "export X=1" {
		t.Fatalf("archive = %v", got)
	}
}

func TestRunFollowsSymlinkedRoot(t *testing.T) {
	src, dest := sampleTree(t)
	alias := filepath.Join(filepath.Dir(src), "my-notes")
	if err := os.Symlink(src, alias); err != nil {
		t.Fatal(err)
	}
	r := Run(Job{Name: "n", Source: alias, Destination: dest, Exclude: []string{"*"}}, Options{})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	got := readArchive(t, r.Archive)
	if got["my-notes/"] != "<dir>" {
		t.Fatalf("root not followed or misnamed: %v", got)
	}
}

func TestRunDryRunWritesNothing(t *testing.T) {
	src, dest := sampleTree(t)
	r := Run(Job{Name: "notes", Source: src, Destination: dest}, Options{DryRun: true})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if r.Files != 5 {
		t.Fatalf("counted %d files, want 5", r.Files)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("dry run created the destination")
	}
}

func TestRunRejectsDestinationInsideSource(t *testing.T) {
	src, _ := sampleTree(t)
	r := Run(Job{Name: "notes", Source: src, Destination: filepath.Join(src, "backups")}, Options{})
	if r.Err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(filepath.Join(src, "backups")); !os.IsNotExist(err) {
		t.Fatal("destination was created inside source")
	}
}

func TestRunMissingSource(t *testing.T) {
	root := t.TempDir()
	r := Run(Job{Name: "x", Source: filepath.Join(root, "nope"), Destination: root}, Options{})
	if r.Err == nil {
		t.Fatal("expected error")
	}
}

func TestRunPrunesOldArchives(t *testing.T) {
	src, dest := sampleTree(t)
	dir := filepath.Join(dest, "notes")
	for _, ts := range []string{"20261201-000000", "20261215-000000", "20261220-000000"} {
		mustWrite(t, filepath.Join(dir, "notes-"+ts+".tar.gz"), "old")
	}
	// Files that don't match the naming scheme must survive.
	mustWrite(t, filepath.Join(dir, "notes-manual.tar.gz"), "keep")
	mustWrite(t, filepath.Join(dir, "README"), "keep")

	r := Run(Job{Name: "notes", Source: src, Destination: dest, Keep: 2},
		Options{Now: fixedNow("20261227-120000")})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if len(r.Pruned) != 2 {
		t.Fatalf("pruned %v, want 2", r.Pruned)
	}

	archives, err := List(dest, "notes")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range archives {
		names = append(names, filepath.Base(a.Path))
	}
	want := []string{"notes-20261220-000000.tar.gz", "notes-20261227-120000.tar.gz"}
	if len(names) != 2 || names[0] != want[0] || names[1] != want[1] {
		t.Fatalf("remaining = %v, want %v", names, want)
	}
	for _, f := range []string{"notes-manual.tar.gz", "README"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s was removed", f)
		}
	}
}

func TestPruneKeepZeroKeepsAll(t *testing.T) {
	dest := t.TempDir()
	for _, ts := range []string{"20261201-000000", "20261202-000000"} {
		mustWrite(t, filepath.Join(dest, "n", "n-"+ts+".tar.gz"), "")
	}
	removed, err := Prune(dest, "n", 0)
	if err != nil || len(removed) != 0 {
		t.Fatalf("removed=%v err=%v", removed, err)
	}
}

func TestListDoesNotMixEntriesWithSharedPrefix(t *testing.T) {
	dest := t.TempDir()
	mustWrite(t, filepath.Join(dest, "notes", "notes-old-20261201-000000.tar.gz"), "")
	mustWrite(t, filepath.Join(dest, "notes", "notes-20261201-000000.tar.gz"), "")
	archives, err := List(dest, "notes")
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != 1 {
		t.Fatalf("got %d archives, want 1", len(archives))
	}
}

func TestListMissingDir(t *testing.T) {
	archives, err := List(t.TempDir(), "never")
	if err != nil || archives != nil {
		t.Fatalf("archives=%v err=%v", archives, err)
	}
}

func TestJobsResolvesPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := &config.Config{Backup: config.Backup{
		Destination: "~/Backups",
		Keep:        3,
		Entries:     []config.BackupEntry{{Name: "docs", Path: "Documents"}},
	}}
	jobs, err := Jobs(cfg, cfg.Backup.Entries)
	if err != nil {
		t.Fatal(err)
	}
	j := jobs[0]
	if j.Source != filepath.Join(home, "Documents") || j.Destination != filepath.Join(home, "Backups") || j.Keep != 3 {
		t.Fatalf("job = %+v", j)
	}
}
