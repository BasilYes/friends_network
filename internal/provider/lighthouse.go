package provider

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http2"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/claimurl"
	"github.com/basilyes/friends_network/internal/pki"
	"github.com/basilyes/friends_network/internal/tunnel"
)

// TunnelManager maintains outbound HTTP/2 tunnels to registered lighthouses.
type TunnelManager struct {
	svc   *Service
	mu    sync.Mutex
	conns map[string]*providerTunnel
}

type providerTunnel struct {
	mu      sync.Mutex
	lh      LighthouseRecord
	started bool
	ready   chan error
	cancel  context.CancelFunc
	mux     *tunnel.Mux
}

// NewTunnelManager creates a manager bound to a service.
func NewTunnelManager(svc *Service) *TunnelManager {
	return &TunnelManager{svc: svc, conns: map[string]*providerTunnel{}}
}

// StartAll starts reconnecting tunnels for all stored lighthouses and watches
// for registrations made by another process (for example `fnd lighthouse
// claim` running against a live `fnd serve`).
func (tm *TunnelManager) StartAll(ctx context.Context) {
	tm.reconcile(ctx)
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tm.reconcile(ctx)
			}
		}
	}()
}

func (tm *TunnelManager) reconcile(ctx context.Context) {
	lhs, err := tm.svc.store.ListLighthouses(ctx, "")
	if err != nil {
		return
	}
	live := map[string]bool{}
	for _, lh := range lhs {
		live[lh.ID] = true
		tm.Start(lh)
	}
	tm.mu.Lock()
	var stale []string
	for id := range tm.conns {
		if !live[id] {
			stale = append(stale, id)
		}
	}
	tm.mu.Unlock()
	for _, id := range stale {
		tm.NotifyRevoke(id, "provider removed lighthouse registration")
		tm.Remove(id)
	}
}

// Start begins the reconnect loop for a lighthouse.
func (tm *TunnelManager) Start(lh LighthouseRecord) {
	tm.mu.Lock()
	pt := tm.conns[lh.ID]
	if pt == nil {
		pt = &providerTunnel{ready: make(chan error, 1), lh: lh}
		tm.conns[lh.ID] = pt
	} else {
		pt.lh = lh
	}
	if pt.started {
		tm.mu.Unlock()
		return
	}
	pt.started = true
	ctx, cancel := context.WithCancel(context.Background())
	pt.cancel = cancel
	tm.mu.Unlock()
	go tm.loop(ctx, pt)
}

// Ensure starts a tunnel and waits until it is provisioned and ready.
func (tm *TunnelManager) Ensure(ctx context.Context, lh LighthouseRecord) error {
	tm.Start(lh)
	tm.mu.Lock()
	pt := tm.conns[lh.ID]
	tm.mu.Unlock()
	if pt == nil {
		return fmt.Errorf("tunnel was not created")
	}
	select {
	case err := <-pt.ready:
		// Put the result back so concurrent waiters and later callers see it.
		select {
		case pt.ready <- err:
		default:
		}
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Publish ensures a live tunnel and sends one cache update.
func (tm *TunnelManager) Publish(ctx context.Context, lh LighthouseRecord, up *apiv1.CacheUpdate) error {
	if err := tm.Ensure(ctx, lh); err != nil {
		return err
	}
	tm.mu.Lock()
	pt := tm.conns[lh.ID]
	tm.mu.Unlock()
	if pt == nil {
		return fmt.Errorf("tunnel was not created")
	}
	pt.mu.Lock()
	mux := pt.mux
	pt.mu.Unlock()
	if mux == nil {
		return fmt.Errorf("tunnel is not connected")
	}
	return sendCacheUpdate(mux, up)
}

// NotifyRevoke sends a revocation message without waiting for an
// acknowledgement. It is used by the background reconciler.
func (tm *TunnelManager) NotifyRevoke(id, reason string) bool {
	tm.mu.Lock()
	pt := tm.conns[id]
	tm.mu.Unlock()
	if pt == nil {
		return false
	}
	pt.mu.Lock()
	mux := pt.mux
	pt.mu.Unlock()
	if mux == nil {
		return false
	}
	payload, _ := json.Marshal(apiv1.TunnelControl{
		Type:   apiv1.TunnelControlRevoke,
		Revoke: &apiv1.TunnelRevoke{Reason: reason},
	})
	return mux.Notify(payload) == nil
}

// Revoke best-effort notifies a lighthouse that the provider has removed it,
// so the lighthouse closes its transfer port and stops its Nebula instance. It
// reports whether a live local tunnel carried the message.
func (tm *TunnelManager) Revoke(ctx context.Context, id, reason string) bool {
	tm.mu.Lock()
	pt := tm.conns[id]
	tm.mu.Unlock()
	if pt == nil {
		return false
	}
	pt.mu.Lock()
	mux := pt.mux
	pt.mu.Unlock()
	if mux == nil {
		return false
	}
	payload, _ := json.Marshal(apiv1.TunnelControl{
		Type:   apiv1.TunnelControlRevoke,
		Revoke: &apiv1.TunnelRevoke{Reason: reason},
	})
	// Wait for the lighthouse to acknowledge before the caller closes the
	// tunnel; otherwise the revocation frame can race the close.
	_, _ = mux.Control(payload)
	return true
}

// Remove stops and forgets a lighthouse tunnel.
func (tm *TunnelManager) Remove(id string) {
	tm.mu.Lock()
	pt := tm.conns[id]
	delete(tm.conns, id)
	tm.mu.Unlock()
	if pt != nil && pt.cancel != nil {
		pt.cancel()
	}
}

// Close stops all tunnels.
func (tm *TunnelManager) Close() {
	tm.mu.Lock()
	pts := make([]*providerTunnel, 0, len(tm.conns))
	for _, pt := range tm.conns {
		pts = append(pts, pt)
	}
	tm.conns = map[string]*providerTunnel{}
	tm.mu.Unlock()
	for _, pt := range pts {
		if pt.cancel != nil {
			pt.cancel()
		}
	}
}

func (tm *TunnelManager) loop(ctx context.Context, pt *providerTunnel) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := tm.session(ctx, pt)
		if ctx.Err() != nil {
			return
		}
		_ = tm.svc.store.SetLighthouseStatus(context.Background(), pt.lh.ID, "offline")
		select {
		case pt.ready <- err:
		default:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (tm *TunnelManager) session(ctx context.Context, pt *providerTunnel) error {
	lh := pt.lh
	if lh.TunnelAddress == "" {
		return fmt.Errorf("lighthouse %s has no tunnel address", lh.ID)
	}
	sess, err := dialProviderTunnel(ctx, lh.TunnelAddress, lh.TLSPin, tm.svc.cp.TLSCert, lh.NetworkID)
	if err != nil {
		return err
	}
	defer sess.Close()

	mux := tunnel.NewMux(sess.writer, nil, func(id uint64) (io.ReadWriteCloser, error) {
		conn := newRelayConn()
		go tm.svc.handleInviteRelay(ctx, conn, lh)
		return conn, nil
	}, func(payload []byte) ([]byte, error) {
		return tm.svc.handleTunnelControl(ctx, lh.NetworkID, payload)
	})
	done := make(chan error, 1)
	go func() { done <- mux.Run(sess.reader) }()
	pt.mu.Lock()
	pt.mux = mux
	pt.mu.Unlock()

	if err := tm.svc.ensureLighthouseCert(ctx, &lh); err != nil {
		// A renewal failure must not prevent the tunnel from carrying traffic;
		// the existing certificate remains valid until its expiry.
		_ = err
	}
	if fresh, err := tm.svc.store.GetLighthouse(ctx, lh.ID); err == nil {
		lh = *fresh
		pt.lh = lh
	}
	cfg, err := tm.svc.lighthouseConfig(ctx, &lh)
	if err != nil {
		sess.Close()
		return err
	}
	payload, _ := json.Marshal(apiv1.TunnelControl{Type: apiv1.TunnelControlProvision, Provision: cfg})
	resp, err := mux.Control(payload)
	if err != nil {
		sess.Close()
		return err
	}
	var pr apiv1.ProvisionResult
	if err := apiv1.DecodeStrictBytes(resp, &pr); err != nil {
		sess.Close()
		return err
	}
	if !pr.OK {
		sess.Close()
		return fmt.Errorf("lighthouse rejected provisioning: %s", pr.Message)
	}
	if pr.Underlay != "" && (pr.Underlay != lh.UnderlayAddress || pr.UDPPort != lh.UDPPort) {
		if changed, err := tm.svc.store.UpdateLighthouseUnderlay(ctx, lh.ID, pr.Underlay, pr.UDPPort); err == nil && changed {
			_, _ = tm.svc.store.BumpRevision(ctx, lh.NetworkID)
		}
	}
	if err := tm.svc.store.UpdateLighthouseCert(ctx, lh.ID, cfg.CertPEM, cfg.OverlayIPs, cfg.Groups); err != nil {
		sess.Close()
		return err
	}
	_ = tm.svc.store.SetLighthouseStatus(ctx, lh.ID, "ready")
	// A full per-host resync on every connection converges the cache after a
	// missed delta or a lighthouse restart.
	if err := tm.svc.publishSnapshot(ctx, lh, mux); err != nil {
		sess.Close()
		return fmt.Errorf("publish snapshot: %w", err)
	}
	// Signal readiness once.
	select {
	case pt.ready <- nil:
	default:
	}
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			sess.Close()
			return ctx.Err()
		case err := <-done:
			return err
		case <-ticker.C:
			fresh, err := tm.svc.store.GetLighthouse(ctx, lh.ID)
			if err != nil {
				continue
			}
			_ = tm.svc.ensureLighthouseCert(ctx, fresh)
			fresh, err = tm.svc.store.GetLighthouse(ctx, lh.ID)
			if err != nil {
				continue
			}
			pt.lh = *fresh
			cfg, err := tm.svc.lighthouseConfig(ctx, fresh)
			if err != nil {
				continue
			}
			payload, _ := json.Marshal(apiv1.TunnelControl{Type: apiv1.TunnelControlProvision, Provision: cfg})
			_, _ = mux.Control(payload)
		}
	}
}

// providerTunnelSession is a live HTTP/2 CONNECT stream.
type providerTunnelSession struct {
	writer *io.PipeWriter
	reader io.ReadCloser
	resp   *http.Response
	cancel context.CancelFunc
	conn   net.Conn
}

func (s *providerTunnelSession) Close() {
	s.writer.Close()
	s.reader.Close()
	if s.resp != nil {
		s.resp.Body.Close()
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.conn != nil {
		s.conn.Close()
	}
}

func dialProviderTunnel(ctx context.Context, addr, pin string, cert tls.Certificate, networkID string) (*providerTunnelSession, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	cfg := pki.VerifyPinnedConnection(pin, host)
	cfg.Certificates = []tls.Certificate{cert}
	cfg.NextProtos = []string{"h2"}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	tlsConn := tls.Client(raw, cfg)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	tr := &http2.Transport{
		DialTLSContext: func(context.Context, string, string, *tls.Config) (net.Conn, error) {
			return tlsConn, nil
		},
	}
	target := "https://" + addr + "/tunnel"
	pr, pw := io.Pipe()
	req, err := http.NewRequestWithContext(ctx, http.MethodConnect, target, pr)
	if err != nil {
		tlsConn.Close()
		return nil, err
	}
	req.Header.Set(apiv1.HeaderTunnelNetwork, networkID)
	req.Host = addr
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := tr.RoundTrip(req)
	if err != nil {
		pw.Close()
		tlsConn.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		pw.Close()
		tlsConn.Close()
		return nil, fmt.Errorf("tunnel rejected: %s: %s", resp.Status, string(b))
	}
	return &providerTunnelSession{writer: pw, reader: resp.Body, resp: resp, conn: tlsConn}, nil
}

// ClaimLighthouse claims a lighthouse from its claim URL and provisions it.
func (s *Service) ClaimLighthouse(ctx context.Context, networkName, link string) (*LighthouseRecord, error) {
	cu, err := claimurl.Parse(link)
	if err != nil {
		return nil, err
	}
	n, err := s.store.GetNetworkByName(ctx, networkName)
	if err != nil {
		return nil, fmt.Errorf("network %q: %w", networkName, err)
	}
	addr := net.JoinHostPort(cu.Host, fmt.Sprint(cu.Port))
	cfg := pki.VerifyPinnedConnection(cu.PIN, cu.Host)
	cfg.Certificates = []tls.Certificate{s.cp.TLSCert}
	cfg.NextProtos = []string{"h2", "http/1.1"}
	raw, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("connect to lighthouse: %w", err)
	}
	tlsConn := tls.Client(raw, cfg)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, fmt.Errorf("lighthouse TLS pin check: %w", err)
	}
	defer tlsConn.Close()
	reqBody, _ := json.Marshal(apiv1.ClaimRequest{
		APIVersion: apiv1.Version, Code: cu.Code, ProviderID: s.provider.ID,
		ProviderName: s.provider.Name, ControlPlaneFingerprint: s.provider.ControlPlaneFingerprint,
		NetworkID: n.ID, NetworkName: n.Name,
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/claim", bytesReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: &http2.Transport{DialTLSContext: func(context.Context, string, string, *tls.Config) (net.Conn, error) { return tlsConn, nil }}, Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// The error envelope carries the actionable message (for example
		// "invalid claim code"); strict-decoding it into a ClaimResponse
		// would only expose the JSON field mismatch.
		var er apiv1.ErrorResponse
		if derr := apiv1.DecodeStrict(resp.Body, &er); derr == nil && er.Message != "" {
			return nil, fmt.Errorf("claim rejected: %s", er.Message)
		}
		return nil, fmt.Errorf("claim rejected: status %s", resp.Status)
	}
	var cr apiv1.ClaimResponse
	if err := apiv1.DecodeStrict(resp.Body, &cr); err != nil {
		return nil, err
	}
	if cr.Status != apiv1.ClaimStatusApproved {
		return nil, fmt.Errorf("claim %s: %s", cr.Status, cr.Message)
	}
	if cr.TransferEndpoint == nil {
		return nil, fmt.Errorf("lighthouse did not return a transfer endpoint")
	}
	nebPub, err := pki.ParseNebulaPublicPEM([]byte(cr.LighthouseNebulaKey))
	if err != nil {
		return nil, fmt.Errorf("lighthouse Nebula key: %w", err)
	}
	caRec, err := s.store.GetActiveCA(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	ca, err := pki.UnlockCA(caRec.CertPEM, caRec.KeyEnc, s.master)
	if err != nil {
		return nil, err
	}
	addrs, err := s.AllocateLighthouseAddresses(ctx, n)
	if err != nil {
		return nil, err
	}
	groups := []string{"lighthouse"}
	now := s.Now()
	hc, err := ca.Sign("lighthouse-"+SanitizeName(cu.Host), addrs, groups, nebPub, now.Add(-time.Minute), now.Add(s.CertLifetime()))
	if err != nil {
		return nil, err
	}
	id := newID("lh")
	instanceID := cr.LighthouseID
	if instanceID == "" {
		// Older lighthouses omit the instance ID; the local registration key is
		// then the only available wire identity.
		instanceID = id
	}
	rec := LighthouseRecord{
		ID: id, InstanceID: instanceID, NetworkID: n.ID, ProviderID: s.provider.ID,
		IdentityPubKey: cr.LighthouseIdentityKey, TLSPin: cu.PIN, TunnelAddress: addr,
		UnderlayAddress: cr.Underlay, UDPPort: cr.UDPPort,
		NebulaPubKey: cr.LighthouseNebulaKey, CertPEM: hc.CertPEM, NebulaIP: firstIP(addrStrings(addrs)), NebulaIPs: addrStrings(addrs),
		Groups: groups, Status: "claimed", CreatedAt: now,
		TransferAddress: cr.TransferEndpoint.Address,
	}
	// TransferPort is the port from the endpoint address.
	if _, portStr, err := net.SplitHostPort(cr.TransferEndpoint.Address); err == nil {
		fmt.Sscanf(portStr, "%d", &rec.TransferPort)
	}
	// The lighthouse accepted a fresh binding. If the provider already stores a
	// registration for this instance and network, undo the new binding instead of
	// leaving an orphan behind.
	revokeFresh := func() {
		cctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = s.revokeLighthouseRemote(cctx, &rec)
	}
	if existing, lerr := s.store.ListLighthouses(ctx, n.ID); lerr == nil {
		for _, e := range existing {
			if e.InstanceID == instanceID {
				revokeFresh()
				return nil, fmt.Errorf("lighthouse %s is already registered for network %q", instanceID, networkName)
			}
		}
	}
	if err := s.store.CreateLighthouse(ctx, rec); err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			revokeFresh()
			return nil, fmt.Errorf("lighthouse %s is already registered for network %q", instanceID, networkName)
		}
		return nil, err
	}
	_, _ = s.store.BumpRevision(ctx, n.ID)
	_ = s.store.Audit(ctx, "admin", "lighthouse.claim", rec.ID, map[string]any{
		"network": n.Name, "endpoint": rec.TransferAddress, "underlay": rec.UnderlayAddress, "result": "approved",
	})
	// Establish the tunnel and deliver provisioning synchronously.
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := s.tunnels.Ensure(cctx, rec); err != nil {
		return &rec, fmt.Errorf("lighthouse claimed but provisioning failed: %w", err)
	}
	return &rec, nil
}

func firstIP(addrs []string) string {
	if len(addrs) == 0 {
		return ""
	}
	return addrs[0]
}

// RemoveLighthouse revokes a lighthouse locally, closing its endpoint.
func (s *Service) RemoveLighthouse(ctx context.Context, id string) error {
	lh, err := s.store.GetLighthouse(ctx, id)
	if err != nil {
		return err
	}
	sent := s.tunnels.Revoke(ctx, id, "provider revoked lighthouse")
	s.tunnels.Remove(id)
	if !sent {
		// The CLI may run without a live `fnd serve`; dial the lighthouse
		// directly so its transfer port and Nebula instance are still stopped.
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		_ = s.revokeLighthouseRemote(cctx, lh)
		cancel()
	}
	if err := s.store.DeleteLighthouse(ctx, id); err != nil {
		return err
	}
	_, _ = s.store.BumpRevision(ctx, lh.NetworkID)
	_ = s.publishNetwork(ctx, lh.NetworkID)
	_ = s.store.Audit(ctx, "admin", "lighthouse.revoke", id, map[string]any{"endpoint": lh.TransferAddress})
	return nil
}

// revokeLighthouseRemote sends a revoke control message over a one-shot
// provider tunnel when no long-lived tunnel is running in this process.
func (s *Service) revokeLighthouseRemote(ctx context.Context, lh *LighthouseRecord) error {
	if lh.TunnelAddress == "" {
		return fmt.Errorf("lighthouse has no tunnel address")
	}
	sess, err := dialProviderTunnel(ctx, lh.TunnelAddress, lh.TLSPin, s.cp.TLSCert, lh.NetworkID)
	if err != nil {
		return err
	}
	defer sess.Close()
	mux := tunnel.NewMux(sess.writer, nil, nil, nil)
	done := make(chan error, 1)
	go func() { done <- mux.Run(sess.reader) }()
	payload, _ := json.Marshal(apiv1.TunnelControl{
		Type:   apiv1.TunnelControlRevoke,
		Revoke: &apiv1.TunnelRevoke{Reason: "provider revoked lighthouse"},
	})
	_, controlErr := mux.Control(payload)
	sess.Close()
	select {
	case <-done:
	default:
	}
	return controlErr
}

// lighthouseConfig renders the typed provisioning payload for a lighthouse.
func (s *Service) lighthouseConfig(ctx context.Context, lh *LighthouseRecord) (*apiv1.LighthouseConfig, error) {
	n, err := s.store.GetNetwork(ctx, lh.NetworkID)
	if err != nil {
		return nil, err
	}
	bundle, err := s.store.GetTrustBundle(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	blocklist, err := s.store.ListBlocklist(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	endpoints, err := s.store.TransferEndpoints(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	lhs, err := s.store.ListLighthouses(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	var static []apiv1.Lighthouse
	for _, l := range lhs {
		static = append(static, apiv1.Lighthouse{ID: l.InstanceID, OverlayIPs: l.OverlayIPs(), Underlay: l.UnderlayAddress,
			Groups: l.Groups, TransferPort: l.TransferPort})
	}
	return &apiv1.LighthouseConfig{
		APIVersion: apiv1.Version, NetworkID: n.ID, NetworkName: n.Name,
		ProviderID: s.provider.ID, ProviderName: s.provider.Name,
		GroupsCatalog: n.Groups, Groups: lh.Groups, OverlayIPs: lh.OverlayIPs(),
		Underlay: lh.UnderlayAddress, ListenPort: lh.UDPPort, CACertPEM: bundle,
		Blocklist: blocklist, CertPEM: lh.CertPEM, Lighthouses: static, Endpoints: endpoints,
	}, nil
}

func bytesReader(b []byte) io.Reader { return &byteReader{b: b} }

type byteReader struct {
	b []byte
	i int
}

func (r *byteReader) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}
