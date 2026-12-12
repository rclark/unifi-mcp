package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rclark/unifi-mcp/internal/keychain"
)

func newKeychainDeleteCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:       "delete",
		Short:     "Remove the stored key",
		Args:      keychainArgs,
		ValidArgs: keychainValidArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := keychain.Delete(o.service, keychainAccount); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Deleted the API key from the keychain.")
			return nil
		},
	}
}
