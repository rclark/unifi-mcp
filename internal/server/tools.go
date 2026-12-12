package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rclark/unifi-mcp/internal/unifi"
)

// inlineBodyLimit is the JSON size in bytes of the largest body schema a tool definition includes.
const inlineBodyLimit = 4096

const schemaToolName = "unifi_get_request_schema"

// toolDef is a tool made from one catalog entry. It holds no client.
type toolDef struct {
	app   string
	entry entry
	op    *operation
	tool  *mcp.Tool
	write bool
	args  map[string]param
	body  map[string]any
	input *jsonschema.Resolved
}

// apps lists every application API in registration order.
var apps = []app{networkApp, protectApp}

// specs maps each app name to its parsed spec and tool definitions.
var specs = sync.OnceValues(func() (map[string]*appTools, error) {
	out := map[string]*appTools{}
	for _, a := range apps {
		s, err := a.load()
		if err != nil {
			return nil, err
		}
		defs, err := buildTools(a, s)
		if err != nil {
			return nil, err
		}
		out[a.name] = &appTools{app: a, spec: s, defs: defs}
	}
	return out, nil
})

type appTools struct {
	app  app
	spec *spec
	defs []*toolDef
}

// buildTools turns an app's catalog into tool definitions.
func buildTools(a app, s *spec) ([]*toolDef, error) {
	lists := map[string]string{}
	for _, e := range a.entries {
		if method, path, _ := strings.Cut(e.op, " "); method == http.MethodGet && !e.stream {
			lists[path] = e.name
		}
	}
	var defs []*toolDef
	for _, e := range a.entries {
		op, ok := s.Operations[e.op]
		if !ok {
			return nil, fmt.Errorf("%s: catalog entry %s is not in the %s spec", e.name, e.op, s.Version)
		}
		d, err := buildTool(a, e, op, lists)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.name, err)
		}
		defs = append(defs, d)
	}
	return defs, nil
}

func buildTool(a app, e entry, op *operation, lists map[string]string) (*toolDef, error) {
	d := &toolDef{app: a.name, entry: e, op: op, args: map[string]param{}}
	d.write = op.Method != http.MethodGet

	props := map[string]any{}
	var required []string
	filterable := filterableProperties(op.Description)
	for _, p := range op.Params {
		name := argName(p.Name)
		d.args[name] = p
		schema := maps.Clone(p.Schema)
		if schema == nil {
			schema = map[string]any{}
		}
		switch {
		case name == "site":
			schema = map[string]any{"type": "string", "description": siteDescription}
		case p.Description != "":
			schema["description"] = p.Description
		case p.In == "path" && lists[strings.TrimSuffix(op.Path, "/{"+p.Name+"}")] != "":
			schema["description"] = "The id field from " + lists[strings.TrimSuffix(op.Path, "/{"+p.Name+"}")] + "."
		case name == "filter":
			schema["description"] = filterDescription(filterable)
		case name == "offset":
			schema["description"] = "Number of items to skip."
		case name == "limit":
			schema["description"] = "Maximum number of items to return."
		}
		props[name] = schema
		if name != "site" && (p.In == "path" || p.Required) {
			required = append(required, name)
		}
	}

	desc := e.desc
	if desc == "" {
		desc = describe(op)
	}
	if op.Body != nil && op.BodyType == "application/json" {
		body, err := applyPreset(op.Body, e.preset)
		if err != nil {
			return nil, err
		}
		if e.preset == nil || len(asMap(body["properties"])) > 0 || body["oneOf"] != nil {
			d.body = body
			size, _ := json.Marshal(body)
			if len(size) <= inlineBodyLimit {
				props["body"] = body
			} else {
				props["body"] = map[string]any{"type": "object", "description": "Request body. Call " + schemaToolName + " for its JSON Schema."}
				desc += "\n\nThe body's JSON Schema is too large to list here. Call " + schemaToolName + " with tool \"" + e.name + "\" before calling this tool."
			}
			if op.BodyRequired && (e.preset == nil || len(asSlice(body["required"])) > 0) {
				required = append(required, "body")
			}
		}
	} else if e.preset != nil {
		return nil, errors.New("preset given for an operation without a JSON body")
	}
	if e.stream {
		d.write = false
		props["seconds"] = map[string]any{"type": "integer", "minimum": 1, "maximum": maxWatchSeconds, "description": "How long to listen. Defaults to 10."}
		props["max_messages"] = map[string]any{"type": "integer", "minimum": 1, "maximum": maxWatchMessages, "description": "Stop after this many messages. Defaults to 50."}
		desc += "\n\nListens for up to `seconds` and returns the messages received as a JSON array."
	}

	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	ann := e.ann
	if ann == nil {
		ann = defaultAnnotations(op.Method, e.stream)
	}
	ann = &mcp.ToolAnnotations{Title: op.Summary, ReadOnlyHint: ann.ReadOnlyHint, DestructiveHint: ann.DestructiveHint, IdempotentHint: ann.IdempotentHint, OpenWorldHint: ann.OpenWorldHint}
	d.tool = &mcp.Tool{Name: e.name, Description: desc, InputSchema: schema, Annotations: ann}
	var err error
	if d.input, err = resolveInput(schema, d.body); err != nil {
		return nil, err
	}
	return d, nil
}

// resolveInput compiles the input schema with the full body schema.
func resolveInput(schema, body map[string]any) (*jsonschema.Resolved, error) {
	full := maps.Clone(schema)
	if body != nil {
		props := maps.Clone(asMap(schema["properties"]))
		props["body"] = body
		full["properties"] = props
	}
	raw, err := json.Marshal(full)
	if err != nil {
		return nil, err
	}
	var js jsonschema.Schema
	if err := json.Unmarshal(raw, &js); err != nil {
		return nil, fmt.Errorf("input schema: %w", err)
	}
	resolved, err := js.Resolve(nil)
	if err != nil {
		return nil, fmt.Errorf("input schema: %w", err)
	}
	return resolved, nil
}

const siteDescription = "Site ID, internal reference (e.g. \"default\") or name. Optional when there is one site or a default site is configured."

func defaultAnnotations(method string, stream bool) *mcp.ToolAnnotations {
	switch {
	case method == http.MethodGet || stream:
		return readOnly
	case method == http.MethodPost:
		return additive
	default:
		return destructive
	}
}

// applyPreset removes preset fields from a body schema. A oneOf schema narrows
// to the variant the preset selects.
func applyPreset(body map[string]any, preset map[string]any) (map[string]any, error) {
	if len(preset) == 0 {
		return body, nil
	}
	if variants, ok := body["oneOf"].([]any); ok {
		var match map[string]any
		for _, v := range variants {
			if selects(asMap(v), preset) {
				match = asMap(v)
				break
			}
		}
		if match == nil {
			return nil, fmt.Errorf("preset %v matches no body variant", preset)
		}
		body = match
	}
	out := maps.Clone(body)
	props := maps.Clone(asMap(body["properties"]))
	var req []any
	for _, r := range asSlice(body["required"]) {
		if _, fixed := preset[fmt.Sprint(r)]; !fixed {
			req = append(req, r)
		}
	}
	for k := range preset {
		if _, ok := props[k]; !ok {
			return nil, fmt.Errorf("preset field %q is not in the body schema", k)
		}
		delete(props, k)
	}
	out["properties"] = props
	if len(req) > 0 {
		out["required"] = req
	} else {
		delete(out, "required")
	}
	return out, nil
}

// selects reports whether a variant's const or enum properties accept every preset value.
func selects(variant, preset map[string]any) bool {
	props := asMap(variant["properties"])
	for k, want := range preset {
		p := asMap(props[k])
		if c, ok := p["const"]; ok && c == want {
			continue
		}
		if slices.Contains(asSlice(p["enum"]), want) {
			continue
		}
		return false
	}
	return true
}

var (
	detailsRE    = regexp.MustCompile(`(?s)<details>.*?</details>`)
	filterRowRE  = regexp.MustCompile("(?m)^\\|`([^`]+)`\\|")
	htmlTagRE    = regexp.MustCompile(`<[^>]+>`)
	blankLinesRE = regexp.MustCompile(`\n{3,}`)
)

// describe builds a tool description from the operation's summary and description.
func describe(op *operation) string {
	text := detailsRE.ReplaceAllString(op.Description, "")
	text = htmlTagRE.ReplaceAllString(text, "")
	text = strings.TrimSpace(blankLinesRE.ReplaceAllString(text, "\n\n"))
	summary := strings.TrimSuffix(strings.TrimSpace(op.Summary), ".")
	switch {
	case text == "" || strings.EqualFold(strings.TrimSuffix(text, "."), summary):
		return summary + "."
	case summary == "":
		return text
	default:
		return summary + ".\n\n" + text
	}
}

// filterableProperties lists the property names in an operation's "Filterable properties" table.
func filterableProperties(description string) []string {
	var names []string
	for _, block := range detailsRE.FindAllString(description, -1) {
		if !strings.Contains(block, "Filterable properties") {
			continue
		}
		for _, m := range filterRowRE.FindAllStringSubmatch(block, -1) {
			names = append(names, m[1])
		}
	}
	return names
}

func filterDescription(props []string) string {
	d := "Filter expression, for example name.eq('Office') or name.like('Office*')."
	if len(props) > 0 {
		d += " Filterable properties: " + strings.Join(props, ", ") + "."
	}
	return d
}

// argName maps a spec parameter name to a snake_case tool argument. siteId becomes site.
func argName(name string) string {
	if name == "siteId" {
		return "site"
	}
	var b strings.Builder
	runes := []rune(name)
	for i, r := range runes {
		if unicode.IsUpper(r) {
			prevLower := i > 0 && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1]))
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1]) && i > 0 && unicode.IsUpper(runes[i-1])
			if prevLower || nextLower {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// runtime holds the clients that tool handlers call.
type runtime struct {
	clients map[string]*unifi.Client
	sites   *siteResolver
}

func (rt *runtime) handler(d *toolDef) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		res, err := rt.call(ctx, d, req.Params.Arguments)
		if err != nil {
			res = &mcp.CallToolResult{}
			res.SetError(err)
		}
		return res, nil
	}
}

func (rt *runtime) call(ctx context.Context, d *toolDef, raw json.RawMessage) (*mcp.CallToolResult, error) {
	args, err := decodeArgs(raw)
	if err != nil {
		return nil, err
	}
	if err := d.validate(raw); err != nil {
		return nil, err
	}
	path, err := rt.path(ctx, d, args)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, p := range d.args {
		if p.In == "query" {
			if err := addQuery(query, p.Name, args[name]); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	client := rt.clients[d.app]
	if d.entry.stream {
		return watch(ctx, client, path, query, args)
	}
	body, err := d.requestBody(args)
	if err != nil {
		return nil, err
	}
	resp, err := client.Fetch(ctx, d.op.Method, path, query, body)
	if err != nil {
		return nil, err
	}
	return render(resp), nil
}

// validate checks the arguments against the tool's input schema.
func (d *toolDef) validate(raw json.RawMessage) error {
	var args any = map[string]any{}
	if t := bytes.TrimSpace(raw); len(t) > 0 && string(t) != "null" {
		if err := json.Unmarshal(t, &args); err != nil {
			return fmt.Errorf("arguments must be a JSON object: %w", err)
		}
	}
	if err := d.input.Validate(args); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

// path fills the operation's path template from the arguments.
func (rt *runtime) path(ctx context.Context, d *toolDef, args map[string]any) (string, error) {
	segs := strings.Split(d.op.Path, "/")
	for i, seg := range segs {
		name, ok := strings.CutPrefix(seg, "{")
		if !ok {
			continue
		}
		name = strings.TrimSuffix(name, "}")
		arg := argName(name)
		value, err := scalar(args[arg])
		if err != nil {
			return "", fmt.Errorf("%s: %w", arg, err)
		}
		if arg == "site" {
			if value, err = rt.sites.resolveSite(ctx, value); err != nil {
				return "", err
			}
		} else if value == "" {
			return "", fmt.Errorf("%s is required", arg)
		}
		segs[i] = unifi.Seg(value)
	}
	return strings.Join(segs, "/"), nil
}

// requestBody merges the body argument with the entry's preset.
func (d *toolDef) requestBody(args map[string]any) (any, error) {
	v, given := args["body"]
	if v == nil {
		given = false
	}
	if d.entry.preset == nil {
		if !given && d.body != nil && d.op.BodyRequired {
			return nil, errors.New("body is required")
		}
		return v, nil
	}
	body := map[string]any{}
	if given {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, errors.New("body must be a JSON object")
		}
		body = maps.Clone(m)
	}
	maps.Copy(body, d.entry.preset)
	return body, nil
}

func decodeArgs(raw json.RawMessage) (map[string]any, error) {
	args := map[string]any{}
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return args, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&args); err != nil {
		return nil, fmt.Errorf("arguments must be a JSON object: %w", err)
	}
	return args, nil
}

// scalar formats a string, number or boolean argument. A missing argument is "".
func scalar(v any) (string, error) {
	switch v := v.(type) {
	case nil:
		return "", nil
	case string:
		return strings.TrimSpace(v), nil
	case json.Number:
		return v.String(), nil
	case bool:
		return strconv.FormatBool(v), nil
	default:
		return "", fmt.Errorf("must be a string, number or boolean, got %T", v)
	}
}

// addQuery adds an argument to the query. Arrays become repeated parameters.
func addQuery(q url.Values, name string, v any) error {
	if list, ok := v.([]any); ok {
		for _, item := range list {
			s, err := scalar(item)
			if err != nil {
				return err
			}
			q.Add(name, s)
		}
		return nil
	}
	s, err := scalar(v)
	if err != nil {
		return err
	}
	if s != "" {
		q.Set(name, s)
	}
	return nil
}

// render turns an API response into tool content. Images become image content.
func render(resp *unifi.Response) *mcp.CallToolResult {
	if len(resp.Body) == 0 {
		return textResult(`{"ok":true}`)
	}
	if mediaType, _, err := mime.ParseMediaType(resp.ContentType); err == nil && strings.HasPrefix(mediaType, "image/") {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: resp.Body, MIMEType: mediaType}}}
	}
	return textResult(string(resp.Body))
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

type schemaInput struct {
	Tool string `json:"tool" jsonschema:"Name of a write tool that takes a body."`
}

// addSchemaTool registers the tool that returns a write tool's full body schema.
func addSchemaTool(s *mcp.Server, defs map[string]*toolDef) {
	addTool(s, &mcp.Tool{
		Name:        schemaToolName,
		Description: "Get the JSON Schema of a write tool's body argument. Call it before using a tool whose description says its body schema is too large to list.",
		Annotations: readOnly,
	}, func(_ context.Context, in schemaInput) (json.RawMessage, error) {
		d, ok := defs[strings.TrimSpace(in.Tool)]
		if !ok || d.body == nil {
			return nil, fmt.Errorf("%q is not a write tool that takes a body", in.Tool)
		}
		return json.Marshal(d.body)
	})
}
