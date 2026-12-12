// Package config defines the unifi-mcp settings: what can go in the settings
// file, each setting's environment override, default and validation.
//
// It does no I/O beyond locating the file. Reading and writing it (via viper)
// and applying environment overrides is the CLI's job; see package cmd.
// The API key is never a setting.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rclark/unifi-mcp/internal/unifi"
)

// File holds every setting.
type File struct {
	Host               string `json:"host"`
	TLSFingerprint     string `json:"tls_fingerprint"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
	Site               string `json:"site"`
	NetworkBasePath    string `json:"network_base_path"`
	Protect            bool   `json:"protect"`
	AllowWrites        bool   `json:"allow_writes"`
}

// Setting describes one entry in File.
type Setting struct {
	Name    string // key in the settings file
	Env     string // environment variable that overrides it
	Default string // shown when unset
	Bool    bool
	str     func(*File) *string
	boolean func(*File) *bool
	clean   func(string) (string, error) // optional normalizer for strings
}

// Settings lists every setting in display order.
var Settings = []Setting{
	{Name: "host", str: func(f *File) *string { return &f.Host }, clean: NormalizeHost},
	{Name: "tls_fingerprint", str: func(f *File) *string { return &f.TLSFingerprint }, clean: NormalizeFingerprint},
	{Name: "insecure_skip_verify", Default: "false", Bool: true, boolean: func(f *File) *bool { return &f.InsecureSkipVerify }},
	{Name: "site", Default: "(only site)", str: func(f *File) *string { return &f.Site }},
	{Name: "network_base_path", Default: unifi.DefaultBasePath, str: func(f *File) *string { return &f.NetworkBasePath }, clean: NormalizeBasePath},
	{Name: "protect", Default: "false", Bool: true, boolean: func(f *File) *bool { return &f.Protect }},
	{Name: "allow_writes", Default: "false", Bool: true, boolean: func(f *File) *bool { return &f.AllowWrites }},
}

func init() {
	for i := range Settings {
		Settings[i].Env = "UNIFI_" + strings.ToUpper(Settings[i].Name)
	}
}

// Names returns the setting names in display order.
func Names() []string {
	names := make([]string, len(Settings))
	for i, s := range Settings {
		names[i] = s.Name
	}
	return names
}

// Find looks a setting up by name.
func Find(name string) (Setting, error) {
	for _, s := range Settings {
		if s.Name == name {
			return s, nil
		}
	}
	return Setting{}, fmt.Errorf("unknown setting %q (one of: %s)", name, strings.Join(Names(), ", "))
}

// Get returns a setting's value as text, or "" when unset.
func (f *File) Get(name string) string {
	s, err := Find(name)
	if err != nil {
		return ""
	}
	if s.Bool {
		if *s.boolean(f) {
			return "true"
		}
		return ""
	}
	return *s.str(f)
}

// Set validates and stores a setting from text. An empty value clears it.
func (f *File) Set(name, value string) error {
	s, err := Find(name)
	if err != nil {
		return err
	}
	value = strings.TrimSpace(value)
	if s.Bool {
		if value == "" {
			*s.boolean(f) = false
			return nil
		}
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("%s must be true or false", name)
		}
		*s.boolean(f) = b
		return nil
	}
	if value != "" && s.clean != nil {
		if value, err = s.clean(value); err != nil {
			return err
		}
	}
	*s.str(f) = value
	return nil
}

// Values returns every setting with its typed value, keyed by name.
func (f *File) Values() map[string]any {
	m := make(map[string]any, len(Settings))
	for _, s := range Settings {
		if s.Bool {
			m[s.Name] = *s.boolean(f)
		} else {
			m[s.Name] = *s.str(f)
		}
	}
	return m
}

// Path returns UNIFI_CONFIG, or config.json in the user config directory
// (~/Library/Application Support/unifi-mcp on macOS).
func Path(getenv func(string) string) (string, error) {
	if p := strings.TrimSpace(getenv("UNIFI_CONFIG")); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("finding config directory: %w", err)
	}
	return filepath.Join(dir, "unifi-mcp", "config.json"), nil
}

// NormalizeHost turns "10.0.20.1" into "https://10.0.20.1" and rejects paths.
func NormalizeHost(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("%q isn't a valid address", s)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("address must use https")
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.User != nil {
		return "", errors.New("give just the console address, e.g. https://10.0.20.1 (the API path is network_base_path)")
	}
	return u.Scheme + "://" + u.Host, nil
}

// NormalizeFingerprint validates a SHA-256 fingerprint and formats it as
// colon-separated uppercase hex.
func NormalizeFingerprint(s string) (string, error) {
	b, err := unifi.ParseFingerprint(s)
	if err != nil {
		return "", errors.New("tls_fingerprint must be a SHA-256 fingerprint (64 hex digits, colons optional)")
	}
	parts := make([]string, len(b))
	for i, c := range b {
		parts[i] = fmt.Sprintf("%02X", c)
	}
	return strings.Join(parts, ":"), nil
}

// NormalizeBasePath makes sure the API path starts with / and is a plain path.
func NormalizeBasePath(s string) (string, error) {
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	s = strings.TrimRight(s, "/")
	if strings.Contains(s, "..") || strings.ContainsAny(s, "?#") {
		return "", errors.New("network_base_path must be a plain path like /proxy/network/integration")
	}
	return s, nil
}
