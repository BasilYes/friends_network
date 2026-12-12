package lighthouse

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
	"github.com/basilyes/friends_network/internal/tunnel"
)

// Instance is a running lighthouse.
type Instance struct {
	cfg   *Config
	paths Paths
	state *State

	mu        sync.Mutex
	pending   map[string]*pendingClaim
	tunnels   map[string]*activeTunnel
	listeners map[int]net.Listener
	limiter   *rateLimiter
	replays   *replayCache
	transfers int

	httpSrv  *http.Server
	adminSrv *http.Server
	closed   bool

	systemd       bool
	nebulaMode    string
	child         *childSupervisor
	logf          func(string, ...any)
	warnedSystemd bool
}

type pendingClaim struct {
	ID          string
	Request     apiv1.ClaimRequest
	Fingerprint string
	CreatedAt   time.Time
	decision    chan bool
}

type activeTunnel struct {
	mux      *tunnel.Mux
	stop     chan struct{}
	done     chan struct{}
	previous *activeTunnel
	once     sync.Once
}

func (t *activeTunnel) close() {
	if t == nil {
		return
	}
	t.once.Do(func() {
		if t.stop != nil {
			close(t.stop)
		}
		if t.done != nil {
			close(t.done)
		}
		if t.mux != nil {
			t.mux.CloseAll()
		}
	})
}

func (t *activeTunnel) isClosed() bool {
	if t == nil {
		return true
	}
	if t.done == nil {
		return false
	}
	select {
	case <-t.done:
		return true
	default:
		return false
	}
}

// Open loads an initialized lighthouse instance.
func Open(dir string) (*Instance, error) {
	paths := Layout(dir)
	cfg, err := LoadConfig(paths.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("load lighthouse config: %w", err)
	}
	state, err := LoadState(paths.StatePath)
	if err != nil {
		return nil, fmt.Errorf("load lighthouse state: %w", err)
	}
	if state.Cache == nil {
		state.Cache = &Cache{}
	}
	state.Cache.ensure()
	mode := cfg.NebulaMode
	if mode == "" {
		mode = NebulaModeAuto
	}
	return &Instance{cfg: cfg, paths: paths, state: state,
		pending: map[string]*pendingClaim{}, tunnels: map[string]*activeTunnel{}, listeners: map[int]net.Listener{},
		limiter: newRateLimiter(), replays: newReplayCache(),
		systemd: systemdAvailable(), nebulaMode: mode, logf: logToStderr}, nil
}

// SetNebulaMode overrides the configured supervision mode, normally from the
// --nebula-mode flag.
func (i *Instance) SetNebulaMode(mode string) error {
	if !ValidNebulaMode(mode) {
		return fmt.Errorf("invalid nebula mode %q (want auto, child, or systemd)", mode)
	}
	if mode == "" {
		mode = NebulaModeAuto
	}
	i.nebulaMode = mode
	return nil
}

// Config returns the instance config.
func (i *Instance) Config() *Config { return i.cfg }

// State returns a copy of the instance state.
func (i *Instance) State() State {
	i.mu.Lock()
	defer i.mu.Unlock()
	return *i.state
}

// Run serves the claim/tunnel listener, the admin listener, and transfer
// listeners until ctx is cancelled.
func (i *Instance) Run(ctx context.Context) error {
	cert, err := tls.X509KeyPair([]byte(i.state.TLSCertPEM), []byte(i.state.TLSKeyPEM))
	if err != nil {
		return fmt.Errorf("claim TLS certificate: %w", err)
	}
	claimMux := http.NewServeMux()
	claimMux.HandleFunc("/v1/claim", i.handleClaim)
	claimMux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	claimHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			i.handleTunnel(w, r)
			return
		}
		claimMux.ServeHTTP(w, r)
	})

	ln, err := net.Listen("tcp", i.cfg.ClaimAddr)
	if err != nil {
		return err
	}
	i.httpSrv = &http.Server{
		Handler:           claimHandler,
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
			ClientAuth:   tls.RequestClientCert,
			MinVersion:   tls.VersionTLS13,
			NextProtos:   []string{"h2", "http/1.1"},
		},
	}
	adminMux := http.NewServeMux()
	i.adminRoutes(adminMux)
	adminLn, err := net.Listen("tcp", i.cfg.AdminAddr)
	if err != nil {
		ln.Close()
		return err
	}
	i.adminSrv = &http.Server{Handler: adminMux, ReadHeaderTimeout: 10 * time.Second}

	errCh := make(chan error, 2)
	go func() { errCh <- i.httpSrv.ServeTLS(ln, "", "") }()
	go func() { errCh <- i.adminSrv.Serve(adminLn) }()
	go i.maintenance(ctx)

	// Restore an existing provider binding.
	i.mu.Lock()
	binding := i.state.Provider
	i.mu.Unlock()
	if binding != nil {
		if _, err := i.startTransfer(binding.TransferPort); err != nil {
			return fmt.Errorf("restore transfer listener: %w", err)
		}
		if i.state.Provisioned {
			_ = i.runNebula(ctx, false)
		}
	}
	select {
	case <-ctx.Done():
		i.Close()
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// Close stops listeners and child processes.
func (i *Instance) Close() {
	i.mu.Lock()
	if i.closed {
		i.mu.Unlock()
		return
	}
	i.closed = true
	listeners := i.listeners
	i.listeners = map[int]net.Listener{}
	tunnels := i.tunnels
	i.tunnels = map[string]*activeTunnel{}
	child := i.child
	i.mu.Unlock()
	for _, t := range tunnels {
		t.close()
	}
	for _, ln := range listeners {
		ln.Close()
	}
	if i.httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		i.httpSrv.Shutdown(ctx)
		cancel()
	}
	if i.adminSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		i.adminSrv.Shutdown(ctx)
		cancel()
	}
	if child != nil {
		ctx, cancel := context.WithTimeout(context.Background(), childStopTimeout)
		child.Close(ctx)
		cancel()
	}
}

func (i *Instance) handleClaim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if !i.limiter.allow("claim:"+remoteIP(r.RemoteAddr), i.cfg.ClaimRateLimit, time.Duration(i.cfg.ClaimRateWindowSeconds)*time.Second) {
		i.writeError(w, 429, apiv1.APIError(apiv1.CodeRateLimited, "too many claim attempts; try again later"))
		return
	}
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		i.writeError(w, 401, apiv1.APIError(apiv1.CodeUnauthorized, "provider client certificate is required"))
		return
	}
	fp, err := pki.SPKIFingerprint(r.TLS.PeerCertificates[0])
	if err != nil {
		i.writeError(w, 400, apiv1.APIError(apiv1.CodeBadRequest, err.Error()))
		return
	}
	var req apiv1.ClaimRequest
	if err := apiv1.DecodeStrict(io.LimitReader(r.Body, 1<<20), &req); err != nil {
		i.writeError(w, 400, apiv1.APIError(apiv1.CodeBadRequest, err.Error()))
		return
	}
	if req.APIVersion != apiv1.Version {
		i.writeError(w, 400, apiv1.Incompatible(req.APIVersion))
		return
	}
	i.mu.Lock()
	if i.state.Provider != nil {
		i.mu.Unlock()
		i.writeError(w, 409, apiv1.APIError(apiv1.CodeConflict, "lighthouse is already claimed"))
		return
	}
	if i.state.ClaimCodeHash == "" {
		i.mu.Unlock()
		i.writeError(w, 403, apiv1.APIError(apiv1.CodeForbidden, "no claim code is active; run fnl init again"))
		return
	}
	if ids.HashToken(req.Code) != i.state.ClaimCodeHash {
		i.mu.Unlock()
		i.writeError(w, 403, apiv1.APIError(apiv1.CodeForbidden, "invalid claim code"))
		return
	}
	if time.Now().After(i.state.ClaimCodeExpiry) {
		i.mu.Unlock()
		i.writeError(w, 410, apiv1.APIError(apiv1.CodeExpired, "claim code expired"))
		return
	}
	pc := &pendingClaim{ID: ids.New("claim"), Request: req, Fingerprint: fp, CreatedAt: time.Now(), decision: make(chan bool, 1)}
	if i.cfg.MaxPendingClaims > 0 && len(i.pending) >= i.cfg.MaxPendingClaims {
		i.mu.Unlock()
		i.writeError(w, 429, apiv1.APIError(apiv1.CodeRateLimited, "too many pending claims"))
		return
	}
	i.pending[pc.ID] = pc
	i.mu.Unlock()

	var approved bool
	select {
	case approved = <-pc.decision:
	case <-r.Context().Done():
		i.removePending(pc.ID)
		return
	case <-time.After(5 * time.Minute):
		i.removePending(pc.ID)
		i.writeError(w, 408, apiv1.APIError(apiv1.CodeUnavailable, "operator did not confirm the claim in time"))
		return
	}
	i.removePending(pc.ID)
	if !approved {
		i.writeError(w, 403, apiv1.APIError(apiv1.CodeForbidden, "claim rejected by lighthouse operator"))
		return
	}
	i.mu.Lock()
	binding := i.state.Provider
	i.mu.Unlock()
	if binding == nil {
		i.writeError(w, 500, apiv1.APIError(apiv1.CodeInternal, "claim approval lost its binding"))
		return
	}
	resp := apiv1.ClaimResponse{
		Status: apiv1.ClaimStatusApproved, ClaimID: binding.ClaimID, LighthouseID: i.state.InstanceID,
		LighthouseName: i.state.Name, LighthouseIdentityKey: i.state.IdentityPubKey,
		LighthouseNebulaKey: i.state.NebulaPubKey,
		TransferEndpoint: &apiv1.TransferEndpoint{LighthouseID: i.state.InstanceID, Address: binding.TransferAddress,
			NebulaUnderlay: i.underlay()},
		Underlay: i.underlay(), UDPPort: i.cfg.UDPPort,
	}
	i.writeJSON(w, 200, resp)
}

func (i *Instance) underlay() string {
	return net.JoinHostPort(i.cfg.PublicHost, fmt.Sprint(i.cfg.UDPPort))
}

func (i *Instance) removePending(id string) {
	i.mu.Lock()
	delete(i.pending, id)
	i.mu.Unlock()
}

// approvePending approves a pending claim and allocates a transfer port.
func (i *Instance) approvePending(id string) error {
	i.mu.Lock()
	pc := i.pending[id]
	if pc == nil {
		i.mu.Unlock()
		return fmt.Errorf("pending claim %q not found", id)
	}
	if i.state.Provider != nil {
		i.mu.Unlock()
		return fmt.Errorf("lighthouse is already claimed")
	}
	i.mu.Unlock()
	port, err := i.allocateTransferPort()
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(i.cfg.PublicHost, fmt.Sprint(port))
	i.mu.Lock()
	i.state.Provider = &ProviderBinding{
		ProviderID: pc.Request.ProviderID, ProviderName: pc.Request.ProviderName,
		NetworkID: pc.Request.NetworkID, NetworkName: pc.Request.NetworkName,
		ControlPlaneFingerprint: pc.Fingerprint, TransferPort: port,
		TransferAddress: addr, ApprovedAt: time.Now(), ClaimID: pc.ID,
	}
	i.state.ClaimCodeHash = ""
	i.state.ClaimCodeExpiry = time.Time{}
	err = SaveState(i.paths.StatePath, i.state)
	i.mu.Unlock()
	if err != nil {
		return err
	}
	if _, err := i.startTransfer(port); err != nil {
		return err
	}
	pc.decision <- true
	return nil
}

func (i *Instance) rejectPending(id string) error {
	i.mu.Lock()
	pc := i.pending[id]
	if pc == nil {
		i.mu.Unlock()
		return fmt.Errorf("pending claim %q not found", id)
	}
	i.state.ClaimCodeHash = ""
	i.state.ClaimCodeExpiry = time.Time{}
	err := SaveState(i.paths.StatePath, i.state)
	i.mu.Unlock()
	if err != nil {
		return err
	}
	pc.decision <- false
	return nil
}

// allocateTransferPort reserves a free port in the configured range.
func (i *Instance) allocateTransferPort() (int, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for p := i.cfg.TransferPortStart; p <= i.cfg.TransferPortEnd; p++ {
		if _, used := i.listeners[p]; used {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
		if err != nil {
			continue
		}
		i.listeners[p] = ln
		go i.acceptTransfer(p, ln)
		return p, nil
	}
	return 0, fmt.Errorf("no free transfer port in range %d-%d", i.cfg.TransferPortStart, i.cfg.TransferPortEnd)
}

// startTransfer starts a listener for a persisted port if not already running.
func (i *Instance) startTransfer(port int) (net.Listener, error) {
	i.mu.Lock()
	if ln, ok := i.listeners[port]; ok {
		i.mu.Unlock()
		return ln, nil
	}
	i.mu.Unlock()
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, err
	}
	i.mu.Lock()
	i.listeners[port] = ln
	i.mu.Unlock()
	go i.acceptTransfer(port, ln)
	return ln, nil
}

func (i *Instance) acceptTransfer(port int, ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		if !i.acquireTransfer() {
			conn.Close()
			continue
		}
		go i.handleHostConn(&trackedConn{Conn: conn, release: i.releaseTransfer})
	}
}

func (i *Instance) acquireTransfer() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.cfg.MaxTransferConnections > 0 && i.transfers >= i.cfg.MaxTransferConnections {
		return false
	}
	i.transfers++
	return true
}

func (i *Instance) releaseTransfer() {
	i.mu.Lock()
	if i.transfers > 0 {
		i.transfers--
	}
	i.mu.Unlock()
}

type trackedConn struct {
	net.Conn
	release func()
	once    sync.Once
}

func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

func (i *Instance) handleTunnel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		http.Error(w, "client certificate required", 401)
		return
	}
	fp, err := pki.SPKIFingerprint(r.TLS.PeerCertificates[0])
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	i.mu.Lock()
	binding := i.state.Provider
	i.mu.Unlock()
	if binding == nil || binding.ControlPlaneFingerprint != fp {
		http.Error(w, "provider is not enrolled", 403)
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.EnableFullDuplex()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(200)
	_ = rc.Flush()

	mux := tunnel.NewMux(w, rc.Flush, nil, func(payload []byte) ([]byte, error) {
		return i.handleControl(payload)
	})
	at := &activeTunnel{mux: mux, stop: make(chan struct{}), done: make(chan struct{})}
	i.mu.Lock()
	old := i.tunnels[binding.ProviderID]
	at.previous = old
	i.tunnels[binding.ProviderID] = at
	i.mu.Unlock()
	if old != nil {
		// A short-lived CLI process may open its own tunnel to publish an
		// invite. Keep the long-lived tunnel alive while the new one proves it
		// stays connected, so the provider is not briefly unreachable.
		go func() {
			time.Sleep(5 * time.Second)
			i.mu.Lock()
			stillCurrent := i.tunnels[binding.ProviderID] == at
			i.mu.Unlock()
			if stillCurrent {
				old.close()
			}
		}()
	}
	defer func() {
		i.mu.Lock()
		if i.tunnels[binding.ProviderID] == at {
			if at.previous != nil && !at.previous.isClosed() {
				i.tunnels[binding.ProviderID] = at.previous
			} else {
				delete(i.tunnels, binding.ProviderID)
			}
		}
		i.mu.Unlock()
		at.close()
	}()
	done := make(chan error, 1)
	go func() { done <- mux.Run(r.Body) }()
	// Deliver observations batched while the provider was disconnected.
	go i.reportObservations(context.Background())
	select {
	case <-at.stop:
	case <-done:
	}
}

func (i *Instance) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (i *Instance) writeError(w http.ResponseWriter, status int, e apiv1.ErrorResponse) {
	i.writeJSON(w, status, e)
}
