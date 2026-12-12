package cmd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"charm.land/huh/v2"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/rclark/unifi-mcp/internal/config"
	"github.com/rclark/unifi-mcp/internal/keychain"
	"github.com/rclark/unifi-mcp/internal/unifi"
)

func newSetupCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Interactive setup: console address, certificate, API key, site",
		Long: `Walks through connecting to your UniFi console: suggests your default
gateway, shows and pins the console's certificate, tests your API key
and saves it to the login keychain, then picks a default site and whether
write tools are enabled. Run it again any time; current values are defaults.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if !term.IsTerminal(int(os.Stdin.Fd())) {
				return errors.New("setup is interactive; run it in a terminal")
			}
			return runSetup(newTerminalSetup(o.configPath, o.service))
		},
	}
}

// setupFlow holds everything setup touches, so tests can drive it.
type setupFlow struct {
	in          io.Reader
	out         io.Writer
	accessible  bool
	readSecret  func(prompt string) (string, error)
	kcGet       func(service, account string) (string, error)
	kcSet       func(service, account, label, secret string) error
	gateway     func() string
	configPath  string
	service     string
	exe         string
	dialTimeout time.Duration
	version     string
}

// newTerminalSetup wires setup to the real terminal, keychain and network.
func newTerminalSetup(configPath, service string) setupFlow {
	exe, _ := os.Executable()
	s := setupFlow{
		in:          os.Stdin,
		out:         os.Stderr,
		kcGet:       keychain.Get,
		kcSet:       keychain.Set,
		gateway:     defaultGateway,
		configPath:  configPath,
		service:     service,
		exe:         exe,
		dialTimeout: 5 * time.Second,
		version:     version,
	}
	s.readSecret = s.askSecret
	return s
}

// runSetup walks through setup and writes the settings file at the end.
func runSetup(s setupFlow) error {
	fc, err := readSettings(s.configPath)
	if err != nil {
		return err
	}
	w := s.out
	fmt.Fprintln(w, "UniFi MCP setup. Press Enter to keep each current value.")

	// 1. Console address.
	def := fc.Host
	if def == "" {
		if gw := s.gateway(); gw != "" {
			def = "https://" + gw
		}
	}
	in, err := s.ask("Console address (UniFi gateway or Cloud Key)", def, func(v string) error {
		_, err := consoleHost(v)
		return err
	})
	if err != nil {
		return err
	}
	host, err := consoleHost(in)
	if err != nil {
		return err
	}

	// 2. Certificate.
	fmt.Fprintf(w, "Connecting to %s ...\n", host)
	trusted, leaf, err := unifi.InspectCertificate(host, s.dialTimeout)
	if err != nil {
		return fmt.Errorf("couldn't connect to %s: %w", host, err)
	}
	fingerprint := ""
	if trusted {
		fmt.Fprintln(w, "  The certificate is trusted by this Mac; no pinning needed.")
	} else {
		fp := unifi.Fingerprint(leaf.Raw)
		if sameFingerprint(fc.TLSFingerprint, fp) {
			fmt.Fprintln(w, "  The certificate matches the saved fingerprint.")
		} else {
			if fc.TLSFingerprint != "" && fc.Host == host {
				fmt.Fprintln(w, "  WARNING: this console's certificate has changed since the last setup.")
			}
			fmt.Fprintln(w, "  The console uses a certificate this Mac doesn't trust (normal for UniFi).")
			fmt.Fprintf(w, "    Subject:     %s\n", leaf.Subject)
			fmt.Fprintf(w, "    Issuer:      %s\n", leaf.Issuer)
			fmt.Fprintf(w, "    Expires:     %s\n", leaf.NotAfter.Format("2006-01-02"))
			fmt.Fprintf(w, "    SHA-256:     %s\n", fp)
			ok, err := s.confirm("Trust and pin this certificate?", false)
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("setup stopped: certificate not trusted")
			}
		}
		fingerprint = fp
	}

	// 3. API key.
	key, save, err := s.chooseKey()
	if err != nil {
		return err
	}

	// 4. Test the key.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	basePath := fc.NetworkBasePath
	client, info, err := s.probe(ctx, host, basePath, "/v1/info", key, fingerprint)
	var apiErr *unifi.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound && basePath == "" {
		// A self-hosted Network Application serves the API at /integration.
		if c2, info2, err2 := s.probe(ctx, host, "/integration", "/v1/info", key, fingerprint); err2 == nil {
			client, info, err, basePath = c2, info2, nil, "/integration"
		}
	}
	if err != nil {
		return explainProbeError(err, unifi.BaseURL(host, basePath))
	}
	fmt.Fprintf(w, "  Connected: UniFi Network %s\n", info)
	if save {
		if err := s.kcSet(s.service, keychainAccount, keychainLabel, key); err != nil {
			return fmt.Errorf("saving the API key to the keychain: %w", err)
		}
		fmt.Fprintln(w, "  Saved the API key to your login keychain.")
	}

	// 5. Default site.
	site, err := s.chooseSite(ctx, client, fc.Site)
	if err != nil {
		return err
	}

	// 6. UniFi Protect.
	protect := false
	if basePath == "" {
		protect = s.probeProtect(ctx, host, key, fingerprint)
	}

	// 7. Write access.
	allow, err := s.confirm("Enable tools that make changes (settings, firewall, Wi-Fi, devices, guests, cameras and alarms)?", fc.AllowWrites)
	if err != nil {
		return err
	}

	// 8. Save.
	fc.Host = host
	fc.TLSFingerprint = fingerprint
	fc.InsecureSkipVerify = false
	fc.NetworkBasePath = basePath
	fc.Site = site
	fc.Protect = protect
	fc.AllowWrites = allow
	if err := saveSettings(s.configPath, fc); err != nil {
		return err
	}
	fmt.Fprintf(w, "\nSaved settings to %s\n", s.configPath)
	fmt.Fprintln(w, "\nAdd it to Claude Code for all projects:")
	fmt.Fprintf(w, "  claude mcp add -s user unifi -- %s\n", shellQuote(s.exe))
	fmt.Fprintln(w, "\nNo env vars are needed. UNIFI_* env vars in an MCP config override these settings for that client only.")
	return nil
}

// chooseKey returns the key to test, and whether it should be saved after a
// successful test.
func (s setupFlow) chooseKey() (string, bool, error) {
	existing, err := s.kcGet(s.service, keychainAccount)
	canSave := true
	switch {
	case err == nil:
		replace, err := s.confirm("An API key is already in the keychain. Replace it?", false)
		if err != nil {
			return "", false, err
		}
		if !replace {
			return existing, false, nil
		}
	case errors.Is(err, keychain.ErrNotFound):
	case errors.Is(err, keychain.ErrUnsupported):
		canSave = false
		fmt.Fprintln(s.out, "\nThis build can't use the keychain; set UNIFI_API_KEY in your MCP config instead.")
	default:
		return "", false, err
	}
	fmt.Fprintln(s.out, "\nCreate a key in UniFi Network under Settings → Control Plane → Integrations.")
	key, err := s.readSecret("API key")
	return key, canSave, err
}

// probeProtect reports whether the API key reaches UniFi Protect on the console.
func (s setupFlow) probeProtect(ctx context.Context, host, key, fingerprint string) bool {
	_, info, err := s.probe(ctx, host, unifi.ProtectBasePath, "/v1/meta/info", key, fingerprint)
	var apiErr *unifi.APIError
	switch {
	case err == nil:
		fmt.Fprintf(s.out, "  Connected: UniFi Protect %s\n", info)
		return true
	case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound:
		fmt.Fprintln(s.out, "  UniFi Protect is not installed on this console.")
	case errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden):
		fmt.Fprintf(s.out, "  The API key can't reach UniFi Protect (HTTP %d). Protect tools stay off.\n", apiErr.StatusCode)
	default:
		fmt.Fprintf(s.out, "  Couldn't reach UniFi Protect: %v. Protect tools stay off.\n", err)
	}
	return false
}

func (s setupFlow) probe(ctx context.Context, host, basePath, infoPath, key, fingerprint string) (*unifi.Client, string, error) {
	c, err := unifi.New(unifi.Options{
		BaseURL:        unifi.BaseURL(host, basePath),
		APIKey:         key,
		TLSFingerprint: fingerprint,
		UserAgent:      "unifi-mcp/" + s.version + " setup",
	})
	if err != nil {
		return nil, "", err
	}
	raw, err := c.Do(ctx, http.MethodGet, infoPath, nil, nil)
	if err != nil {
		return nil, "", err
	}
	var info struct {
		ApplicationVersion string `json:"applicationVersion"`
	}
	if json.Unmarshal(raw, &info) != nil || info.ApplicationVersion == "" {
		return c, string(raw), nil
	}
	return c, info.ApplicationVersion, nil
}

func explainProbeError(err error, baseURL string) error {
	var apiErr *unifi.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("the console rejected the API key (HTTP %d). Check it was created under Settings → Control Plane → Integrations; nothing was saved", apiErr.StatusCode)
		case http.StatusNotFound:
			return fmt.Errorf("no UniFi Network API at %s (HTTP 404). UniFi Network 9.0 or later is required; nothing was saved", baseURL)
		}
	}
	return fmt.Errorf("testing the API key: %w (nothing was saved)", err)
}

type setupSite struct {
	ID                string `json:"id"`
	InternalReference string `json:"internalReference"`
	Name              string `json:"name"`
}

func (s setupFlow) chooseSite(ctx context.Context, c *unifi.Client, current string) (string, error) {
	raw, err := c.Do(ctx, http.MethodGet, "/v1/sites", url.Values{"limit": {"200"}}, nil)
	if err != nil {
		return "", fmt.Errorf("listing sites: %w", err)
	}
	var page struct {
		Data []setupSite `json:"data"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return "", fmt.Errorf("decoding sites: %w", err)
	}
	ref := func(st setupSite) string {
		if st.InternalReference != "" {
			return st.InternalReference
		}
		return st.ID
	}
	switch len(page.Data) {
	case 0:
		return "", errors.New("the console has no sites")
	case 1:
		fmt.Fprintf(s.out, "  Site: %s\n", page.Data[0].Name)
		return ref(page.Data[0]), nil
	}

	site := ref(page.Data[0])
	options := make([]huh.Option[string], len(page.Data))
	for i, st := range page.Data {
		options[i] = huh.NewOption(st.Name, ref(st))
		if current != "" && (strings.EqualFold(current, st.ID) || strings.EqualFold(current, st.InternalReference) || strings.EqualFold(current, st.Name)) {
			site = ref(st)
		}
	}
	err = s.run(huh.NewSelect[string]().Title("Default site").Options(options...).Value(&site))
	return site, err
}

// ask shows a text field filled with def. An empty answer keeps def.
func (s setupFlow) ask(title, def string, validate func(string) error) (string, error) {
	v := def
	err := s.run(huh.NewInput().Title(title).Value(&v).Validate(func(in string) error {
		return validate(cmp.Or(strings.TrimSpace(in), def))
	}))
	return cmp.Or(strings.TrimSpace(v), def), err
}

func (s setupFlow) confirm(title string, def bool) (bool, error) {
	v := def
	err := s.run(huh.NewConfirm().Title(title).Value(&v))
	return v, err
}

// askSecret shows a hidden text field for the API key.
func (s setupFlow) askSecret(title string) (string, error) {
	var key string
	err := s.run(huh.NewInput().Title(title).EchoMode(huh.EchoModePassword).Value(&key).Validate(func(in string) error {
		_, err := cleanKey(in)
		return err
	}))
	if err != nil {
		return "", err
	}
	return cleanKey(key)
}

// run shows one field as a form. It returns after the user answers.
func (s setupFlow) run(field huh.Field) error {
	err := huh.NewForm(huh.NewGroup(field)).
		WithInput(s.in).
		WithOutput(s.out).
		WithAccessible(s.accessible).
		Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return errors.New("setup cancelled")
	}
	return err
}

// consoleHost normalizes a console address. It rejects any scheme other than https.
func consoleHost(in string) (string, error) {
	host, err := config.NormalizeHost(in)
	if err == nil && !strings.HasPrefix(host, "https://") {
		err = errors.New("use an https:// address; the API key would be sent unencrypted otherwise")
	}
	return host, err
}

func sameFingerprint(a, b string) bool {
	x, err1 := unifi.ParseFingerprint(a)
	y, err2 := unifi.ParseFingerprint(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

// defaultGateway returns the default route's gateway IP, or "".
func defaultGateway() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		out, err := exec.CommandContext(ctx, "/sbin/route", "-n", "get", "default").Output()
		if err != nil {
			return ""
		}
		for _, line := range strings.Split(string(out), "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(line), ":"); ok && k == "gateway" {
				if ip := net.ParseIP(strings.TrimSpace(v)); ip != nil {
					return ip.String()
				}
			}
		}
	case "linux":
		out, err := exec.CommandContext(ctx, "ip", "route", "show", "default").Output()
		if err != nil {
			return ""
		}
		f := strings.Fields(string(out))
		for i := 0; i+1 < len(f); i++ {
			if f[i] == "via" {
				if ip := net.ParseIP(f[i+1]); ip != nil {
					return ip.String()
				}
			}
		}
	}
	return ""
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " '\"$`\\!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
