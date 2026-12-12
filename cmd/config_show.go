package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/rclark/unifi-mcp/internal/config"
	"github.com/rclark/unifi-mcp/internal/keychain"
)

func newConfigShowCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show each setting and where it comes from",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return showSettings(cmd, o)
		},
	}
}

// showSettings prints every setting with its source (file, env override or
// default) and where the API key would come from, without revealing it.
func showSettings(cmd *cobra.Command, o *options) error {
	f, err := readSettings(o.configPath)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Settings file: %s\n\n", o.configPath)

	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, s := range config.Settings {
		value, source := f.Get(s.Name), "file"
		if v := strings.TrimSpace(os.Getenv(s.Env)); v != "" {
			value, source = v, "env "+s.Env
		} else if value == "" {
			value, source = s.Default, "default"
			if value == "" {
				value, source = "-", ""
			}
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\n", s.Name, value, source)
	}
	tw.Flush()

	fmt.Fprintf(out, "\nAPI key: %s\n", keySource(o.service))
	return nil
}

func keySource(service string) string {
	if os.Getenv("UNIFI_API_KEY") != "" {
		return "env UNIFI_API_KEY"
	}
	_, err := keychain.Get(service, keychainAccount)
	switch {
	case err == nil:
		return "keychain"
	case errors.Is(err, keychain.ErrNotFound):
		return "not set"
	case errors.Is(err, keychain.ErrUnsupported):
		return "not set (no keychain support in this build)"
	default:
		return err.Error()
	}
}
