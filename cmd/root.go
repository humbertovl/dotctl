// Package cmd wires the CLI. Commands stay thin: they load config, call the
// internal packages, and hand results to ui for rendering.
package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/spf13/cobra"

	"github.com/humbertovl/dotctl/internal/config"
	"github.com/humbertovl/dotctl/internal/paths"
	"github.com/humbertovl/dotctl/internal/ui"
)

type app struct {
	cfgPath string
	out     *ui.Printer
}

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	if err := NewRootCmd(os.Stdout).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

// NewRootCmd builds the command tree writing to out.
func NewRootCmd(out io.Writer) *cobra.Command {
	a := &app{out: ui.New(out)}
	root := &cobra.Command{
		Use:           "dotctl",
		Short:         "Manage dotfile symlinks and directory backups",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetOut(out)
	root.PersistentFlags().StringVarP(&a.cfgPath, "config", "c", "",
		"config file (default $"+config.EnvPath+" or ~/.config/dotctl/config.json)")
	root.AddCommand(
		newInitCmd(a),
		newLinkCmd(a),
		newUnlinkCmd(a),
		newStatusCmd(a),
		newAdoptCmd(a),
		newBackupCmd(a),
	)
	return root
}

func (a *app) configPath() (string, error) {
	if a.cfgPath != "" {
		return paths.FromHome(a.cfgPath)
	}
	return config.DefaultPath()
}

func (a *app) load() (*config.Config, string, error) {
	p, err := a.configPath()
	if err != nil {
		return nil, "", err
	}
	cfg, err := config.Load(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, p, fmt.Errorf("no config at %s (run `dotctl init` to create one)", p)
	}
	return cfg, p, err
}

func dryRunTag(dry bool) string {
	if dry {
		return " (dry run)"
	}
	return ""
}
