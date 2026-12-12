package unifi

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"
)

// DefaultBasePath is the Integration API prefix on a UniFi OS console.
// A self-hosted Network Application serves it at /integration instead.
const DefaultBasePath = "/proxy/network/integration"

// ProtectBasePath is the UniFi Protect Integration API prefix on a UniFi OS console.
const ProtectBasePath = "/proxy/protect/integration"

// BaseURL joins a console address and API prefix into a client BaseURL,
// e.g. "10.0.20.1", "" → "https://10.0.20.1/proxy/network/integration".
func BaseURL(host, basePath string) string {
	host = strings.TrimRight(strings.TrimSpace(host), "/")
	if host != "" && !strings.Contains(host, "://") {
		host = "https://" + host
	}
	basePath = strings.TrimSpace(basePath)
	if basePath == "" {
		basePath = DefaultBasePath
	}
	if !strings.HasPrefix(basePath, "/") {
		basePath = "/" + basePath
	}
	return host + strings.TrimRight(basePath, "/")
}

// InspectCertificate connects to a console address (https://host[:port]) and
// reports whether its certificate verifies against the system roots. If it
// doesn't, the leaf certificate is returned so the caller can pin it.
func InspectCertificate(host string, timeout time.Duration) (trusted bool, leaf *x509.Certificate, err error) {
	u, err := url.Parse(host)
	if err != nil {
		return false, nil, err
	}
	addr := u.Host
	if u.Port() == "" {
		addr = net.JoinHostPort(u.Hostname(), "443")
	}
	d := &net.Dialer{Timeout: timeout}
	conn, err := tls.DialWithDialer(d, "tcp", addr, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
	if err == nil {
		conn.Close()
		return true, nil, nil
	}
	var verr *tls.CertificateVerificationError
	if !errors.As(err, &verr) {
		return false, nil, err
	}
	if len(verr.UnverifiedCertificates) == 0 {
		return false, nil, errors.New("the console sent no certificate")
	}
	return false, verr.UnverifiedCertificates[0], nil
}
