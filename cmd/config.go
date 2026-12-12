package cmd

import (
	"github.com/spf13/cobra"
)

func newConfigCmd(o *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show or change saved settings",
		Long:  "Show or change the settings file. With no subcommand, same as \"config show\".",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return showSettings(cmd, o)
		},
	}
	cmd.AddCommand(
		newConfigShowCmd(o),
		newConfigSetCmd(o),
		newConfigUnsetCmd(o),
		newConfigPathCmd(o),
	)
	return cmd
}
