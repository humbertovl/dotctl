// Package backup archives configured files and directories into timestamped
// .tar.gz files and prunes old archives. Like linker, it returns results and
// never prints.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/humbertovl/dotctl/internal/config"
	"github.com/humbertovl/dotctl/internal/paths"
)

const (
	timeLayout = "20060102-150405"
	archiveExt = ".tar.gz"
)

// Job is one fully resolved backup to perform.
type Job struct {
	Name        string
	Source      string   // absolute path of the file or directory to archive
	Destination string   // root directory; archives go in Destination/Name/
	Exclude     []string // glob patterns, see config.BackupEntry
	Keep        int      // archives to keep after this run; 0 keeps all
}

// Options tune Run.
type Options struct {
	DryRun bool // walk and count, but write and delete nothing
	// Now stamps archive names; defaults to time.Now.
	Now func() time.Time
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// Result describes one finished (or simulated) backup.
type Result struct {
	Job
	Archive string   // path of the archive written (or that would be)
	Files   int      // regular files archived
	Bytes   int64    // uncompressed bytes of those files
	Pruned  []string // old archives removed
	DryRun  bool
	Err     error
}

// Archive is an existing backup on disk.
type Archive struct {
	Path string
	Time time.Time
	Size int64
}

// Run archives job.Source and prunes old archives.
func Run(job Job, opts Options) Result {
	r := Result{Job: job, DryRun: opts.DryRun}
	r.Err = r.run(opts)
	return r
}

func (r *Result) run(opts Options) error {
	// Follow a symlinked root (e.g. ~/notes -> cloud drive) but keep the
	// original base name inside the archive.
	root, err := filepath.EvalSymlinks(r.Source)
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	dir := filepath.Join(r.Destination, r.Name)
	if isWithin(root, resolvePartial(dir)) {
		return fmt.Errorf("destination %s is inside the source being backed up", dir)
	}
	prefix := filepath.Base(r.Source)
	r.Archive = filepath.Join(dir, fmt.Sprintf("%s-%s%s", r.Name, opts.now().Format(timeLayout), archiveExt))

	if opts.DryRun {
		return walk(root, prefix, r.Exclude, func(_, _ string, info fs.FileInfo) error {
			if info.Mode().IsRegular() {
				r.Files++
				r.Bytes += info.Size()
			}
			return nil
		})
	}

	if r.Files, r.Bytes, err = writeArchive(r.Archive, root, prefix, r.Exclude); err != nil {
		return err
	}
	r.Pruned, err = Prune(r.Destination, r.Name, r.Keep)
	return err
}

// List returns the archives of one entry, oldest first.
func List(destination, name string) ([]Archive, error) {
	dir := filepath.Join(destination, name)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Archive
	for _, e := range entries {
		t, ok := parseArchiveName(name, e.Name())
		if !ok || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, Archive{Path: filepath.Join(dir, e.Name()), Time: t, Size: info.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out, nil
}

// Prune deletes the oldest archives of one entry so that at most keep remain.
// keep <= 0 disables pruning.
func Prune(destination, name string, keep int) ([]string, error) {
	if keep <= 0 {
		return nil, nil
	}
	archives, err := List(destination, name)
	if err != nil || len(archives) <= keep {
		return nil, err
	}
	var removed []string
	for _, a := range archives[:len(archives)-keep] {
		if err := os.Remove(a.Path); err != nil {
			return removed, err
		}
		removed = append(removed, a.Path)
	}
	return removed, nil
}

// Jobs resolves config entries into jobs.
func Jobs(cfg *config.Config, entries []config.BackupEntry) ([]Job, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	dest, err := paths.FromHome(cfg.Backup.Destination)
	if err != nil {
		return nil, fmt.Errorf("backup.destination: %w", err)
	}
	jobs := make([]Job, 0, len(entries))
	for _, e := range entries {
		src, err := paths.FromHome(e.Path)
		if err != nil {
			return nil, fmt.Errorf("backup entry %q: %w", e.Name, err)
		}
		jobs = append(jobs, Job{Name: e.Name, Source: src, Destination: dest, Exclude: e.Exclude, Keep: cfg.Backup.Keep})
	}
	return jobs, nil
}

// RunAll runs every job in order.
func RunAll(jobs []Job, opts Options) []Result {
	out := make([]Result, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, Run(j, opts))
	}
	return out
}

func writeArchive(dst, root, prefix string, exclude []string) (files int, size int64, err error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, 0, err
	}
	// Write to a hidden temp file first so a failed run never leaves a
	// truncated archive that looks valid (or gets counted by Prune).
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".partial-*"+archiveExt)
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()

	gz := gzip.NewWriter(tmp)
	tw := tar.NewWriter(gz)
	err = walk(root, prefix, exclude, func(p, name string, info fs.FileInfo) error {
		var link string
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			link = l
		case info.IsDir(), info.Mode().IsRegular():
		default:
			return nil // sockets, devices, pipes
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = name
		if info.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		n, err := io.CopyN(tw, f, hdr.Size)
		if err != nil {
			return fmt.Errorf("archive %s: %w", p, err)
		}
		files++
		size += n
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	if err = tw.Close(); err != nil {
		return 0, 0, err
	}
	if err = gz.Close(); err != nil {
		return 0, 0, err
	}
	if err = tmp.Close(); err != nil {
		return 0, 0, err
	}
	if err = os.Rename(tmp.Name(), dst); err != nil {
		return 0, 0, err
	}
	return files, size, nil
}

// walk visits root and everything below it that is not excluded. name is the
// slash-separated path used inside the archive.
func walk(root, prefix string, exclude []string, fn func(p, name string, info fs.FileInfo) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		name := prefix
		if rel != "." {
			rel = filepath.ToSlash(rel)
			skip, err := excluded(rel, d.Name(), exclude)
			if err != nil {
				return err
			}
			if skip {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			name = path.Join(prefix, rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return fn(p, name, info)
	})
}

func excluded(rel, base string, patterns []string) (bool, error) {
	for _, pat := range patterns {
		for _, s := range []string{base, rel} {
			ok, err := path.Match(pat, s)
			if err != nil {
				return false, fmt.Errorf("exclude pattern %q: %w", pat, err)
			}
			if ok {
				return true, nil
			}
		}
	}
	return false, nil
}

func parseArchiveName(name, file string) (time.Time, bool) {
	rest, ok := strings.CutPrefix(file, name+"-")
	if !ok {
		return time.Time{}, false
	}
	rest, ok = strings.CutSuffix(rest, archiveExt)
	if !ok {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(timeLayout, rest, time.Local)
	return t, err == nil
}

// resolvePartial resolves symlinks in the longest existing prefix of p, so
// paths that don't exist yet can still be compared with resolved ones.
func resolvePartial(p string) string {
	p = filepath.Clean(p)
	var rest []string
	for cur := p; ; cur = filepath.Dir(cur) {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(append([]string{r}, rest...)...)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
	}
}

func isWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
