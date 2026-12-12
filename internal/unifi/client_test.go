package unifi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestDoSendsKeyPathAndQuery(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c, err := New(Options{BaseURL: srv.URL + "/proxy/network/integration/", APIKey: "k123"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.Do(context.Background(), http.MethodGet, "/v1/sites/"+Seg("a b")+"/devices", url.Values{"limit": {"5"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"ok":true}` {
		t.Errorf("body = %s", raw)
	}
	if got.Header.Get("X-API-Key") != "k123" {
		t.Errorf("X-API-Key = %q", got.Header.Get("X-API-Key"))
	}
	if got.URL.EscapedPath() != "/proxy/network/integration/v1/sites/a%20b/devices" {
		t.Errorf("path = %s", got.URL.EscapedPath())
	}
	if got.URL.RawQuery != "limit=5" {
		t.Errorf("query = %s", got.URL.RawQuery)
	}
}

func TestDoAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"message":"invalid api key"}`))
	}))
	defer srv.Close()

	c, _ := New(Options{BaseURL: srv.URL, APIKey: "bad"})
	_, err := c.Do(context.Background(), http.MethodGet, "/v1/info", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 401 || !strings.Contains(apiErr.Body, "invalid api key") {
		t.Fatalf("err = %v", err)
	}
}

func TestDoDoesNotFollowRedirects(t *testing.T) {
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "" {
			leaked = true
		}
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/login", http.StatusFound)
	}))
	defer srv.Close()

	c, _ := New(Options{BaseURL: srv.URL, APIKey: "secret"})
	_, err := c.Do(context.Background(), http.MethodGet, "/v1/info", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "redirected to") {
		t.Fatalf("err = %v", err)
	}
	if leaked {
		t.Fatal("API key was sent to the redirect target")
	}
}

func TestEmptyBodyAndNonJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/html" {
			w.Write([]byte("<html>login</html>"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c, _ := New(Options{BaseURL: srv.URL, APIKey: "k"})
	raw, err := c.Do(context.Background(), http.MethodDelete, "/v1/x", nil, nil)
	if err != nil || raw != nil {
		t.Fatalf("raw=%q err=%v", raw, err)
	}
	if _, err := c.Do(context.Background(), http.MethodGet, "/html", nil, nil); err == nil || !strings.Contains(err.Error(), "non-JSON") {
		t.Fatalf("err = %v", err)
	}
}

func TestTLSFingerprintPinning(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().Raw)
	good := strings.ToUpper(hex.EncodeToString(sum[:]))
	// The colon-separated form that openssl prints.
	var colon []string
	for i := 0; i < len(good); i += 2 {
		colon = append(colon, good[i:i+2])
	}

	c, err := New(Options{BaseURL: srv.URL, APIKey: "k", TLSFingerprint: strings.Join(colon, ":")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(context.Background(), http.MethodGet, "/", nil, nil); err != nil {
		t.Fatalf("pinned request failed: %v", err)
	}

	bad, _ := New(Options{BaseURL: srv.URL, APIKey: "k", TLSFingerprint: strings.Repeat("00", 32)})
	if _, err := bad.Do(context.Background(), http.MethodGet, "/", nil, nil); err == nil || !strings.Contains(err.Error(), "fingerprint mismatch") {
		t.Fatalf("err = %v", err)
	}

	unpinned, _ := New(Options{BaseURL: srv.URL, APIKey: "k"})
	if _, err := unpinned.Do(context.Background(), http.MethodGet, "/", nil, nil); err == nil {
		t.Fatal("expected certificate verification failure without pin")
	}
}

func TestNewValidates(t *testing.T) {
	for _, o := range []Options{
		{APIKey: "k"},
		{BaseURL: "https://x"},
		{BaseURL: "ftp://x", APIKey: "k"},
		{BaseURL: "https://x", APIKey: "k", TLSFingerprint: "abc"},
	} {
		if _, err := New(o); err == nil {
			t.Errorf("New(%+v) succeeded", o)
		}
	}
}

func TestBaseURL(t *testing.T) {
	for _, c := range [][3]string{
		{"10.0.20.1", "", "https://10.0.20.1/proxy/network/integration"},
		{"https://10.0.20.1/", "/integration/", "https://10.0.20.1/integration"},
		{"https://unifi.local:8443", "integration", "https://unifi.local:8443/integration"},
	} {
		if got := BaseURL(c[0], c[1]); got != c[2] {
			t.Errorf("BaseURL(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestInspectCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	trusted, leaf, err := InspectCertificate(srv.URL, 5*time.Second)
	if err != nil || trusted || leaf == nil {
		t.Fatalf("trusted=%v leaf=%v err=%v", trusted, leaf != nil, err)
	}
	if Fingerprint(leaf.Raw) != Fingerprint(srv.Certificate().Raw) {
		t.Error("returned a different certificate")
	}
	if _, _, err := InspectCertificate("https://127.0.0.1:1", time.Second); err == nil {
		t.Error("expected a connection error")
	}
}
