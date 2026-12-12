// Package unifi is a small HTTP client for the UniFi Network Integration API,
// authenticated with an API key. It returns raw JSON so callers can pass
// responses through unchanged.
package unifi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxResponseBytes = 10 << 20 // 10 MiB
	maxErrorBody     = 2048
)

// Options configures a Client.
type Options struct {
	// BaseURL is the API root, e.g. "https://192.168.1.1/proxy/network/integration".
	// Request paths are appended to it.
	BaseURL string
	// APIKey is sent in the X-API-Key header.
	APIKey string
	// TLSFingerprint pins the server's leaf certificate by SHA-256 (hex, colons
	// optional). Useful for consoles with self-signed certificates: chain and
	// hostname checks are replaced by the pin.
	TLSFingerprint string
	// InsecureSkipVerify disables TLS verification entirely. Prefer TLSFingerprint.
	InsecureSkipVerify bool
	// Timeout per request. Defaults to 30s.
	Timeout time.Duration
	// UserAgent sent with each request.
	UserAgent string
}

// Client calls a UniFi API rooted at a base URL.
type Client struct {
	base      *url.URL
	apiKey    string
	userAgent string
	http      *http.Client
}

// APIError is returned for non-2xx responses.
type APIError struct {
	Method     string
	URL        string
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("unifi: %s %s: HTTP %d", e.Method, e.URL, e.StatusCode)
	if e.Body != "" {
		msg += ": " + e.Body
	}
	return msg
}

// New validates opts and builds a Client.
func New(opts Options) (*Client, error) {
	if opts.BaseURL == "" {
		return nil, errors.New("unifi: base URL is required")
	}
	if opts.APIKey == "" {
		return nil, errors.New("unifi: API key is required")
	}
	base, err := url.Parse(strings.TrimRight(opts.BaseURL, "/"))
	if err != nil {
		return nil, fmt.Errorf("unifi: invalid base URL: %w", err)
	}
	if base.Scheme != "https" && base.Scheme != "http" {
		return nil, fmt.Errorf("unifi: base URL must be http(s), got %q", opts.BaseURL)
	}
	if base.Host == "" {
		return nil, fmt.Errorf("unifi: base URL has no host: %q", opts.BaseURL)
	}

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	switch {
	case opts.TLSFingerprint != "":
		want, err := ParseFingerprint(opts.TLSFingerprint)
		if err != nil {
			return nil, err
		}
		// Chain/hostname verification is replaced by the pin below, which
		// still runs when InsecureSkipVerify is set.
		tlsCfg.InsecureSkipVerify = true
		tlsCfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("unifi: server presented no certificate")
			}
			got := sha256.Sum256(rawCerts[0])
			if !bytes.Equal(got[:], want) {
				return fmt.Errorf("unifi: TLS fingerprint mismatch: server presented %s", hex.EncodeToString(got[:]))
			}
			return nil
		}
	case opts.InsecureSkipVerify:
		tlsCfg.InsecureSkipVerify = true
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsCfg

	timeout := opts.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	ua := opts.UserAgent
	if ua == "" {
		ua = "unifi-mcp"
	}

	return &Client{
		base:      base,
		apiKey:    opts.APIKey,
		userAgent: ua,
		http: &http.Client{
			Timeout:   timeout,
			Transport: transport,
			// Never follow redirects: Go would forward X-API-Key to the new
			// location, and a redirect from these APIs usually means a wrong
			// base path (e.g. a login page) anyway.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// Seg escapes a single path segment (an ID, a name) for use with Do.
func Seg(s string) string { return url.PathEscape(s) }

// Response is a successful API response.
type Response struct {
	Body        []byte
	ContentType string
}

// Do sends a request to base+path. path must start with "/" and have any
// dynamic segments escaped with Seg. body, if non-nil, is sent as JSON.
// It returns the raw response body; an empty 2xx body yields nil.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body any) (json.RawMessage, error) {
	resp, err := c.send(ctx, method, path, query, body, "application/json")
	if err != nil {
		return nil, err
	}
	if len(resp.Body) == 0 {
		return nil, nil
	}
	if !json.Valid(resp.Body) {
		return nil, fmt.Errorf("unifi: %s %s returned non-JSON response: %s", method, path, truncate(string(resp.Body), 200))
	}
	return resp.Body, nil
}

// Fetch sends a request like Do. It accepts a response of any content type.
// It returns the body with its content type.
func (c *Client) Fetch(ctx context.Context, method, path string, query url.Values, body any) (*Response, error) {
	return c.send(ctx, method, path, query, body, "application/json, */*;q=0.8")
}

func (c *Client) send(ctx context.Context, method, path string, query url.Values, body any, accept string) (*Response, error) {
	u := c.base.JoinPath(path)
	if len(query) > 0 {
		u.RawQuery = query.Encode()
	}

	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("unifi: encoding request body: %w", err)
		}
		reqBody = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, u.String(), reqBody)
	if err != nil {
		return nil, fmt.Errorf("unifi: building request: %w", err)
	}
	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", c.userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("unifi: %s %s: %w", method, u.Redacted(), err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("unifi: reading response: %w", err)
	}
	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("unifi: response exceeds %d bytes; narrow the request with limit/filter", maxResponseBytes)
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		apiErr := &APIError{Method: method, URL: u.Redacted(), StatusCode: resp.StatusCode, Body: truncate(string(data), maxErrorBody)}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			apiErr.Body = "redirected to " + resp.Header.Get("Location") + " (check the base URL / path)"
		}
		return nil, apiErr
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "image/") {
		data = bytes.TrimSpace(data)
	}
	return &Response{Body: data, ContentType: ct}, nil
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// ParseFingerprint decodes a SHA-256 certificate fingerprint in hex, with or
// without colons, as printed by openssl.
func ParseFingerprint(s string) ([]byte, error) {
	clean := strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(s))
	b, err := hex.DecodeString(clean)
	if err != nil || len(b) != sha256.Size {
		return nil, fmt.Errorf("unifi: TLS fingerprint must be a SHA-256 hex digest, got %q", s)
	}
	return b, nil
}

// Fingerprint formats the SHA-256 of a DER certificate as colon-separated
// uppercase hex, the form ParseFingerprint and openssl use.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	h := strings.ToUpper(hex.EncodeToString(sum[:]))
	var b strings.Builder
	for i := 0; i < len(h); i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(h[i : i+2])
	}
	return b.String()
}
