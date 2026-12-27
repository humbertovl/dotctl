package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/humbertovl/dotctl/internal/backup"
	"github.com/humbertovl/dotctl/internal/ui"
)

func newBackupCmd(a *app) *cobra.Command {
	var opts backup.Options
	cmd := &cobra.Command{
		Use:   "backup [name...]",
		Short: "Archive configured directories (all by default)",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, err := a.load()
			if err != nil {
				return err
			}
			entries, err := cfg.FindBackups(args)
			if err != nil {
				return err
			}
			jobs, err := backup.Jobs(cfg, entries)
			if err != nil {
				return err
			}
			if len(jobs) == 0 {
				a.out.Printf("No backup entries configured.\n")
				return nil
			}

			a.out.Heading("Backing up" + dryRunTag(opts.DryRun))
			failed := 0
			for _, j := range jobs {
				// Run one at a time so progress shows as each entry finishes.
				r := backup.Run(j, opts)
				if r.Err != nil {
					failed++
					a.out.Row(ui.Fail, r.Name, ui.Path(r.Source), r.Err.Error())
				} else {
					msg := fmt.Sprintf("%s, %s → %s", plural(r.Files, "file"), ui.Bytes(r.Bytes), ui.Path(r.Archive))
					if r.DryRun {
						msg = "would archive " + msg
					}
					if n := len(r.Pruned); n > 0 {
						msg += fmt.Sprintf(" (pruned %s)", plural(n, "old archive"))
					}
					a.out.Row(ui.OK, r.Name, ui.Path(r.Source), msg)
				}
				a.out.Flush()
			}
			if failed > 0 {
				return fmt.Errorf("%d of %d backup(s) failed", failed, len(jobs))
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&opts.DryRun, "dry-run", "n", false, "count what would be archived without writing anything")
	cmd.AddCommand(newBackupListCmd(a))
	return cmd
}

func newBackupListCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "list [name...]",
		Short: "List existing archives",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, err := a.load()
			if err != nil {
				return err
			}
			entries, err := cfg.FindBackups(args)
			if err != nil {
				return err
			}
			jobs, err := backup.Jobs(cfg, entries)
			if err != nil {
				return err
			}
			for _, j := range jobs {
				archives, err := backup.List(j.Destination, j.Name)
				if err != nil {
					return err
				}
				a.out.Heading(fmt.Sprintf("%s (%s)", j.Name, plural(len(archives), "archive")))
				for i := len(archives) - 1; i >= 0; i-- { // newest first
					ar := archives[i]
					a.out.Row(ui.Info, ar.Time.Format("2006-01-02 15:04:05"), ui.Bytes(ar.Size), ui.Path(ar.Path))
				}
				a.out.Flush()
			}
			return nil
		},
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
