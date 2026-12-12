package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rclark/unifi-mcp/internal/config"
)

// runCLI executes the real cobra command tree against a temp settings file.
func runCLI(t *testing.T, path string, args ...string) (string, error) {
	t.Helper()
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{"--config", path}, args...))
	err := cmd.Execute()
	return out.String(), err
}

func TestConfigSetShowUnset(t *testing.T) {
	// A service with no items, so key status reads are harmless.
	t.Setenv("UNIFI_KEYCHAIN_SERVICE", "unifi-mcp-test-no-such-service")
	path := filepath.Join(t.TempDir(), "config.json")

	if _, err := runCLI(t, path, "config", "set", "host", "10.0.20.1"); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, path, "config", "set", "tls_fingerprint", "ab:cd"); err == nil {
		t.Error("bad fingerprint accepted")
	}
	if _, err := runCLI(t, path, "config", "set", "tls_fingerprint", strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, path, "config", "set", "allow_writes", "maybe"); err == nil {
		t.Error("bad bool accepted")
	}
	if _, err := runCLI(t, path, "config", "set", "allow_writes", "true"); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, path, "config", "set", "nope", "x"); err == nil {
		t.Error("unknown setting accepted")
	}
	if _, err := runCLI(t, path, "config", "set", "host"); err == nil {
		t.Error("missing value accepted")
	}
	if _, err := runCLI(t, path, "config", "set", "host", "https://10.0.20.1/proxy/network"); err == nil {
		t.Error("host with path accepted")
	}

	fc, err := readSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if fc.Host != "https://10.0.20.1" || !fc.AllowWrites || !strings.HasPrefix(fc.TLSFingerprint, "AB:AB:") {
		t.Errorf("config = %+v", fc)
	}

	t.Setenv("UNIFI_SITE", "cabin")
	out, err := runCLI(t, path, "config")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"https://10.0.20.1", "cabin", "env UNIFI_SITE", "/proxy/network/integration", "default", "not set"} {
		if !strings.Contains(out, want) {
			t.Errorf("show missing %q:\n%s", want, out)
		}
	}

	if _, err := runCLI(t, path, "config", "unset", "allow_writes"); err != nil {
		t.Fatal(err)
	}
	if fc, _ = readSettings(path); fc.AllowWrites {
		t.Error("unset allow_writes didn't clear it")
	}

	if out, _ := runCLI(t, path, "config", "path"); strings.TrimSpace(out) != path {
		t.Errorf("config path = %q", out)
	}
}

func TestCLIStructure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	out, err := runCLI(t, path, "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"setup", "config", "keychain", "completion", "--config"} {
		if !strings.Contains(out, want) {
			t.Errorf("--help missing %q:\n%s", want, out)
		}
	}
	if out, _ := runCLI(t, path, "--version"); !strings.Contains(out, version) {
		t.Errorf("--version = %q", out)
	}
	if _, err := runCLI(t, path, "keychain", "set", "bogus"); err == nil {
		t.Error("invalid keychain key name accepted")
	}
	if _, err := runCLI(t, path, "bogus"); err == nil {
		t.Error("unknown command accepted")
	}
	if out, err := runCLI(t, path, "__complete", "config", "set", ""); err != nil || !strings.Contains(out, "allow_writes") {
		t.Errorf("completion = %q, %v", out, err)
	}
}

func TestSettingsFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	if f, err := readSettings(path); err != nil || f != (config.File{}) {
		t.Fatalf("missing file: %+v, %v", f, err)
	}
	want := config.File{Host: "https://10.0.20.1", Site: "default", AllowWrites: true}
	if err := saveSettings(path, want); err != nil {
		t.Fatal(err)
	}
	if got, err := readSettings(path); err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", st.Mode().Perm())
	}

	// Clearing a setting writes an empty value, which reads back as unset.
	want.Site, want.AllowWrites = "", false
	if err := saveSettings(path, want); err != nil {
		t.Fatal(err)
	}
	if got, _ := readSettings(path); got != want {
		t.Errorf("after clearing: %+v", got)
	}

	// An unknown key, such as an API key added by hand, is rejected.
	if err := os.WriteFile(path, []byte(`{"host":"x","api_key":"oops"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSettings(path); err == nil {
		t.Error("unknown key accepted")
	}
}

func TestEnvOverridesAreNeverSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := saveSettings(path, config.File{Host: "https://10.0.20.1", Site: "cabin", AllowWrites: true}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("UNIFI_SITE", "default")
	t.Setenv("UNIFI_ALLOW_WRITES", "false")
	t.Setenv("UNIFI_HOST", "10.0.99.1")

	f, _ := readSettings(path)
	if err := applyEnv(&f, os.Getenv); err != nil {
		t.Fatal(err)
	}
	if f.Site != "default" || f.AllowWrites || f.Host != "https://10.0.99.1" {
		t.Errorf("env not applied (or not validated): %+v", f)
	}

	// Changing an unrelated setting must not persist the env values.
	if _, err := runCLI(t, path, "config", "set", "network_base_path", "/integration"); err != nil {
		t.Fatal(err)
	}
	saved, _ := readSettings(path)
	if saved.Site != "cabin" || !saved.AllowWrites || saved.Host != "https://10.0.20.1" || saved.NetworkBasePath != "/integration" {
		t.Errorf("file picked up env overrides: %+v", saved)
	}

	t.Setenv("UNIFI_ALLOW_WRITES", "yes")
	if err := applyEnv(&f, os.Getenv); err == nil {
		t.Error("invalid UNIFI_ALLOW_WRITES accepted")
	}
}

func TestNewClientNeedsHostAndKey(t *testing.T) {
	if _, err := newClient(config.File{}, "k"); err == nil {
		t.Error("missing host accepted")
	}
	if _, err := newClient(config.File{Host: "https://10.0.20.1"}, ""); err == nil {
		t.Error("missing key accepted")
	}
	if _, err := newClient(config.File{Host: "https://10.0.20.1"}, "k"); err != nil {
		t.Error(err)
	}
}
