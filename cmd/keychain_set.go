package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/rclark/unifi-mcp/internal/keychain"
)

func newKeychainSetCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:       "set",
		Short:     "Save the API key (prompts; input is hidden)",
		Args:      keychainArgs,
		ValidArgs: keychainValidArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			secret, err := readSecret("Paste the UniFi Network API key (input hidden): ")
			if err != nil {
				return err
			}
			if err := keychain.Set(o.service, keychainAccount, keychainLabel, secret); err != nil {
				return err
			}
			exe, _ := os.Executable()
			fmt.Fprintf(cmd.OutOrStdout(), "Saved to the login keychain (service %q, account %q).\n"+
				"Only %s can read it without a macOS prompt.\n"+
				"Leave UNIFI_API_KEY out of your MCP config; the server reads the key from the keychain.\n",
				o.service, keychainAccount, exe)
			return nil
		},
	}
}
