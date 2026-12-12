package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rclark/unifi-mcp/internal/config"
)

func newConfigSetCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:               "set <name> <value>",
		Short:             "Change a setting",
		Long:              "Change a setting in the settings file. Names: " + strings.Join(config.Names(), ", ") + ".",
		Example:           "  unifi-mcp config set host 10.0.20.1\n  unifi-mcp config set allow_writes true",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeSetting,
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(args[1]) == "" {
				return errors.New("value is empty; use `unifi-mcp config unset " + args[0] + "` to remove it")
			}
			return changeSetting(cmd, o, args[0], args[1])
		},
	}
}

// changeSetting updates one setting in the file. An empty value clears the
// setting.
func changeSetting(cmd *cobra.Command, o *options, name, value string) error {
	f, err := readSettings(o.configPath)
	if err != nil {
		return err
	}
	if err := f.Set(name, value); err != nil {
		return err
	}
	if err := saveSettings(o.configPath, f); err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if v := f.Get(name); v == "" {
		fmt.Fprintf(out, "Removed %s.\n", name)
	} else {
		fmt.Fprintf(out, "Set %s = %s\n", name, v)
	}
	if s, _ := config.Find(name); os.Getenv(s.Env) != "" {
		fmt.Fprintf(out, "Note: %s is set in this environment and overrides the file here.\n", s.Env)
	}
	return nil
}

// completeSetting completes setting names, then true/false for booleans.
func completeSetting(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	switch len(args) {
	case 0:
		return config.Names(), cobra.ShellCompDirectiveNoFileComp
	case 1:
		if s, err := config.Find(args[0]); err == nil && s.Bool {
			return []string{"true", "false"}, cobra.ShellCompDirectiveNoFileComp
		}
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}
