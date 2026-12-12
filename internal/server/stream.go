package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rclark/unifi-mcp/internal/unifi"
)

const (
	maxWatchSeconds  = 60
	maxWatchMessages = 200
)

// watch listens on a WebSocket operation and returns the messages it collected.
func watch(ctx context.Context, client *unifi.Client, path string, query url.Values, args map[string]any) (*mcp.CallToolResult, error) {
	seconds, err := intArg(args, "seconds", 10, 1, maxWatchSeconds)
	if err != nil {
		return nil, err
	}
	limit, err := intArg(args, "max_messages", 50, 1, maxWatchMessages)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()

	messages := []any{}
	err = client.Subscribe(ctx, path, query, func(data []byte) bool {
		if json.Valid(data) {
			messages = append(messages, json.RawMessage(data))
		} else {
			messages = append(messages, string(data))
		}
		return len(messages) < limit
	})
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(map[string]any{"count": len(messages), "seconds": seconds, "messages": messages})
	if err != nil {
		return nil, err
	}
	return textResult(string(out)), nil
}

// intArg reads an optional integer argument within [lo, hi].
func intArg(args map[string]any, name string, def, lo, hi int) (int, error) {
	s, err := scalar(args[name])
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%s must be an integer from %d to %d", name, lo, hi)
	}
	return n, nil
}
