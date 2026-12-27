package cmd

import (
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/humbertovl/dotctl/internal/linker"
	"github.com/humbertovl/dotctl/internal/ui"
)

func newLinkCmd(a *app) *cobra.Command {
	var opts linker.Options
	cmd := &cobra.Command{
		Use:   "link [name...]",
		Short: "Create symlinks for configured entries (all by default)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, err := a.load()
			if err != nil {
				return err
			}
			links, err := cfg.FindLinks(args)
			if err != nil {
				return err
			}
			results := linker.LinkAll(cfg, links, opts)
			err = a.reportLinks("Linking"+dryRunTag(opts.DryRun), results, linker.Failed, linker.Conflict)
			if err != nil && !opts.Force && hasAction(results, linker.Conflict) {
				err = fmt.Errorf("%w; rerun with --force to back up conflicting files and link anyway", err)
			}
			return err
		},
	}
	cmd.Flags().BoolVarP(&opts.DryRun, "dry-run", "n", false, "show what would change without touching anything")
	cmd.Flags().BoolVarP(&opts.Force, "force", "f", false, "move conflicting files aside ("+linker.BackupSuffix+"<time>) and link")
	return cmd
}

func newUnlinkCmd(a *app) *cobra.Command {
	var opts linker.Options
	cmd := &cobra.Command{
		Use:   "unlink [name...]",
		Short: "Remove symlinks created by dotctl (all by default); real files are never touched",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, err := a.load()
			if err != nil {
				return err
			}
			links, err := cfg.FindLinks(args)
			if err != nil {
				return err
			}
			return a.reportLinks("Unlinking"+dryRunTag(opts.DryRun), linker.UnlinkAll(cfg, links, opts), linker.Failed)
		},
	}
	cmd.Flags().BoolVarP(&opts.DryRun, "dry-run", "n", false, "show what would change without touching anything")
	return cmd
}

// reportLinks prints results and returns an error if any has one of the
// failing actions.
func (a *app) reportLinks(title string, results []linker.Result, failing ...linker.Action) error {
	if len(results) == 0 {
		a.out.Printf("No links configured.\n")
		return nil
	}
	a.out.Heading(title)
	problems := 0
	for _, r := range results {
		sym, msg := describeLink(r)
		a.out.Row(sym, r.Name, ui.Path(r.Target), msg)
		if slices.Contains(failing, r.Action) {
			problems++
		}
	}
	a.out.Flush()
	if problems > 0 {
		return fmt.Errorf("%d of %d link(s) need attention", problems, len(results))
	}
	return nil
}

func describeLink(r linker.Result) (ui.Symbol, string) {
	would := func(done, planned string) string {
		if r.DryRun {
			return planned
		}
		return done
	}
	switch r.Action {
	case linker.Created:
		return ui.OK, would("linked → ", "would link → ") + ui.Path(r.Source)
	case linker.AlreadyLinked:
		return ui.Info, "already linked"
	case linker.Replaced:
		return ui.Warn, would("replaced ", "would replace ") + r.Detail + ", old copy at " + ui.Path(r.BackupPath)
	case linker.Conflict:
		return ui.Warn, "conflict: " + r.Detail
	case linker.Removed:
		return ui.OK, would("removed", "would remove")
	case linker.NotLinked:
		return ui.Info, "not linked"
	default:
		if errors.Is(r.Err, linker.ErrSourceMissing) {
			return ui.Fail, "source missing: " + ui.Path(r.Source)
		}
		return ui.Fail, fmt.Sprint(r.Err)
	}
}

func hasAction(results []linker.Result, act linker.Action) bool {
	return slices.ContainsFunc(results, func(r linker.Result) bool { return r.Action == act })
}
