//go:build darwin && cgo

package keychain

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

// TestRoundTrip writes a temporary item to the login keychain, so it only
// runs when UNIFI_MCP_KEYCHAIN_TEST=1. It deletes the item when done.
func TestRoundTrip(t *testing.T) {
	if os.Getenv("UNIFI_MCP_KEYCHAIN_TEST") != "1" {
		t.Skip("set UNIFI_MCP_KEYCHAIN_TEST=1 to run (creates and deletes a temporary login keychain item)")
	}
	service := fmt.Sprintf("unifi-mcp-test-%d", os.Getpid())
	const account = "network-api-key"
	t.Cleanup(func() { Delete(service, account) })

	if _, err := Get(service, account); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get before Set: %v", err)
	}
	if err := Set(service, account, "unifi-mcp test item", "first-secret"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got, err := Get(service, account); err != nil || got != "first-secret" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	// Set again replaces the item rather than failing with a duplicate.
	if err := Set(service, account, "unifi-mcp test item", "second-secret"); err != nil {
		t.Fatalf("Set (replace): %v", err)
	}
	if got, err := Get(service, account); err != nil || got != "second-secret" {
		t.Fatalf("Get after replace = %q, %v", got, err)
	}
	if err := Delete(service, account); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := Get(service, account); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after Delete: %v", err)
	}
	if err := Delete(service, account); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second Delete: %v", err)
	}
}

func TestValidate(t *testing.T) {
	if _, err := Get("", "x"); err == nil {
		t.Error("empty service accepted")
	}
	if err := Set("s", "a", "bad\xff", "v"); err == nil {
		t.Error("invalid UTF-8 label accepted")
	}
}
