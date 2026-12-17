package provider

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func freeAdminPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func waitForAdminTCP(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			c.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("admin listener %s did not open", addr)
}

func runProviderServer(t *testing.T, srv *Server, addr string) func() error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Run(ctx) }()
	waitForAdminTCP(t, addr)
	stopped := false
	stop := func() error {
		if stopped {
			return nil
		}
		stopped = true
		cancel()
		select {
		case err := <-errCh:
			return err
		case <-time.After(5 * time.Second):
			return fmt.Errorf("server did not stop")
		}
	}
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("provider server stop: %v", err)
		}
	})
	return stop
}

func setConfigAdminTLS(t *testing.T, dir string, enabled bool) {
	t.Helper()
	path := Layout(dir).ConfigPath
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AdminTLS = boolRef(enabled)
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
}

func TestServerRunHTTPSByDefault(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	addr := fmt.Sprintf("127.0.0.1:%d", freeAdminPort(t))
	if _, err := Init(ctx, InitOptions{
		Dir: dir, ProviderName: "Alice", AdminPassword: "password123", AdminAddr: addr,
	}); err != nil {
		t.Fatal(err)
	}
	svc, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { svc.Close() })
	srv, err := NewServer(svc)
	if err != nil {
		t.Fatal(err)
	}
	stop := runProviderServer(t, srv, addr)

	rec, err := svc.Store().GetAdminTLSCert(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rec.CertPEM == "" || len(rec.KeyEnc) == 0 || len(rec.SANs) == 0 {
		t.Fatalf("startup did not persist an admin certificate: %+v", rec)
	}

	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", addr, &tls.Config{
		InsecureSkipVerify: true, // self-signed admin test certificate
		MinVersion:         tls.VersionTLS12,
		NextProtos:         []string{"h2"},
	})
	if err != nil {
		t.Fatalf("TLS handshake failed: %v", err)
	}
	state := conn.ConnectionState()
	conn.Close()
	if state.Version < tls.VersionTLS12 {
		t.Fatalf("negotiated TLS version = %x, want >= TLS 1.2", state.Version)
	}
	if state.NegotiatedProtocol != "h2" {
		t.Errorf("negotiated ALPN protocol = %q, want h2", state.NegotiatedProtocol)
	}
	if len(state.PeerCertificates) == 0 {
		t.Fatal("TLS server sent no certificate")
	}
	if err := verifyAdminTestLeaf(state.PeerCertificates[0]); err != nil {
		t.Fatal(err)
	}

	client := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS12,
		}},
		Timeout: 5 * time.Second,
	}
	defer client.CloseIdleConnections()
	resp, err := client.Get("https://" + addr + "/login")
	if err != nil {
		t.Fatalf("HTTPS admin request failed: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /login status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Fatalf("Strict-Transport-Security = %q", got)
	}
	if !strings.Contains(string(body), "Sign in") {
		t.Fatalf("sign-in page body = %q", body)
	}
	if err := stop(); err != nil {
		t.Fatalf("provider server returned %v", err)
	}
}

func verifyAdminTestLeaf(leaf *x509.Certificate) error {
	foundLoopback := false
	for _, ip := range leaf.IPAddresses {
		if ip.String() == "127.0.0.1" {
			foundLoopback = true
		}
	}
	if !foundLoopback {
		return fmt.Errorf("admin certificate SANs %v lack 127.0.0.1", leaf.IPAddresses)
	}
	if !strings.EqualFold(leaf.Subject.CommonName, "Alice") {
		return fmt.Errorf("admin certificate CN = %q, want Alice", leaf.Subject.CommonName)
	}
	return nil
}

func TestServerRunPlainHTTPLoopbackOptOut(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	addr := fmt.Sprintf("127.0.0.1:%d", freeAdminPort(t))
	if _, err := Init(ctx, InitOptions{
		Dir: dir, ProviderName: "Alice", AdminPassword: "password123", AdminAddr: addr,
	}); err != nil {
		t.Fatal(err)
	}
	setConfigAdminTLS(t, dir, false)
	svc, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { svc.Close() })
	srv, err := NewServer(svc)
	if err != nil {
		t.Fatal(err)
	}
	stop := runProviderServer(t, srv, addr)

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + addr + "/login")
	if err != nil {
		t.Fatalf("HTTP admin request failed: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /login status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("loopback plaintext sent HSTS %q", got)
	}
	if !strings.Contains(string(body), "Sign in") {
		t.Fatalf("sign-in page body = %q", body)
	}
	rec, err := svc.Store().GetAdminTLSCert(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rec.CertPEM != "" || len(rec.KeyEnc) != 0 {
		t.Fatalf("plaintext opt-out generated an admin certificate: %+v", rec)
	}
	if err := stop(); err != nil {
		t.Fatalf("provider server returned %v", err)
	}
}

// checkAdminTransport asserts that the admin listener at addr serves the
// configured transport by making a real request and, for plaintext, verifying
// that a TLS handshake is refused.
func checkAdminTransport(t *testing.T, addr string, wantTLS bool) {
	t.Helper()
	tlsConfig := &tls.Config{
		InsecureSkipVerify: true, // self-signed admin test certificate
		MinVersion:         tls.VersionTLS12,
	}
	if wantTLS {
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", addr, tlsConfig)
		if err != nil {
			t.Fatalf("TLS handshake failed: %v", err)
		}
		state := conn.ConnectionState()
		conn.Close()
		if state.Version < tls.VersionTLS12 {
			t.Fatalf("negotiated TLS version = %x, want >= TLS 1.2", state.Version)
		}
		if len(state.PeerCertificates) == 0 {
			t.Fatal("TLS server sent no certificate")
		}
		if err := verifyAdminTestLeaf(state.PeerCertificates[0]); err != nil {
			t.Fatal(err)
		}
		client := &http.Client{
			Transport: &http.Transport{TLSClientConfig: tlsConfig},
			Timeout:   5 * time.Second,
		}
		defer client.CloseIdleConnections()
		resp, err := client.Get("https://" + addr + "/login")
		if err != nil {
			t.Fatalf("HTTPS admin request failed: %v", err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("HTTPS GET /login status = %d", resp.StatusCode)
		}
		if got := resp.Header.Get("Strict-Transport-Security"); got != "max-age=31536000" {
			t.Fatalf("Strict-Transport-Security = %q", got)
		}
		if !strings.Contains(string(body), "Sign in") {
			t.Fatalf("sign-in page body = %q", body)
		}
		return
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + addr + "/login")
	if err != nil {
		t.Fatalf("HTTP admin request failed: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HTTP GET /login status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("plaintext admin listener sent HSTS %q", got)
	}
	if !strings.Contains(string(body), "Sign in") {
		t.Fatalf("sign-in page body = %q", body)
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", addr, tlsConfig)
	if err == nil {
		conn.Close()
		t.Fatal("TLS handshake succeeded on plaintext admin listener")
	}
}

func TestServerRunModeSwitchOnRestart(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name         string
		initialTLS   bool
		restartedTLS bool
	}{
		{name: "HTTPS to HTTP", initialTLS: true, restartedTLS: false},
		{name: "HTTP to HTTPS", initialTLS: false, restartedTLS: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			addr := fmt.Sprintf("127.0.0.1:%d", freeAdminPort(t))
			if _, err := Init(ctx, InitOptions{
				Dir: dir, ProviderName: "Alice", AdminPassword: "password123", AdminAddr: addr,
			}); err != nil {
				t.Fatal(err)
			}
			if !tc.initialTLS {
				setConfigAdminTLS(t, dir, false)
			}

			start := func() (*Service, func() error) {
				svc, err := Open(ctx, dir)
				if err != nil {
					t.Fatal(err)
				}
				srv, err := NewServer(svc)
				if err != nil {
					svc.Close()
					t.Fatal(err)
				}
				return svc, runProviderServer(t, srv, addr)
			}

			svc, stop := start()
			checkAdminTransport(t, addr, tc.initialTLS)
			if err := stop(); err != nil {
				t.Fatalf("first server stop: %v", err)
			}
			if err := svc.Close(); err != nil {
				t.Fatalf("first service close: %v", err)
			}

			setConfigAdminTLS(t, dir, tc.restartedTLS)
			cfg, err := LoadConfig(Layout(dir).ConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.AdminHTTPS() != tc.restartedTLS {
				t.Fatalf("reloaded admin_tls = %v, want %v", cfg.AdminHTTPS(), tc.restartedTLS)
			}

			svc, stop = start()
			checkAdminTransport(t, addr, tc.restartedTLS)
			if err := stop(); err != nil {
				t.Fatalf("restarted server stop: %v", err)
			}
			if err := svc.Close(); err != nil {
				t.Fatalf("restarted service close: %v", err)
			}
		})
	}
}

func TestServerRunNonLoopbackPlaintextWithoutPublicURLFails(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := Init(ctx, InitOptions{
		Dir: dir, ProviderName: "Alice", AdminPassword: "password123", AdminAddr: "0.0.0.0:18444",
	}); err != nil {
		t.Fatal(err)
	}
	setConfigAdminTLS(t, dir, false)
	svc, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { svc.Close() })
	srv, err := NewServer(svc)
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err = srv.Run(runCtx)
	if err == nil {
		t.Fatal("non-loopback plaintext without admin_public_url started")
	}
	if !strings.Contains(err.Error(), "non-loopback plaintext requires admin_public_url") {
		t.Fatalf("startup error = %v", err)
	}
	rec, err := svc.Store().GetAdminTLSCert(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rec.CertPEM != "" || len(rec.KeyEnc) != 0 {
		t.Fatalf("failed startup generated an admin certificate: %+v", rec)
	}
}
