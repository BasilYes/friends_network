package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/pki"
	"github.com/basilyes/friends_network/internal/signing"
)

// ProviderClient talks to one provider through its transfer endpoints.
type ProviderClient struct {
	ProviderID string
	PIN        string
	Endpoints  []apiv1.TransferEndpoint
	DeviceKey  ed25519.PrivateKey
	Timeout    time.Duration
	// UsedEndpoint records the endpoint of the last successful request.
	UsedEndpoint string
}

// NewProviderClient builds a client from an invite.
func NewProviderClient(inv *apiv1.Invite, key ed25519.PrivateKey) *ProviderClient {
	return &ProviderClient{
		ProviderID: inv.ProviderID, PIN: inv.ControlPlaneFingerprint,
		Endpoints: inv.TransferEndpoints, DeviceKey: key, Timeout: 30 * time.Second,
	}
}

func (c *ProviderClient) deviceKeyHeader() string {
	return signing.PublicKeyHeader(c.DeviceKey.Public().(ed25519.PublicKey))
}

// do performs a signed (or unauthenticated enrollment) request with ordered
// endpoint failover.
func (c *ProviderClient) do(ctx context.Context, method, path string, reqBody []byte, signed bool) ([]byte, error) {
	if len(c.Endpoints) == 0 {
		return nil, fmt.Errorf("provider advertises no transfer endpoints")
	}
	var errs []string
	for _, ep := range c.Endpoints {
		b, err := c.doEndpoint(ctx, ep, method, path, reqBody, signed)
		if err == nil {
			c.UsedEndpoint = ep.Address
			return b, nil
		}
		errs = append(errs, ep.Address+": "+err.Error())
	}
	return nil, fmt.Errorf("provider unreachable through every transfer endpoint: %s", strings.Join(errs, "; "))
}

func (c *ProviderClient) doEndpoint(ctx context.Context, ep apiv1.TransferEndpoint, method, path string, reqBody []byte, signed bool) ([]byte, error) {
	host, _, err := net.SplitHostPort(ep.Address)
	if err != nil {
		return nil, err
	}
	cfg := pki.VerifyPinnedConnection(c.PIN, host)
	cfg.NextProtos = []string{"http/1.1"}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp", ep.Address)
	if err != nil {
		return nil, err
	}
	tlsConn := tls.Client(raw, cfg)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, fmt.Errorf("control-plane pin check: %w", err)
	}
	tr := &http.Transport{
		DialTLSContext:    func(context.Context, string, string) (net.Conn, error) { return tlsConn, nil },
		DisableKeepAlives: true,
	}
	client := &http.Client{Transport: tr, Timeout: c.Timeout}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+ep.Address+path, bytes.NewReader(reqBody))
	if err != nil {
		tlsConn.Close()
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(apiv1.HeaderAPIVersion, apiv1.Version)
	if signed {
		for k, v := range signing.Headers(c.DeviceKey, c.ProviderID, c.deviceKeyHeader(), method, path, reqBody, time.Now()) {
			req.Header[k] = v
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		tlsConn.Close()
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		var e apiv1.ErrorResponse
		if json.Unmarshal(b, &e) == nil && e.Code != "" {
			return nil, e
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return b, nil
}

// Enroll redeems an invite and returns the initial state.
func (c *ProviderClient) Enroll(ctx context.Context, inv *apiv1.Invite, device apiv1.DeviceInfo, nebulaPublicPEM string, existingPrefixes, conflictingRoutes []string) (*apiv1.State, error) {
	req := apiv1.EnrollmentRequest{
		APIVersion: apiv1.Version, NetworkID: inv.NetworkID, Token: inv.Token,
		Device: device, NebulaPublicKey: nebulaPublicPEM, DevicePublicKey: c.deviceKeyHeader(),
		ProposedName: inv.ProposedName, ProposedGroups: inv.ProposedGroups,
		ExistingPrefixes: existingPrefixes, ConflictingRoutes: conflictingRoutes,
		ExposureHints: inv.ExposureHints,
	}
	body, _ := json.Marshal(req)
	b, err := c.do(ctx, http.MethodPost, "/v1/enroll", body, false)
	if err != nil {
		return nil, err
	}
	var out apiv1.EnrollmentResponse
	if err := apiv1.DecodeStrictBytes(b, &out); err != nil {
		return nil, err
	}
	if err := c.verifyState(inv, &out.State); err != nil {
		return nil, err
	}
	return &out.State, nil
}

func (c *ProviderClient) verifyState(inv *apiv1.Invite, st *apiv1.State) error {
	if st.ProviderID != inv.ProviderID {
		return fmt.Errorf("provider ID mismatch: got %q want %q", st.ProviderID, inv.ProviderID)
	}
	if st.NetworkID != inv.NetworkID {
		return fmt.Errorf("network ID mismatch: got %q want %q", st.NetworkID, inv.NetworkID)
	}
	if st.ControlPlaneFingerprint != inv.ControlPlaneFingerprint {
		return fmt.Errorf("control-plane fingerprint mismatch: got %q want %q", st.ControlPlaneFingerprint, inv.ControlPlaneFingerprint)
	}
	if inv.CAFingerprint != "" {
		found := false
		for _, pemBlock := range st.Membership.CABundlePEM {
			c, err := pki.ParseCertificate([]byte(pemBlock))
			if err != nil {
				return err
			}
			fp, err := c.Fingerprint()
			if err != nil {
				return err
			}
			if fp == inv.CAFingerprint {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("CA fingerprint mismatch: no CA in the trust bundle matches %s", inv.CAFingerprint)
		}
	}
	// Verify that the membership certificate is signed by a supplied CA.
	cert, err := pki.ParseCertificate([]byte(st.Membership.CertPEM))
	if err != nil {
		return err
	}
	ok := false
	for _, pemBlock := range st.Membership.CABundlePEM {
		ca, err := pki.ParseCertificate([]byte(pemBlock))
		if err != nil {
			return err
		}
		if cert.CheckSignature(ca.PublicKey()) {
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("membership certificate is not signed by the provider's CA")
	}
	return nil
}

// FetchState polls the current state.
func (c *ProviderClient) FetchState(ctx context.Context, networkID string) (*apiv1.State, error) {
	body, _ := json.Marshal(map[string]string{"network_id": networkID})
	b, err := c.do(ctx, http.MethodPost, "/v1/state", body, true)
	if err != nil {
		return nil, err
	}
	var out apiv1.StateResponse
	if err := apiv1.DecodeStrictBytes(b, &out); err != nil {
		return nil, err
	}
	return &out.State, nil
}

// Renew requests a new certificate for the same identity.
func (c *ProviderClient) Renew(ctx context.Context, networkID string, expired bool) (*apiv1.State, error) {
	body, _ := json.Marshal(apiv1.RenewalRequest{APIVersion: apiv1.Version, NetworkID: networkID, Expired: expired})
	b, err := c.do(ctx, http.MethodPost, "/v1/renew", body, true)
	if err != nil {
		return nil, err
	}
	var out apiv1.RenewalResponse
	if err := apiv1.DecodeStrictBytes(b, &out); err != nil {
		return nil, err
	}
	return &out.State, nil
}

// ReportHealth sends a health report.
func (c *ProviderClient) ReportHealth(ctx context.Context, req apiv1.HealthRequest) (*apiv1.HealthResponse, error) {
	body, _ := json.Marshal(req)
	b, err := c.do(ctx, http.MethodPost, "/v1/health", body, true)
	if err != nil {
		return nil, err
	}
	var out apiv1.HealthResponse
	if err := apiv1.DecodeStrictBytes(b, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
