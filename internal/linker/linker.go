// Package linker creates, inspects and removes the symlinks described in the
// config. Functions never print: they return results for a UI layer (plain
// terminal output today, a TUI later) to render.
package linker

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/humbertovl/dotctl/internal/config"
	"github.com/humbertovl/dotctl/internal/paths"
)

// ErrSourceMissing is returned (wrapped) when a link's real file is gone.
var ErrSourceMissing = errors.New("source does not exist")

// Action is what happened (or would happen, in a dry run) to one link.
type Action int

const (
	Created       Action = iota // symlink created
	AlreadyLinked               // symlink already pointed at the source
	Replaced                    // conflicting target moved aside, then linked
	Conflict                    // target exists and is not ours; left alone
	Removed                     // our symlink was removed
	NotLinked                   // nothing to remove
	Failed                      // see Result.Err
)

func (a Action) String() string {
	return [...]string{"created", "already linked", "replaced", "conflict", "removed", "not linked", "failed"}[a]
}

// Result describes the outcome for one link.
type Result struct {
	Name   string
	Source string
	Target string
	Action Action
	DryRun bool
	Detail string
	// BackupPath is where a conflicting target was moved (Replaced only).
	BackupPath string
	Err        error
}

// Options tune Link and Unlink.
type Options struct {
	DryRun bool // report what would happen without touching the filesystem
	Force  bool // move conflicting targets aside instead of skipping them
	// Now stamps backup file names; defaults to time.Now.
	Now func() time.Time
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// State is the current condition of a link on disk.
type State int

const (
	Linked        State = iota // target is a symlink to source
	Unlinked                   // target does not exist
	Conflicting                // target exists but is something else
	SourceMissing              // the real file is gone
)

func (s State) String() string {
	return [...]string{"linked", "not linked", "conflict", "source missing"}[s]
}

// Status is the inspected state of one configured link.
type Status struct {
	Name   string
	Source string
	Target string
	State  State
	Detail string
	Err    error
}

// BackupSuffix is inserted between a replaced file's name and its timestamp.
const BackupSuffix = ".dotctl-bak-"

// Inspect reports the state of target relative to source.
func Inspect(source, target string) (State, string, error) {
	if _, err := os.Lstat(source); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return SourceMissing, "source does not exist", nil
		}
		return 0, "", err
	}
	fi, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return Unlinked, "", nil
	}
	if err != nil {
		return 0, "", err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		ok, dest, err := pointsTo(target, source)
		if err != nil {
			return 0, "", err
		}
		if ok {
			return Linked, "", nil
		}
		return Conflicting, "symlink to " + paths.Contract(dest), nil
	}
	if fi.IsDir() {
		return Conflicting, "existing directory", nil
	}
	return Conflicting, "existing file", nil
}

// Link makes target a symlink to source.
func Link(name, source, target string, opts Options) Result {
	r := Result{Name: name, Source: source, Target: target, DryRun: opts.DryRun}
	state, detail, err := Inspect(source, target)
	if err != nil {
		return r.fail(err)
	}

	switch state {
	case SourceMissing:
		return r.fail(fmt.Errorf("%w: %s", ErrSourceMissing, source))
	case Linked:
		r.Action = AlreadyLinked
	case Unlinked:
		r.Action = Created
		if !opts.DryRun {
			if err := createLink(source, target); err != nil {
				return r.fail(err)
			}
		}
	case Conflicting:
		if !opts.Force {
			r.Action = Conflict
			r.Detail = detail
			return r
		}
		backup := backupPath(target, opts.now())
		r.Action = Replaced
		r.Detail = detail
		r.BackupPath = backup
		if !opts.DryRun {
			if err := os.Rename(target, backup); err != nil {
				return r.fail(fmt.Errorf("move existing target aside: %w", err))
			}
			if err := createLink(source, target); err != nil {
				// Put the original back so a failed run loses nothing.
				if rerr := os.Rename(backup, target); rerr != nil {
					err = errors.Join(err, fmt.Errorf("restore %s: %w", backup, rerr))
				}
				return r.fail(err)
			}
		}
	}
	return r
}

// Unlink removes target if, and only if, it is a symlink to source.
func Unlink(name, source, target string, opts Options) Result {
	r := Result{Name: name, Source: source, Target: target, DryRun: opts.DryRun}
	fi, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		r.Action = NotLinked
		return r
	}
	if err != nil {
		return r.fail(err)
	}
	if fi.Mode()&fs.ModeSymlink == 0 {
		r.Action = Conflict
		r.Detail = "not a symlink; left untouched"
		return r
	}
	ok, dest, err := pointsTo(target, source)
	if err != nil {
		return r.fail(err)
	}
	if !ok {
		r.Action = Conflict
		r.Detail = "symlink to " + paths.Contract(dest) + "; left untouched"
		return r
	}
	r.Action = Removed
	if !opts.DryRun {
		if err := os.Remove(target); err != nil {
			return r.fail(err)
		}
	}
	return r
}

// Adopt moves an existing, unmanaged file or directory at target to source and
// replaces it with a symlink to its new location. It is the "start tracking
// this config" operation.
func Adopt(target, source string) error {
	fi, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is already a symlink", target)
	}
	if _, err := os.Lstat(source); err == nil {
		return fmt.Errorf("%s already exists in the dotfiles directory", source)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		return err
	}
	if err := os.Rename(target, source); err != nil {
		return fmt.Errorf("move %s into dotfiles: %w", target, err)
	}
	if err := os.Symlink(source, target); err != nil {
		if rerr := os.Rename(source, target); rerr != nil {
			err = errors.Join(err, fmt.Errorf("restore %s: %w", target, rerr))
		}
		return err
	}
	return nil
}

// LinkAll links every given entry from cfg.
func LinkAll(cfg *config.Config, links []config.Link, opts Options) []Result {
	return each(cfg, links, opts, Link)
}

// UnlinkAll unlinks every given entry from cfg.
func UnlinkAll(cfg *config.Config, links []config.Link, opts Options) []Result {
	return each(cfg, links, opts, Unlink)
}

// StatusAll inspects every given entry from cfg.
func StatusAll(cfg *config.Config, links []config.Link) []Status {
	out := make([]Status, 0, len(links))
	for _, l := range links {
		s := Status{Name: l.Name}
		var err error
		if s.Source, s.Target, err = resolve(cfg, l); err == nil {
			s.State, s.Detail, err = Inspect(s.Source, s.Target)
		}
		s.Err = err
		out = append(out, s)
	}
	return out
}

func each(cfg *config.Config, links []config.Link, opts Options,
	fn func(name, source, target string, opts Options) Result) []Result {
	out := make([]Result, 0, len(links))
	for _, l := range links {
		src, dst, err := resolve(cfg, l)
		if err != nil {
			out = append(out, Result{Name: l.Name, Action: Failed, DryRun: opts.DryRun, Err: err})
			continue
		}
		out = append(out, fn(l.Name, src, dst, opts))
	}
	return out
}

func resolve(cfg *config.Config, l config.Link) (string, string, error) {
	src, err := cfg.SourcePath(l)
	if err != nil {
		return "", "", err
	}
	dst, err := cfg.TargetPath(l)
	if err != nil {
		return "", "", err
	}
	return src, dst, nil
}

func (r Result) fail(err error) Result {
	r.Action = Failed
	r.Err = err
	return r
}

func createLink(source, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.Symlink(source, target)
}

// pointsTo reports whether the symlink at link resolves to source, and returns
// the raw link destination.
func pointsTo(link, source string) (bool, string, error) {
	dest, err := os.Readlink(link)
	if err != nil {
		return false, "", err
	}
	abs := dest
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(filepath.Dir(link), dest)
	}
	if filepath.Clean(abs) == filepath.Clean(source) {
		return true, dest, nil
	}
	// Same file through a different spelling (e.g. /var vs /private/var).
	a, errA := os.Stat(link)
	b, errB := os.Stat(source)
	return errA == nil && errB == nil && os.SameFile(a, b), dest, nil
}

func backupPath(target string, now time.Time) string {
	base := target + BackupSuffix + now.Format("20060102-150405")
	p := base
	for i := 1; ; i++ {
		if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
			return p
		}
		p = fmt.Sprintf("%s-%d", base, i)
	}
}
