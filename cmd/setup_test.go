package cmd

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/rclark/unifi-mcp/internal/config"
	"github.com/rclark/unifi-mcp/internal/keychain"
	"github.com/rclark/unifi-mcp/internal/unifi"
)

// fakeConsole is a TLS server with a self-signed cert serving the
// Integration API under prefix, accepting only goodKey.
func fakeConsole(t *testing.T, prefix string, sites string) *httptest.Server {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, prefix+"/v1/") {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-API-Key") != "good-key" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"message":"Unauthorized"}`))
			return
		}
		switch strings.TrimPrefix(r.URL.Path, prefix) {
		case "/v1/info":
			w.Write([]byte(`{"applicationVersion":"9.4.19"}`))
		case "/v1/sites":
			w.Write([]byte(sites))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

const twoSites = `{"offset":0,"limit":200,"count":2,"totalCount":2,"data":[
	{"id":"88f7af54-98f8-306a-a1c7-c9349722b1f6","internalReference":"default","name":"Default"},
	{"id":"11111111-2222-3333-4444-555555555555","internalReference":"cabin","name":"Cabin"}]}`

type fakeKeychain map[string]string

func (k fakeKeychain) get(service, account string) (string, error) {
	if v, ok := k[service+"/"+account]; ok {
		return v, nil
	}
	return "", keychain.ErrNotFound
}

func (k fakeKeychain) set(service, account, _, secret string) error {
	k[service+"/"+account] = secret
	return nil
}

func newTestSetup(t *testing.T, input, secret string, kc fakeKeychain, configPath string) (setupFlow, *bytes.Buffer, *int) {
	out := &bytes.Buffer{}
	secretCalls := 0
	return setupFlow{
		in:         iotest.OneByteReader(strings.NewReader(input)),
		out:        out,
		accessible: true,
		readSecret: func(string) (string, error) {
			secretCalls++
			return secret, nil
		},
		kcGet:       kc.get,
		kcSet:       kc.set,
		gateway:     func() string { return "10.0.20.1" },
		configPath:  configPath,
		service:     "unifi-mcp",
		exe:         "/Users/someone/go/bin/unifi-mcp",
		dialTimeout: 5 * time.Second,
		version:     "test",
	}, out, &secretCalls
}

func TestSetupFirstRun(t *testing.T) {
	srv := fakeConsole(t, "/proxy/network/integration", twoSites)
	path := filepath.Join(t.TempDir(), "unifi-mcp", "config.json")
	kc := fakeKeychain{}

	// gateway default, trust cert, pick site 2, keep writes off.
	s, out, _ := newTestSetup(t, "\ny\n2\n\n", "good-key", kc, path)
	s.gateway = func() string { return strings.TrimPrefix(srv.URL, "https://") }
	if err := runSetup(s); err != nil {
		t.Fatalf("setup: %v\n%s", err, out)
	}

	fc, err := readSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	want := config.File{
		Host:           srv.URL,
		TLSFingerprint: unifi.Fingerprint(srv.Certificate().Raw),
		Site:           "cabin",
	}
	if fc != want {
		t.Errorf("config = %+v\nwant     %+v", fc, want)
	}
	if kc["unifi-mcp/api-key"] != "good-key" {
		t.Errorf("key not saved: %v", kc)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("config mode = %v", st.Mode().Perm())
	}
	for _, s := range []string{"UniFi Network 9.4.19", "claude mcp add -s user unifi -- /Users/someone/go/bin/unifi-mcp"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("output missing %q:\n%s", s, out)
		}
	}
}

func TestSetupRejectedKeySavesNothing(t *testing.T) {
	srv := fakeConsole(t, "/proxy/network/integration", twoSites)
	path := filepath.Join(t.TempDir(), "config.json")
	kc := fakeKeychain{}

	s, _, _ := newTestSetup(t, srv.URL+"\ny\n", "wrong-key", kc, path)
	err := runSetup(s)
	if err == nil || !strings.Contains(err.Error(), "rejected the API key") {
		t.Fatalf("err = %v", err)
	}
	if len(kc) != 0 {
		t.Error("rejected key was saved")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("config written after failure")
	}
}

func TestSetupDeclineCertificate(t *testing.T) {
	srv := fakeConsole(t, "/proxy/network/integration", twoSites)
	s, _, secretCalls := newTestSetup(t, srv.URL+"\nn\n", "good-key", fakeKeychain{}, filepath.Join(t.TempDir(), "c.json"))
	if err := runSetup(s); err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Fatalf("err = %v", err)
	}
	if *secretCalls != 0 {
		t.Error("asked for the key after the certificate was declined")
	}
}

func TestSetupRerunKeepsKeyAndDefaults(t *testing.T) {
	srv := fakeConsole(t, "/proxy/network/integration", twoSites)
	path := filepath.Join(t.TempDir(), "config.json")
	kc := fakeKeychain{"unifi-mcp/api-key": "good-key"}
	if err := saveSettings(path, config.File{
		Host:           srv.URL,
		TLSFingerprint: unifi.Fingerprint(srv.Certificate().Raw),
		Site:           "cabin",
	}); err != nil {
		t.Fatal(err)
	}

	// Enter for host (saved), no cert prompt (matches), "n" keep key,
	// Enter for site (saved), "y" enable writes.
	s, out, secretCalls := newTestSetup(t, "\nn\n\ny\n", "unused", kc, path)
	if err := runSetup(s); err != nil {
		t.Fatalf("setup: %v\n%s", err, out)
	}
	if *secretCalls != 0 {
		t.Error("prompted for a key although one is stored")
	}
	if !strings.Contains(out.String(), "matches the saved fingerprint") {
		t.Errorf("output:\n%s", out)
	}
	fc, _ := readSettings(path)
	if fc.Site != "cabin" || !fc.AllowWrites {
		t.Errorf("config = %+v", fc)
	}
}

func TestSetupFindsSelfHostedBasePath(t *testing.T) {
	srv := fakeConsole(t, "/integration", `{"data":[{"id":"x","internalReference":"default","name":"Default"}]}`)
	path := filepath.Join(t.TempDir(), "config.json")
	s, out, _ := newTestSetup(t, srv.URL+"\ny\n\n", "good-key", fakeKeychain{}, path)
	if err := runSetup(s); err != nil {
		t.Fatalf("setup: %v\n%s", err, out)
	}
	fc, _ := readSettings(path)
	if fc.NetworkBasePath != "/integration" || fc.Site != "default" {
		t.Errorf("config = %+v", fc)
	}
}

func TestSetupRejectsPlainHTTP(t *testing.T) {
	s, out, _ := newTestSetup(t, "http://10.0.20.1\n", "k", fakeKeychain{}, filepath.Join(t.TempDir(), "c.json"))
	if err := runSetup(s); err == nil {
		t.Fatal("expected cancel after bad input")
	}
	if !strings.Contains(out.String(), "use an https:// address") {
		t.Errorf("output:\n%s", out)
	}
}

func TestSetupProbesProtect(t *testing.T) {
	for _, tc := range []struct {
		status  int
		protect bool
		output  string
	}{
		{http.StatusOK, true, "Connected: UniFi Protect 7.4.114"},
		{http.StatusUnauthorized, false, "can't reach UniFi Protect (HTTP 401)"},
		{http.StatusNotFound, false, "Protect is not installed"},
	} {
		network := fakeConsole(t, "/proxy/network/integration", twoSites)
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/proxy/protect/integration/v1/meta/info" {
				network.Config.Handler.ServeHTTP(w, r)
				return
			}
			w.WriteHeader(tc.status)
			w.Write([]byte(`{"applicationVersion":"7.4.114"}`))
		}))
		t.Cleanup(srv.Close)
		path := filepath.Join(t.TempDir(), "config.json")
		s, out, _ := newTestSetup(t, srv.URL+"\ny\n2\n\n", "good-key", fakeKeychain{}, path)
		if err := runSetup(s); err != nil {
			t.Fatalf("setup: %v\n%s", err, out)
		}
		fc, _ := readSettings(path)
		if fc.Protect != tc.protect || !strings.Contains(out.String(), tc.output) {
			t.Errorf("HTTP %d: protect = %v, output:\n%s", tc.status, fc.Protect, out)
		}
	}
}
