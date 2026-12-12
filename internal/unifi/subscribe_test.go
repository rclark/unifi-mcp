package unifi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestSubscribe(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "k" || r.URL.Path != "/base/v1/subscribe/events" || r.URL.Query().Get("a") != "b" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for _, m := range []string{"one", "two", "three"} {
			conn.Write(r.Context(), websocket.MessageText, []byte(m))
		}
		conn.Read(r.Context())
	}))
	defer srv.Close()
	pin := Fingerprint(srv.Certificate().Raw)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _ := New(Options{BaseURL: srv.URL + "/base", APIKey: "k", TLSFingerprint: pin, Timeout: time.Second})
	var got []string
	err := c.Subscribe(ctx, "/v1/subscribe/events", url.Values{"a": {"b"}}, func(m []byte) bool {
		got = append(got, string(m))
		return len(got) < 2
	})
	if err != nil || strings.Join(got, ",") != "one,two" {
		t.Errorf("got %v, %v", got, err)
	}

	bad, _ := New(Options{BaseURL: srv.URL + "/base", APIKey: "k", TLSFingerprint: strings.Repeat("00", 32)})
	if err := bad.Subscribe(ctx, "/v1/subscribe/events", url.Values{"a": {"b"}}, func([]byte) bool { return false }); err == nil || !strings.Contains(err.Error(), "fingerprint mismatch") {
		t.Errorf("wrong pin: %v", err)
	}

	wrongKey, _ := New(Options{BaseURL: srv.URL + "/base", APIKey: "x", TLSFingerprint: pin})
	err = wrongKey.Subscribe(ctx, "/v1/subscribe/events", url.Values{"a": {"b"}}, func([]byte) bool { return false })
	if apiErr, ok := err.(*APIError); !ok || apiErr.StatusCode != http.StatusUnauthorized {
		t.Errorf("wrong key: %v", err)
	}
}

func TestSubscribeStopsAtDeadline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.Read(r.Context())
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	c, _ := New(Options{BaseURL: srv.URL, APIKey: "k"})
	if err := c.Subscribe(ctx, "/", nil, func([]byte) bool { return true }); err != nil {
		t.Errorf("deadline returned %v", err)
	}
}
