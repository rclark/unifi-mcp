package server

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestCatalogCoversEverySpecOperation(t *testing.T) {
	built, err := specs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range apps {
		named := map[string]bool{}
		for _, e := range a.entries {
			named[e.op] = true
		}
		for key := range built[a.name].spec.Operations {
			_, excluded := a.excluded[key]
			if named[key] == excluded {
				t.Errorf("%s: %s must be in the catalog or excluded, not both or neither", a.name, key)
			}
		}
		for key := range a.excluded {
			if _, ok := built[a.name].spec.Operations[key]; !ok {
				t.Errorf("%s: excluded %s is not in the spec", a.name, key)
			}
		}
	}
}

var toolNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func TestToolDefinitions(t *testing.T) {
	built, err := specs()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{schemaToolName: true}
	for _, a := range apps {
		prefix := "unifi_"
		if a.name == protectApp.name {
			prefix = "unifi_protect_"
		}
		for _, d := range built[a.name].defs {
			name := d.tool.Name
			if seen[name] {
				t.Errorf("duplicate tool %s", name)
			}
			seen[name] = true
			if !toolNameRE.MatchString(name) || !strings.HasPrefix(name, prefix) {
				t.Errorf("bad tool name %s", name)
			}
			if a.name == networkApp.name && strings.HasPrefix(name, "unifi_protect_") {
				t.Errorf("network tool %s uses the protect prefix", name)
			}
			schema := d.tool.InputSchema.(map[string]any)
			if schema["type"] != "object" {
				t.Errorf("%s: input schema type %v", name, schema["type"])
			}
			raw, _ := json.Marshal(schema)
			if strings.Contains(string(raw), `"$ref"`) {
				t.Errorf("%s: input schema has an unresolved $ref", name)
			}
			if d.tool.Description == "" {
				t.Errorf("%s: no description", name)
			}
			if d.body != nil {
				full, _ := json.Marshal(d.body)
				if strings.Contains(string(full), `"$ref"`) || strings.Contains(string(full), `"discriminator"`) {
					t.Errorf("%s: body schema is not plain JSON Schema", name)
				}
			}
		}
	}
}

func TestPresetsSelectOneVariant(t *testing.T) {
	built, err := specs()
	if err != nil {
		t.Fatal(err)
	}
	defs := map[string]*toolDef{}
	for _, d := range built[networkApp.name].defs {
		defs[d.tool.Name] = d
	}
	if d := defs["unifi_restart_device"]; d.body != nil {
		t.Errorf("restart takes a body: %v", d.body)
	}
	auth := defs["unifi_authorize_guest"]
	props := asMap(auth.body["properties"])
	if _, ok := props["action"]; ok {
		t.Error("authorize body still lists action")
	}
	if _, ok := props["timeLimitMinutes"]; !ok {
		t.Errorf("authorize body lost its limits: %v", props)
	}
	schema := auth.tool.InputSchema.(map[string]any)
	if slices.Contains(asSlice(schema["required"]), any("body")) {
		t.Error("authorize requires a body")
	}
}

func TestSpecConversion(t *testing.T) {
	built, err := specs()
	if err != nil {
		t.Fatal(err)
	}
	op := built[networkApp.name].spec.Operations["POST /v1/sites/{siteId}/clients/{clientId}/actions"]
	variants := asSlice(op.Body["oneOf"])
	if len(variants) != 2 {
		t.Fatalf("client action variants = %d, want 2", len(variants))
	}
	var actions []any
	for _, v := range variants {
		actions = append(actions, asMap(asMap(asMap(v)["properties"])["action"])["const"])
	}
	slices.SortFunc(actions, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	if !slices.Equal(actions, []any{"AUTHORIZE_GUEST_ACCESS", "UNAUTHORIZE_GUEST_ACCESS"}) {
		t.Errorf("actions = %v", actions)
	}

	if got := argName("sourceFirewallZoneId"); got != "source_firewall_zone_id" {
		t.Errorf("argName = %s", got)
	}
	if got := argName("mcLagDomainId"); got != "mc_lag_domain_id" {
		t.Errorf("argName = %s", got)
	}

	list := built[networkApp.name].spec.Operations["GET /v1/sites/{siteId}/acl-rules"]
	props := filterableProperties(list.Description)
	if !slices.Contains(props, "enabled") || strings.Contains(describe(list), "<details>") {
		t.Errorf("filterable = %v, description = %q", props, describe(list))
	}
}

func TestToolListSize(t *testing.T) {
	for _, tc := range []struct {
		writes bool
		limit  int
	}{{false, 70_000}, {true, 170_000}} {
		cfg := localCfg(newFake(t))
		cfg.protect = true
		cfg.AllowWrites = tc.writes
		cs := connect(t, cfg)
		res, err := cs.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(res.Tools)
		t.Logf("writes=%v: %d tools, %d bytes", tc.writes, len(res.Tools), len(raw))
		if len(raw) > tc.limit {
			t.Errorf("writes=%v: tools/list is %d bytes, over the %d budget", tc.writes, len(raw), tc.limit)
		}
	}
}
