package cmd

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/humbertovl/dotctl/internal/config"
	"github.com/humbertovl/dotctl/internal/linker"
	"github.com/humbertovl/dotctl/internal/paths"
	"github.com/humbertovl/dotctl/internal/ui"
)

func newAdoptCmd(a *app) *cobra.Command {
	var name, source string
	cmd := &cobra.Command{
		Use:   "adopt <path>",
		Short: "Move an existing config into dotfiles_dir, link it back and record it in the config",
		Example: `  dotctl adopt ~/.config/zed/settings.json --name zed
  dotctl adopt ~/.gitconfig --name git --source git/.gitconfig`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgFile, err := a.load()
			if err != nil {
				return err
			}
			if cfg.DotfilesDir == "" {
				return errors.New("dotfiles_dir is not set in the config")
			}
			target, err := paths.Expand(args[0])
			if err != nil {
				return err
			}
			if target, err = filepath.Abs(target); err != nil {
				return err
			}
			if source == "" {
				source = filepath.Join(name, filepath.Base(target))
			}

			l := config.Link{Name: name, Source: source, Target: paths.Contract(target)}
			cfg.Links = append(cfg.Links, l)
			if err := cfg.Validate(); err != nil { // e.g. duplicate name; check before moving files
				return err
			}
			src, err := cfg.SourcePath(l)
			if err != nil {
				return err
			}
			if err := linker.Adopt(target, src); err != nil {
				return err
			}
			if err := config.Save(cfgFile, cfg); err != nil {
				return fmt.Errorf("adopted %s but could not save the config (add the link by hand): %w", target, err)
			}
			a.out.Row(ui.OK, name, ui.Path(target), "→ "+ui.Path(src))
			a.out.Flush()
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name of the new link entry (required)")
	cmd.Flags().StringVar(&source, "source", "", "path inside dotfiles_dir (default <name>/<file name>)")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}
