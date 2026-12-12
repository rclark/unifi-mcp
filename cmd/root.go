// Package cmd defines the unifi-mcp command line. Each file holds one
// cobra.Command; the work itself lives in the internal packages.
package cmd

import (
	"context"
	"errors"
	"log"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/rclark/unifi-mcp/internal/config"
	"github.com/rclark/unifi-mcp/internal/server"
)

var version = "0.7.0"

// options are shared by every command.
type options struct {
	configPath string
	service    string
}

// Execute runs the command line.
func Execute(ctx context.Context) error {
	return NewRootCmd().ExecuteContext(ctx)
}

// NewRootCmd builds the command tree. With no subcommand it serves MCP over
// stdio, which is how MCP clients run it.
func NewRootCmd() *cobra.Command {
	o := &options{service: os.Getenv("UNIFI_KEYCHAIN_SERVICE")}
	if o.service == "" {
		o.service = defaultKeychainService
	}
	defaultPath, _ := config.Path(os.Getenv)

	root := &cobra.Command{
		Use:   "unifi-mcp",
		Short: "MCP server for the UniFi Network API on your console",
		Long: `unifi-mcp is an MCP server for UniFi. Run it with no command to serve MCP
over stdio; MCP clients do this for you.

First time? Run "unifi-mcp setup". Settings are read from the settings file
(see --config); any UNIFI_<SETTING> environment variable overrides it, e.g.
UNIFI_HOST or UNIFI_ALLOW_WRITES. The API key comes from the macOS keychain,
or from UNIFI_API_KEY.`,
		Version:      version,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			if o.configPath == "" {
				return errors.New("couldn't find a settings directory; pass --config")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serve(cmd.Context(), o)
		},
	}
	root.PersistentFlags().StringVar(&o.configPath, "config", defaultPath, "settings file (or set UNIFI_CONFIG)")
	root.AddCommand(newSetupCmd(o), newConfigCmd(o), newKeychainCmd(o))
	return root
}

func serve(ctx context.Context, o *options) error {
	// stdout carries the MCP protocol; all logging goes to stderr.
	log.SetOutput(os.Stderr)
	log.SetFlags(0)
	log.SetPrefix("unifi-mcp: ")

	f, err := readSettings(o.configPath)
	if err != nil {
		return err
	}
	if err := applyEnv(&f, os.Getenv); err != nil {
		return err
	}
	key, err := apiKey(o.service, os.Getenv)
	if err != nil {
		return err
	}
	client, err := newClient(f, key)
	if err != nil {
		return err
	}
	protect, err := newProtectClient(f, key)
	if err != nil {
		return err
	}
	s, err := server.New(client, protect, server.Options{
		DefaultSite: f.Site,
		AllowWrites: f.AllowWrites,
		Version:     version,
	})
	if err != nil {
		return err
	}
	if err := s.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}
