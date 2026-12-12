// Package server exposes the UniFi Network and Protect Integration APIs as MCP
// tools generated from each API's OpenAPI spec.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rclark/unifi-mcp/internal/unifi"
)

// Options control which tools the server exposes and how they behave.
type Options struct {
	// Tool calls that omit "site" use DefaultSite. DefaultSite may be a site
	// ID, an internal reference such as "default" or a display name.
	DefaultSite string
	// AllowWrites registers the tools that change settings or take actions.
	AllowWrites bool
	// Version is reported to MCP clients.
	Version string
}

// New builds an MCP server for the Network API client network and the Protect
// API client protect. A nil protect leaves out the Protect tools.
func New(network, protect *unifi.Client, opts Options) (*mcp.Server, error) {
	if network == nil {
		return nil, errors.New("server: a Network API client is required")
	}
	built, err := specs()
	if err != nil {
		return nil, err
	}
	rt := &runtime{
		clients: map[string]*unifi.Client{networkApp.name: network},
		sites:   &siteResolver{c: network, defaultSite: opts.DefaultSite},
	}
	if protect != nil {
		rt.clients[protectApp.name] = protect
	}

	s := mcp.NewServer(&mcp.Implementation{
		Name:    "unifi-mcp",
		Title:   "UniFi",
		Version: opts.Version,
	}, &mcp.ServerOptions{Instructions: instructions(rt, built, opts.AllowWrites)})

	writeDefs := map[string]*toolDef{}
	for _, a := range apps {
		if rt.clients[a.name] == nil {
			continue
		}
		for _, d := range built[a.name].defs {
			if d.write && !opts.AllowWrites {
				continue
			}
			if d.write {
				writeDefs[d.tool.Name] = d
			}
			t := *d.tool
			s.AddTool(&t, rt.handler(d))
		}
	}
	if opts.AllowWrites {
		addSchemaTool(s, writeDefs)
	}
	return s, nil
}

func instructions(rt *runtime, built map[string]*appTools, writes bool) string {
	var b strings.Builder
	var apis []string
	for _, a := range apps {
		if rt.clients[a.name] != nil {
			apis = append(apis, fmt.Sprintf("%s API %s", a.title, built[a.name].spec.Version))
		}
	}
	fmt.Fprintf(&b, "Tools for the %s on the user's UniFi console. Responses are the raw JSON returned by the API.\n", strings.Join(apis, " and the "))
	b.WriteString("- Tools that take \"site\" accept a site ID, internal reference (e.g. \"default\") or name. " +
		"Omit it to use the default site.\n" +
		"- List tools page with offset/limit. Check totalCount. " +
		"filter takes expressions such as name.eq('Office') or access.type.eq('GUEST').\n")
	if rt.clients[protectApp.name] != nil {
		b.WriteString("- UniFi Protect tools start with unifi_protect_. Watch tools listen to live events for a few seconds.\n")
	}
	if writes {
		b.WriteString("- Write tools are enabled. Confirm with the user before any change, restart, alarm or siren action. " +
			"When a tool's body schema is too large to list, call " + schemaToolName + " first. " +
			"To update an object, get it, change the fields, then send the whole object.\n")
	} else {
		b.WriteString("- Server is read-only (write tools are disabled).\n")
	}
	return b.String()
}

// addTool registers a tool whose handler returns raw JSON. The tool passes the
// JSON to the client as text content.
func addTool[In any](s *mcp.Server, t *mcp.Tool, fn func(context.Context, In) (json.RawMessage, error)) {
	mcp.AddTool(s, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		raw, err := fn(ctx, in)
		if err != nil {
			return nil, nil, err
		}
		text := string(raw)
		if text == "" {
			text = `{"ok":true}`
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	})
}

var (
	readOnly    = &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(true)}
	additive    = &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(true)}
	idempotent  = &mcp.ToolAnnotations{DestructiveHint: ptr(false), IdempotentHint: true, OpenWorldHint: ptr(true)}
	destructive = &mcp.ToolAnnotations{DestructiveHint: ptr(true), OpenWorldHint: ptr(true)}
)

func ptr[T any](v T) *T { return &v }
