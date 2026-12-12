package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rclark/unifi-mcp/internal/unifi"
)

const (
	siteA = "88f7af54-98f8-306a-a1c7-c9349722b1f6"
	siteB = "11111111-2222-3333-4444-555555555555"
)

type recorded struct {
	Method, Path, Query, Key string
	Body                     map[string]any
}

// fakeUniFi serves enough of both APIs to exercise the tools.
type fakeUniFi struct {
	mu   sync.Mutex
	reqs []recorded
	srv  *httptest.Server
}

func newFake(t *testing.T) *fakeUniFi {
	f := &fakeUniFi{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := recorded{Method: r.Method, Path: r.URL.EscapedPath(), Query: r.URL.RawQuery, Key: r.Header.Get("X-API-Key")}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			json.Unmarshal(b, &rec.Body)
		}
		f.mu.Lock()
		f.reqs = append(f.reqs, rec)
		f.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(rec.Path, "/snapshot"):
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(jpeg)
		case strings.Contains(rec.Path, "/v1/subscribe/"):
			serveEvents(w, r)
		case strings.HasSuffix(rec.Path, "/integration/v1/sites") && r.Method == http.MethodGet:
			w.Write([]byte(`{"offset":0,"limit":200,"count":2,"totalCount":2,"data":[
				{"id":"` + siteA + `","internalReference":"default","name":"Default"},
				{"id":"` + siteB + `","internalReference":"cabin","name":"Cabin"}]}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.Write([]byte(`{"path":"` + rec.Path + `"}`))
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeUniFi) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

func (f *fakeUniFi) last() recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reqs[len(f.reqs)-1]
}

// testSetup is what the tests vary: the fake console and the server options.
type testSetup struct {
	f       *fakeUniFi
	protect bool
	Options
}

func connect(t *testing.T, cfg testSetup) *mcp.ClientSession {
	t.Helper()
	client, err := unifi.New(unifi.Options{BaseURL: unifi.BaseURL(cfg.f.srv.URL, ""), APIKey: "local-key"})
	if err != nil {
		t.Fatal(err)
	}
	var protect *unifi.Client
	if cfg.protect {
		if protect, err = unifi.New(unifi.Options{BaseURL: unifi.BaseURL(cfg.f.srv.URL, unifi.ProtectBasePath), APIKey: "local-key"}); err != nil {
			t.Fatal(err)
		}
	}
	s, err := New(client, protect, cfg.Options)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String(), res.IsError
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func localCfg(f *fakeUniFi) testSetup {
	return testSetup{f: f, Options: Options{Version: "test"}}
}

func TestReadOnlyByDefault(t *testing.T) {
	cs := connect(t, localCfg(newFake(t)))
	names := toolNames(t, cs)
	for _, want := range []string{"unifi_get_info", "unifi_list_sites", "unifi_list_devices", "unifi_list_clients"} {
		if !slices.Contains(names, want) {
			t.Errorf("missing tool %s", want)
		}
	}
	for _, name := range names {
		if strings.Contains(name, "restart") {
			t.Errorf("unexpected tool %s in read-only local config", name)
		}
	}
}

func TestSiteResolution(t *testing.T) {
	f := newFake(t)
	cs := connect(t, localCfg(f))

	// By internal reference, with paging params.
	if out, isErr := call(t, cs, "unifi_list_devices", map[string]any{"site": "cabin", "limit": 5}); isErr {
		t.Fatal(out)
	}
	if got := f.last(); got.Path != "/proxy/network/integration/v1/sites/"+siteB+"/devices" || got.Query != "limit=5" || got.Key != "local-key" {
		t.Errorf("request = %+v", got)
	}

	// By name, case-insensitively.
	call(t, cs, "unifi_get_client", map[string]any{"site": "DEFAULT", "client_id": "c1"})
	if got := f.last(); got.Path != "/proxy/network/integration/v1/sites/"+siteA+"/clients/c1" {
		t.Errorf("path = %s", got.Path)
	}

	// Two sites and no site given: error lists the options.
	out, isErr := call(t, cs, "unifi_list_clients", nil)
	if !isErr || !strings.Contains(out, "Cabin ("+siteB+")") {
		t.Errorf("expected multi-site error, got %v %s", isErr, out)
	}

	// Unknown site.
	if out, isErr := call(t, cs, "unifi_list_clients", map[string]any{"site": "nope"}); !isErr || !strings.Contains(out, "not found") {
		t.Errorf("expected not found, got %s", out)
	}
}

func TestDefaultSiteFromConfig(t *testing.T) {
	f := newFake(t)
	cfg := localCfg(f)
	cfg.DefaultSite = "cabin"
	cs := connect(t, cfg)
	call(t, cs, "unifi_list_networks", nil)
	if got := f.last(); got.Path != "/proxy/network/integration/v1/sites/"+siteB+"/networks" {
		t.Errorf("path = %s", got.Path)
	}
}

func TestWriteTools(t *testing.T) {
	f := newFake(t)
	cfg := localCfg(f)
	cfg.AllowWrites = true
	cs := connect(t, cfg)

	call(t, cs, "unifi_restart_device", map[string]any{"site": siteA, "device_id": "d1"})
	if got := f.last(); got.Method != "POST" || got.Path != "/proxy/network/integration/v1/sites/"+siteA+"/devices/d1/actions" || got.Body["action"] != "RESTART" {
		t.Errorf("restart = %+v", got)
	}

	call(t, cs, "unifi_power_cycle_port", map[string]any{"site": siteA, "device_id": "sw", "port_idx": 7})
	if got := f.last(); got.Path != "/proxy/network/integration/v1/sites/"+siteA+"/devices/sw/interfaces/ports/7/actions" || got.Body["action"] != "POWER_CYCLE" {
		t.Errorf("power cycle = %+v", got)
	}

	call(t, cs, "unifi_authorize_guest", map[string]any{"site": siteA, "client_id": "g1", "body": map[string]any{"timeLimitMinutes": 60}})
	if got := f.last(); got.Body["action"] != "AUTHORIZE_GUEST_ACCESS" || got.Body["timeLimitMinutes"] != float64(60) || got.Body["rxRateLimitKbps"] != nil {
		t.Errorf("authorize = %+v", got)
	}

	call(t, cs, "unifi_create_vouchers", map[string]any{"site": siteA, "body": map[string]any{"count": 3, "name": "party", "timeLimitMinutes": 240}})
	if got := f.last(); got.Path != "/proxy/network/integration/v1/sites/"+siteA+"/hotspot/vouchers" || got.Body["count"] != float64(3) || got.Body["name"] != "party" {
		t.Errorf("vouchers = %+v", got)
	}

	out, isErr := call(t, cs, "unifi_delete_voucher", map[string]any{"site": siteA, "voucher_id": "v1"})
	if isErr || out != `{"ok":true}` || f.last().Method != "DELETE" {
		t.Errorf("delete = %s %+v", out, f.last())
	}
}

func TestMissingRequiredArgs(t *testing.T) {
	cfg := localCfg(newFake(t))
	cfg.AllowWrites = true
	cs := connect(t, cfg)
	if _, isErr := call(t, cs, "unifi_get_device", map[string]any{"site": siteA, "device_id": " "}); !isErr {
		t.Error("blank device_id accepted")
	}
	if _, isErr := call(t, cs, "unifi_create_vouchers", map[string]any{"site": siteA, "body": map[string]any{"count": 0, "name": "x", "timeLimitMinutes": 5}}); !isErr {
		t.Error("count 0 accepted")
	}
}
