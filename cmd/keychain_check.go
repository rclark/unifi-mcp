package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rclark/unifi-mcp/internal/keychain"
)

func newKeychainCheckCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:       "check",
		Short:     "Confirm this binary can read the key (approve any prompt)",
		Args:      keychainArgs,
		ValidArgs: keychainValidArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if _, err := keychain.Get(o.service, keychainAccount); err != nil {
				if errors.Is(err, keychain.ErrNotFound) {
					return fmt.Errorf("no API key stored (service %q, account %q); run: unifi-mcp keychain set", o.service, keychainAccount)
				}
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "OK: this binary can read the API key.")
			return nil
		},
	}
}
