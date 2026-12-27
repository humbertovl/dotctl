package cmd

import (
	"github.com/spf13/cobra"

	"github.com/humbertovl/dotctl/internal/backup"
	"github.com/humbertovl/dotctl/internal/linker"
	"github.com/humbertovl/dotctl/internal/ui"
)

func newStatusCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the state of every link and the latest backup of every entry",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, p, err := a.load()
			if err != nil {
				return err
			}
			a.out.Printf("Config: %s\n\n", ui.Path(p))

			a.out.Heading("Links")
			if len(cfg.Links) == 0 {
				a.out.Printf("  none configured\n")
			}
			for _, s := range linker.StatusAll(cfg, cfg.Links) {
				sym, msg := describeStatus(s)
				a.out.Row(sym, s.Name, ui.Path(s.Target), msg)
			}
			a.out.Flush()

			a.out.Printf("\n")
			a.out.Heading("Backups")
			jobs, err := backup.Jobs(cfg, cfg.Backup.Entries)
			if err != nil {
				return err
			}
			if len(jobs) == 0 {
				a.out.Printf("  none configured\n")
			}
			for _, j := range jobs {
				archives, err := backup.List(j.Destination, j.Name)
				switch {
				case err != nil:
					a.out.Row(ui.Fail, j.Name, ui.Path(j.Source), err.Error())
				case len(archives) == 0:
					a.out.Row(ui.Info, j.Name, ui.Path(j.Source), "never backed up")
				default:
					last := archives[len(archives)-1]
					a.out.Row(ui.OK, j.Name, ui.Path(j.Source),
						"last "+last.Time.Format("2006-01-02 15:04")+", "+plural(len(archives), "archive"))
				}
			}
			a.out.Flush()
			return nil
		},
	}
}

func describeStatus(s linker.Status) (ui.Symbol, string) {
	if s.Err != nil {
		return ui.Fail, s.Err.Error()
	}
	switch s.State {
	case linker.Linked:
		return ui.OK, "linked"
	case linker.Unlinked:
		return ui.Info, "not linked"
	case linker.Conflicting:
		return ui.Warn, "conflict: " + s.Detail
	default:
		return ui.Fail, "source missing: " + ui.Path(s.Source)
	}
}
