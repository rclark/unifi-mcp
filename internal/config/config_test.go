package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSetGet(t *testing.T) {
	var f File
	for _, c := range []struct{ name, in, want string }{
		{"host", "10.0.20.1", "https://10.0.20.1"},
		{"tls_fingerprint", strings.Repeat("ab", 32), "AB:" + strings.TrimSuffix(strings.Repeat("AB:", 31), ":")},
		{"allow_writes", "true", "true"},
		{"network_base_path", "integration/", "/integration"},
		{"site", " cabin ", "cabin"},
	} {
		if err := f.Set(c.name, c.in); err != nil {
			t.Fatalf("Set(%s, %q): %v", c.name, c.in, err)
		}
		if got := f.Get(c.name); got != c.want {
			t.Errorf("Get(%s) = %q, want %q", c.name, got, c.want)
		}
	}
	for _, bad := range [][2]string{
		{"host", "https://x/path"}, {"host", "ftp://x"}, {"tls_fingerprint", "ab:cd"},
		{"allow_writes", "maybe"}, {"network_base_path", "/a/../b"}, {"nope", "x"},
	} {
		if err := f.Set(bad[0], bad[1]); err == nil {
			t.Errorf("Set(%s, %q) accepted", bad[0], bad[1])
		}
	}
	// Empty clears.
	if err := f.Set("allow_writes", ""); err != nil || f.AllowWrites {
		t.Errorf("clearing allow_writes: %v %v", err, f.AllowWrites)
	}
	if err := f.Set("site", ""); err != nil || f.Site != "" {
		t.Errorf("clearing site: %v %q", err, f.Site)
	}
}

func TestSettingsCoverFile(t *testing.T) {
	var f File
	vals := f.Values()
	if len(vals) != len(Settings) {
		t.Fatalf("Values has %d keys, Settings has %d", len(vals), len(Settings))
	}
	for _, s := range Settings {
		if s.Env != "UNIFI_"+strings.ToUpper(s.Name) {
			t.Errorf("%s: env %s", s.Name, s.Env)
		}
		if _, ok := vals[s.Name]; !ok {
			t.Errorf("%s missing from Values", s.Name)
		}
	}
}

func TestPath(t *testing.T) {
	if p, _ := Path(func(k string) string { return map[string]string{"UNIFI_CONFIG": "/tmp/x.json"}[k] }); p != "/tmp/x.json" {
		t.Errorf("UNIFI_CONFIG ignored: %s", p)
	}
	if p, err := Path(func(string) string { return "" }); err != nil || filepath.Base(p) != "config.json" {
		t.Errorf("default path = %s, %v", p, err)
	}
}
