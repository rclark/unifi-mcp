package cmd

import (
	"github.com/spf13/cobra"
)

func newKeychainCmd(o *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "keychain",
		Short: "Store the Network API key in the macOS login keychain",
		Long: `Stores the UniFi Network API key as a generic password (service
"unifi-mcp", account "network-api-key"). Only this binary can read it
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

// keychainArgs takes no arguments, but still accepts the old "network"
// argument so earlier instructions keep working.
var (
	keychainArgs      = cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs)
	keychainValidArgs = []string{"network"}
)
