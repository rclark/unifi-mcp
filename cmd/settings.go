package cmd

// Support code shared by the commands: the settings file (via viper), runtime
// environment overrides, the keychain item and the UniFi client.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/viper"

	"github.com/rclark/unifi-mcp/internal/config"
	"github.com/rclark/unifi-mcp/internal/keychain"
	"github.com/rclark/unifi-mcp/internal/unifi"
)

// The keychain item that holds the Network API key.
const (
	defaultKeychainService = "unifi-mcp" // override with UNIFI_KEYCHAIN_SERVICE
	keychainAccount        = "network-api-key"
	keychainLabel          = "unifi-mcp network API key"
)

// openSettings loads the settings file into a viper instance. Viper only ever
// sees the file: no environment variables are bound, so saving writes back
// exactly the file's settings plus whatever the caller changed.
func openSettings(path string) (*viper.Viper, error) {
	v := viper.New()
	v.SetConfigFile(path)
	v.SetConfigType("json")
	v.SetConfigPermissions(0o600)
	if err := v.ReadInConfig(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return v, nil
}

// readSettings returns the settings saved in the file. A missing file gives
// empty settings; an unknown key (such as an API key added by hand) is an error.
func readSettings(path string) (config.File, error) {
	v, err := openSettings(path)
	if err != nil {
		return config.File{}, err
	}
	var f config.File
	if err := v.UnmarshalExact(&f, func(dc *mapstructure.DecoderConfig) { dc.TagName = "json" }); err != nil {
		return config.File{}, fmt.Errorf("invalid settings in %s: %w", path, err)
	}
	return f, nil
}

// saveSettings writes every setting in f to the file. Unset settings are
// written as empty values, which read back as unset.
func saveSettings(path string, f config.File) error {
	v, err := openSettings(path)
	if err != nil {
		return err
	}
	for name, value := range f.Values() {
		v.Set(name, value)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return v.WriteConfig()
}

// applyEnv overrides settings with any non-empty UNIFI_<SETTING> variable.
// These are per-process overrides (for example from one MCP client's config);
// they go through the same validation as `config set` and are never saved.
func applyEnv(f *config.File, getenv func(string) string) error {
	for _, s := range config.Settings {
		if v := strings.TrimSpace(getenv(s.Env)); v != "" {
			if err := f.Set(s.Name, v); err != nil {
				return fmt.Errorf("%s: %w", s.Env, err)
			}
		}
	}
	return nil
}

// apiKey returns UNIFI_API_KEY, or the key stored in the keychain. A missing
// keychain item gives "" with no error; a denied one is an error.
func apiKey(service string, getenv func(string) string) (string, error) {
	if k := strings.TrimSpace(getenv("UNIFI_API_KEY")); k != "" {
		return k, nil
	}
	k, err := keychain.Get(service, keychainAccount)
	switch {
	case err == nil:
		return k, nil
	case errors.Is(err, keychain.ErrNotFound), errors.Is(err, keychain.ErrUnsupported):
		return "", nil
	default:
		return "", fmt.Errorf("reading the API key from the keychain: %w", err)
	}
}

// newClient builds the UniFi Network client from settings and an API key.
func newClient(f config.File, key string) (*unifi.Client, error) {
	return newAppClient(f, key, f.NetworkBasePath)
}

// newProtectClient builds the UniFi Protect client. It returns nil when the protect setting is off.
func newProtectClient(f config.File, key string) (*unifi.Client, error) {
	if !f.Protect {
		return nil, nil
	}
	return newAppClient(f, key, unifi.ProtectBasePath)
}

func newAppClient(f config.File, key, basePath string) (*unifi.Client, error) {
	if f.Host == "" {
		return nil, errors.New("no console configured: run `unifi-mcp setup`, or set UNIFI_HOST")
	}
	if key == "" {
		return nil, errors.New("no API key: run `unifi-mcp setup` or `unifi-mcp keychain set`, or set UNIFI_API_KEY")
	}
	return unifi.New(unifi.Options{
		BaseURL:            unifi.BaseURL(f.Host, basePath),
		APIKey:             key,
		TLSFingerprint:     f.TLSFingerprint,
		InsecureSkipVerify: f.InsecureSkipVerify,
		UserAgent:          "unifi-mcp/" + version,
	})
}
