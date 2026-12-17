package provider

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// adminTransport is the validated admin listener transport.
type adminTransport struct {
	HTTPS        bool
	Loopback     bool
	PublicOrigin string
}

// validateAdminTransport checks the configured admin bind and public URL before
// the listener is opened. Plain HTTP is allowed only on a loopback bind or when
// admin_public_url identifies an HTTPS reverse proxy in front of the provider.
func validateAdminTransport(cfg *Config) (adminTransport, error) {
	host, _, err := net.SplitHostPort(cfg.AdminAddr)
	if err != nil {
		return adminTransport{}, fmt.Errorf("invalid admin_addr %q: %w", cfg.AdminAddr, err)
	}
	loopback := isLoopbackAdminHost(host)
	publicOrigin, err := normalizeAdminPublicURL(cfg.AdminPublicURL)
	if err != nil {
		return adminTransport{}, err
	}
	https := cfg.AdminHTTPS()
	if !https && !loopback && publicOrigin == "" {
		return adminTransport{}, fmt.Errorf("admin_tls is disabled and admin_addr %q is not loopback: non-loopback plaintext requires admin_public_url to be an https:// origin (or enable admin_tls)", cfg.AdminAddr)
	}
	return adminTransport{HTTPS: https, Loopback: loopback, PublicOrigin: publicOrigin}, nil
}

// isLoopbackAdminHost classifies an admin bind host. Only the hostname
// localhost and loopback IP literals count as loopback; wildcard, empty, and
// non-loopback hostnames or addresses do not.
func isLoopbackAdminHost(host string) bool {
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// normalizeAdminPublicURL validates admin_public_url and returns its canonical
// scheme://host form. An empty value is valid and means no configured public
// origin.
func normalizeAdminPublicURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if strings.ContainsAny(raw, "?#") {
		return "", fmt.Errorf("invalid admin_public_url %q: must be an absolute https:// origin without query or fragment", raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid admin_public_url %q: must be an absolute https:// origin: %w", raw, err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", fmt.Errorf("invalid admin_public_url %q: scheme must be https", raw)
	}
	if u.Opaque != "" || u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("invalid admin_public_url %q: host is required", raw)
	}
	if u.User != nil {
		return "", fmt.Errorf("invalid admin_public_url %q: userinfo is not allowed", raw)
	}
	if u.Path != "" && u.Path != "/" {
		return "", fmt.Errorf("invalid admin_public_url %q: path must be empty or /", raw)
	}
	return canonicalOrigin("https", u.Host), nil
}

// canonicalOrigin lowercases the scheme and host and drops default ports so
// configured and browser-supplied origins compare consistently.
func canonicalOrigin(scheme, host string) string {
	scheme = strings.ToLower(scheme)
	host = strings.ToLower(host)
	if h, p, err := net.SplitHostPort(host); err == nil {
		if (scheme == "https" && p == "443") || (scheme == "http" && p == "80") {
			host = h
			if strings.Contains(h, ":") {
				host = "[" + h + "]"
			}
		}
	}
	return scheme + "://" + host
}

// normalizeOriginHeader parses an Origin header value into a canonical origin.
// It rejects opaque values and non-origin URLs.
func normalizeOriginHeader(raw string) (string, bool) {
	if raw == "" || strings.EqualFold(raw, "null") {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Host == "" || u.Hostname() == "" {
		return "", false
	}
	if u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	return canonicalOrigin(scheme, u.Host), true
}

// adminPublicOrigin returns the normalized configured public origin, or empty
// when admin_public_url is unset or invalid.
func (s *Server) adminPublicOrigin() string {
	origin, err := normalizeAdminPublicURL(s.svc.Config().AdminPublicURL)
	if err != nil {
		return ""
	}
	return origin
}

// effectiveHTTPS reports whether responses and cookies are served over an
// effective HTTPS connection: provider TLS or an https:// admin_public_url.
func (s *Server) effectiveHTTPS() bool {
	return s.svc.Config().AdminHTTPS() || s.adminPublicOrigin() != ""
}

// effectiveOrigin returns the console origin expected on state-changing
// requests: the configured admin_public_url when set, otherwise the effective
// scheme plus the request Host. Proxy headers are deliberately not consulted.
func (s *Server) effectiveOrigin(r *http.Request) string {
	if origin := s.adminPublicOrigin(); origin != "" {
		return origin
	}
	scheme := "http"
	if s.svc.Config().AdminHTTPS() {
		scheme = "https"
	}
	return canonicalOrigin(scheme, r.Host)
}
