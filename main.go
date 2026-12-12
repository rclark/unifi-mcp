// Command unifi-mcp is an MCP server (stdio) for the UniFi Network
// Integration API on a local UniFi console.
//
// Run with no command to start the server. The command line is defined in
// package cmd; see `unifi-mcp --help`.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/rclark/unifi-mcp/cmd"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := cmd.Execute(ctx)
	stop()
	if err != nil {
		os.Exit(1)
	}
}
