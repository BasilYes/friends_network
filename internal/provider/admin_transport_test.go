package provider

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateAdminTransport(t *testing.T) {
	cases := []struct {
		name         string
		addr         string
		tls          *bool
		tlsHosts     []string
		publicURL    string
		wantErr      string
		wantHTTPS    bool
		wantLoopback bool
		wantOrigin   string
	}{
		{
			name:         "default HTTPS on IPv4 loopback",
			addr:         "127.0.0.1:8444",
			wantHTTPS:    true,
			wantLoopback: true,
		},
		{
			name:         "legacy missing key HTTPS on IPv6 loopback",
			addr:         "[::1]:8444",
			wantHTTPS:    true,
			wantLoopback: true,
		},
		{
			name:         "localhost is loopback",
			addr:         "localhost:8444",
			wantHTTPS:    true,
			wantLoopback: true,
		},
		{
			name:         "localhost case insensitive",
			addr:         "LocalHost:8444",
			tls:          boolRef(false),
			wantHTTPS:    false,
			wantLoopback: true,
		},
		{
			name:         "loopback plaintext IPv4 allowed",
			addr:         "127.0.0.1:8444",
			tls:          boolRef(false),
			wantHTTPS:    false,
			wantLoopback: true,
		},
		{
			name:         "loopback plaintext IPv6 allowed",
			addr:         "[::1]:8444",
			tls:          boolRef(false),
			wantHTTPS:    false,
			wantLoopback: true,
		},
		{
			name:         "HTTPS allows wildcard bind",
			addr:         "0.0.0.0:8444",
			wantHTTPS:    true,
			wantLoopback: false,
		},
		{
			name:      "non-loopback plaintext without public URL refused",
			addr:      "192.0.2.10:8444",
			tls:       boolRef(false),
			wantErr:   "non-loopback plaintext requires admin_public_url",
			wantHTTPS: false,
		},
		{
			name:    "non-loopback hostname plaintext refused",
			addr:    "admin.example.test:8444",
			tls:     boolRef(false),
			wantErr: "non-loopback plaintext requires admin_public_url",
		},
		{
			name:    "wildcard IPv4 plaintext refused",
			addr:    "0.0.0.0:8444",
			tls:     boolRef(false),
			wantErr: "non-loopback plaintext requires admin_public_url",
		},
		{
			name:    "wildcard IPv6 plaintext refused",
			addr:    "[::]:8444",
			tls:     boolRef(false),
			wantErr: "non-loopback plaintext requires admin_public_url",
		},
		{
			name:    "empty host plaintext refused",
			addr:    ":8444",
			tls:     boolRef(false),
			wantErr: "non-loopback plaintext requires admin_public_url",
		},
		{
			name:         "non-loopback plaintext with HTTPS proxy accepted",
			addr:         "10.9.0.5:8444",
			tls:          boolRef(false),
			publicURL:    "https://console.example.test",
			wantHTTPS:    false,
			wantLoopback: false,
			wantOrigin:   "https://console.example.test",
		},
		{
			name:         "public URL normalized",
			addr:         "127.0.0.1:8444",
			tls:          boolRef(false),
			publicURL:    "HTTPS://Console.Example.Test:443/",
			wantHTTPS:    false,
			wantLoopback: true,
			wantOrigin:   "https://console.example.test",
		},
		{
			name:         "public URL keeps non-default port",
			addr:         "127.0.0.1:8444",
			tls:          boolRef(false),
			publicURL:    "https://console.example.test:8443/",
			wantHTTPS:    false,
			wantLoopback: true,
			wantOrigin:   "https://console.example.test:8443",
		},
		{
			name:         "public URL rejected when scheme is http",
			addr:         "127.0.0.1:8444",
			publicURL:    "http://console.example.test",
			wantErr:      "scheme must be https",
			wantHTTPS:    true,
			wantLoopback: true,
		},
		{
			name:      "public URL with path rejected",
			addr:      "127.0.0.1:8444",
			tls:       boolRef(false),
			publicURL: "https://console.example.test/admin",
			wantErr:   "path must be empty or /",
		},
		{
			name:      "public URL with query rejected",
			addr:      "127.0.0.1:8444",
			tls:       boolRef(false),
			publicURL: "https://console.example.test?x=1",
			wantErr:   "without query or fragment",
		},
		{
			name:      "public URL with fragment rejected",
			addr:      "127.0.0.1:8444",
			tls:       boolRef(false),
			publicURL: "https://console.example.test/#section",
			wantErr:   "without query or fragment",
		},
		{
			name:      "public URL without host rejected",
			addr:      "127.0.0.1:8444",
			tls:       boolRef(false),
			publicURL: "https://",
			wantErr:   "host is required",
		},
		{
			name:      "public URL relative rejected",
			addr:      "127.0.0.1:8444",
			tls:       boolRef(false),
			publicURL: "/console",
			wantErr:   "scheme must be https",
		},
		{
			name:    "invalid admin_addr rejected",
			addr:    "not-an-address",
			wantErr: "invalid admin_addr",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{
				ProviderName:   "Alice",
				AdminAddr:      tc.addr,
				AdminTLS:       tc.tls,
				AdminTLSHosts:  tc.tlsHosts,
				AdminPublicURL: tc.publicURL,
			}
			got, err := validateAdminTransport(cfg)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("validateAdminTransport() error = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("validateAdminTransport() error = %v", err)
			}
			if got.HTTPS != tc.wantHTTPS || got.Loopback != tc.wantLoopback || got.PublicOrigin != tc.wantOrigin {
				t.Fatalf("validateAdminTransport() = %+v, want HTTPS=%v Loopback=%v PublicOrigin=%q",
					got, tc.wantHTTPS, tc.wantLoopback, tc.wantOrigin)
			}
		})
	}
}

func TestEffectiveOriginHelpers(t *testing.T) {
	cases := []struct {
		name       string
		tls        *bool
		publicURL  string
		host       string
		wantHTTPS  bool
		wantOrigin string
	}{
		{
			name:       "direct HTTPS",
			tls:        boolRef(true),
			host:       "Example.COM:8444",
			wantHTTPS:  true,
			wantOrigin: "https://example.com:8444",
		},
		{
			name:       "direct HTTPS default port",
			tls:        boolRef(true),
			host:       "Example.COM:443",
			wantHTTPS:  true,
			wantOrigin: "https://example.com",
		},
		{
			name:       "loopback plaintext",
			tls:        boolRef(false),
			host:       "EXAMPLE.com:8444",
			wantHTTPS:  false,
			wantOrigin: "http://example.com:8444",
		},
		{
			name:       "loopback plaintext default port",
			tls:        boolRef(false),
			host:       "example.com:80",
			wantHTTPS:  false,
			wantOrigin: "http://example.com",
		},
		{
			name:       "HTTPS reverse proxy overrides request host",
			tls:        boolRef(false),
			publicURL:  "https://Console.Example.Test/",
			host:       "127.0.0.1:8444",
			wantHTTPS:  true,
			wantOrigin: "https://console.example.test",
		},
		{
			name:       "legacy nil tls is direct HTTPS",
			host:       "example.com",
			wantHTTPS:  true,
			wantOrigin: "https://example.com",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := &Server{svc: &Service{cfg: &Config{
				AdminAddr:      "127.0.0.1:8444",
				AdminTLS:       tc.tls,
				AdminPublicURL: tc.publicURL,
			}}}
			if got := srv.effectiveHTTPS(); got != tc.wantHTTPS {
				t.Fatalf("effectiveHTTPS() = %v, want %v", got, tc.wantHTTPS)
			}
			r := httptest.NewRequest("GET", "http://placeholder/", nil)
			r.Host = tc.host
			if got := srv.effectiveOrigin(r); got != tc.wantOrigin {
				t.Fatalf("effectiveOrigin() = %q, want %q", got, tc.wantOrigin)
			}
		})
	}
}
