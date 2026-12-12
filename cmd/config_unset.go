package cmd

import (
	"github.com/spf13/cobra"

	"github.com/rclark/unifi-mcp/internal/config"
)

func newConfigUnsetCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:   "unset <name>",
		Short: "Remove a setting",
		Args:  cobra.ExactArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return config.Names(), cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeSetting(cmd, o, args[0], "")
		},
	}
}
