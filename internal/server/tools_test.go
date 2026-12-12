package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'}

// serveEvents sends three Protect event messages over a WebSocket.
func serveEvents(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	for i := range 3 {
		msg := fmt.Sprintf(`{"type":"add","item":{"id":"e%d","query":%q}}`, i, r.URL.RawQuery)
		if conn.Write(r.Context(), websocket.MessageText, []byte(msg)) != nil {
			return
		}
	}
	conn.Read(r.Context())
}

func protectCfg(f *fakeUniFi, writes bool) testSetup {
	cfg := localCfg(f)
	cfg.protect = true
	cfg.AllowWrites = writes
	return cfg
}

func TestGeneratedNetworkTools(t *testing.T) {
	f := newFake(t)
	cs := connect(t, protectCfg(f, true))
	base := "/proxy/network/integration/v1/sites/" + siteA

	if out, isErr := call(t, cs, "unifi_list_acl_rules", map[string]any{"site": "default", "filter": "enabled.eq(true)", "limit": 5}); isErr {
		t.Fatal(out)
	}
	got := f.last()
	q, _ := url.ParseQuery(got.Query)
	if got.Method != "GET" || got.Path != base+"/acl-rules" || q.Get("filter") != "enabled.eq(true)" || q.Get("limit") != "5" {
		t.Errorf("list = %+v", got)
	}

	call(t, cs, "unifi_update_acl_rule_ordering", map[string]any{"site": siteA, "body": map[string]any{"orderedAclRuleIds": []string{siteB}}})
	if got := f.last(); got.Method != "PUT" || got.Path != base+"/acl-rules/ordering" || got.Body["orderedAclRuleIds"] == nil {
		t.Errorf("ordering = %+v", got)
	}

	call(t, cs, "unifi_patch_firewall_policy", map[string]any{"site": siteA, "firewall_policy_id": "p1", "body": map[string]any{"loggingEnabled": true}})
	if got := f.last(); got.Method != "PATCH" || got.Path != base+"/firewall/policies/p1" || got.Body["loggingEnabled"] != true {
		t.Errorf("patch = %+v", got)
	}

	out, isErr := call(t, cs, "unifi_delete_dns_policy", map[string]any{"site": siteA, "dns_policy_id": "d1"})
	if isErr || out != `{"ok":true}` || f.last().Path != base+"/dns/policies/d1" {
		t.Errorf("delete = %s %+v", out, f.last())
	}
}

func TestInvalidArgumentsNeverReachTheConsole(t *testing.T) {
	f := newFake(t)
	cs := connect(t, protectCfg(f, true))
	n := f.count()
	for name, args := range map[string]map[string]any{
		"unifi_get_device":               {"site": siteA, "device_id": "d1", "extra": 1},
		"unifi_patch_firewall_policy":    {"site": siteA, "firewall_policy_id": "p1"},
		"unifi_update_acl_rule_ordering": {"site": siteA, "body": map[string]any{}},
		"unifi_protect_update_light":     {"id": "l1", "body": map[string]any{"bogus": true}},
		"unifi_protect_watch_events":     {"seconds": 0},
	} {
		if out, isErr := call(t, cs, name, args); !isErr {
			t.Errorf("%s accepted %v: %s", name, args, out)
		}
	}
	if f.count() != n {
		t.Errorf("%d invalid calls reached the console", f.count()-n)
	}
}

func TestProtectTools(t *testing.T) {
	f := newFake(t)
	cs := connect(t, protectCfg(f, true))

	call(t, cs, "unifi_protect_play_siren", map[string]any{"id": "s1"})
	if got := f.last(); got.Method != "POST" || got.Path != "/proxy/protect/integration/v1/sirens/s1/play" || got.Key != "local-key" {
		t.Errorf("siren = %+v", got)
	}

	call(t, cs, "unifi_protect_update_light", map[string]any{"id": "l1", "body": map[string]any{"isLightForceEnabled": true}})
	if got := f.last(); got.Method != "PATCH" || got.Path != "/proxy/protect/integration/v1/lights/l1" || got.Body["isLightForceEnabled"] != true {
		t.Errorf("light = %+v", got)
	}

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "unifi_protect_get_camera_snapshot", Arguments: map[string]any{"id": "c1", "high_quality": "true"}})
	if err != nil || res.IsError || len(res.Content) != 1 {
		t.Fatalf("snapshot = %+v %v", res, err)
	}
	img, ok := res.Content[0].(*mcp.ImageContent)
	if !ok || img.MIMEType != "image/jpeg" || string(img.Data) != string(jpeg) {
		t.Errorf("snapshot content = %#v", res.Content[0])
	}
	if got := f.last(); got.Path != "/proxy/protect/integration/v1/cameras/c1/snapshot" || got.Query != "highQuality=true" {
		t.Errorf("snapshot request = %+v", got)
	}
}

func TestProtectWatch(t *testing.T) {
	f := newFake(t)
	cs := connect(t, protectCfg(f, false))
	out, isErr := call(t, cs, "unifi_protect_watch_updates", map[string]any{"model_keys": "camera,event", "seconds": 5, "max_messages": 2})
	if isErr {
		t.Fatal(out)
	}
	var res struct {
		Count    int               `json:"count"`
		Messages []json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if res.Count != 2 || len(res.Messages) != 2 || !strings.Contains(string(res.Messages[0]), "modelKeys=camera%2Cevent") {
		t.Errorf("watch = %s", out)
	}
	if got := f.last(); got.Path != "/proxy/protect/integration/v1/subscribe/updates" || got.Key != "local-key" {
		t.Errorf("subscribe request = %+v", got)
	}
}

func TestToolSetsFollowSettings(t *testing.T) {
	names := toolNames(t, connect(t, localCfg(newFake(t))))
	if slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "unifi_protect_") }) {
		t.Error("Protect tools registered with protect off")
	}

	names = toolNames(t, connect(t, protectCfg(newFake(t), false)))
	for _, want := range []string{"unifi_protect_list_cameras", "unifi_protect_get_camera_snapshot", "unifi_protect_watch_events", "unifi_list_firewall_policies"} {
		if !slices.Contains(names, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, deny := range []string{"unifi_protect_update_camera", "unifi_protect_play_siren", "unifi_update_wifi_broadcast", schemaToolName} {
		if slices.Contains(names, deny) {
			t.Errorf("write tool %s registered read-only", deny)
		}
	}
}

func TestRequestSchemaLookup(t *testing.T) {
	cs := connect(t, protectCfg(newFake(t), true))
	out, isErr := call(t, cs, schemaToolName, map[string]any{"tool": "unifi_update_wifi_broadcast"})
	if isErr {
		t.Fatal(out)
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(out), &schema); err != nil || (schema["oneOf"] == nil && schema["properties"] == nil) {
		t.Errorf("schema = %.200s", out)
	}
	if out, isErr := call(t, cs, schemaToolName, map[string]any{"tool": "unifi_list_devices"}); !isErr {
		t.Errorf("read tool returned a schema: %s", out)
	}
}
