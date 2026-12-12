// Command unifi-mcp is a stdio MCP server for the UniFi Network and Protect
// Integration APIs on a local UniFi console. It starts the server when run with
// no command.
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
