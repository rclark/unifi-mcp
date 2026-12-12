package cmd

import (
	"github.com/spf13/cobra"
)

func newKeychainCmd(o *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "keychain",
		Short: "Store the API key in the macOS login keychain",
		Long: `Stores the UniFi API key as a generic password (service
"unifi-mcp", account "api-key"). Only this binary can read it
without a macOS prompt. After rebuilding or reinstalling, run
"unifi-mcp keychain check" and click Always Allow.`,
	}
	cmd.AddCommand(
		newKeychainSetCmd(o),
		newKeychainCheckCmd(o),
		newKeychainDeleteCmd(o),
	)
	return cmd
}
