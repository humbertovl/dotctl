package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/humbertovl/dotctl/internal/config"
	"github.com/humbertovl/dotctl/internal/ui"
)

func newInitCmd(a *app) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write a starter config file",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := a.configPath()
			if err != nil {
				return err
			}
			if _, err := os.Stat(p); err == nil && !force {
				return fmt.Errorf("%s already exists (use --force to overwrite)", p)
			}
			if err := config.Save(p, config.Sample()); err != nil {
				return err
			}
			a.out.Printf("Wrote %s\nEdit it to describe your links and backups, then run `dotctl status`.\n", ui.Path(p))
			return nil
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "overwrite an existing config")
	return cmd
}
