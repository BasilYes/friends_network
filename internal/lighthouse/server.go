package lighthouse

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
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

	mu          sync.Mutex
	pending     map[string]*pendingClaim
	tunnels     map[string]*activeTunnel
	listeners   map[int]*transferListener
	children    map[string]*childSupervisor
	limiter     *rateLimiter
	replays     *replayCache
	transfers   int
	claimLogged bool

	httpSrv  *http.Server
	adminSrv *http.Server
	closed   bool

	systemd       bool
	nebulaMode    string
	logf          func(string, ...any)
	warnedSystemd bool
}

// transferListener is one public transfer port and the binding it serves.
type transferListener struct {
	ln        net.Listener
	bindingID string
}

// pendingClaim is a claim awaiting operator approval.
type pendingClaim struct {
	ID          string
	Request     apiv1.ClaimRequest
	Fingerprint string
	CreatedAt   time.Time
	decision    chan claimDecision
}

// claimDecision carries the operator's answer and the binding it created.
type claimDecision struct {
	approved  bool
	bindingID string
	err       error
}

type activeTunnel struct {
	mux      *tunnel.Mux
	stop     chan struct{}
	done     chan struct{}
	previous *activeTunnel
	once     sync.Once
}

var errDuplicateNetwork = errors.New("network is already bound to this lighthouse")
var errNoUDPPort = errors.New("no free UDP port in the configured range")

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

// Open loads an initialized lighthouse instance for local commands and
// migrates a legacy single-binding state into the binding model. It never
// creates state or keys.
func Open(dir string) (*Instance, error) {
	return openInstance(dir, false)
}

// OpenOrInitialize is the serve path: it loads config.json, creates missing
// state.json atomically on first run, and opens the instance. It never writes
// config.json and never generates a claim code.
func OpenOrInitialize(dir string) (*Instance, error) {
	return openInstance(dir, true)
}

func openInstance(dir string, initialize bool) (*Instance, error) {
	paths := Layout(dir)
	cfg, err := LoadConfig(paths.ConfigPath)
	if err != nil {
		return nil, err
	}
	var state *State
	if initialize {
		state, err = ensureState(paths, cfg)
	} else {
		state, err = loadExistingState(paths)
	}
	if err != nil {
		return nil, err
	}
	mode := cfg.NebulaMode
	if mode == "" {
		mode = NebulaModeAuto
	}
	i := &Instance{cfg: cfg, paths: paths, state: state,
		pending: map[string]*pendingClaim{}, tunnels: map[string]*activeTunnel{},
		listeners: map[int]*transferListener{}, children: map[string]*childSupervisor{},
		limiter: newRateLimiter(), replays: newReplayCache(),
		systemd: systemdAvailable(), nebulaMode: mode, logf: logToStderr}
	if err := i.migrateLegacyState(); err != nil {
		return nil, err
	}
	for _, b := range i.state.Bindings {
		b.ensureCache()
	}
	return i, nil
}

// ensureState loads existing state or atomically creates only state.json when
// it is absent.
func ensureState(paths Paths, cfg *Config) (*State, error) {
	state, err := LoadState(paths.StatePath)
	if err == nil {
		return state, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("load lighthouse state %s: %w", paths.StatePath, err)
	}
	state, err = newState(cfg)
	if err != nil {
		return nil, err
	}
	if err := saveStateNew(paths.StatePath, state); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return LoadState(paths.StatePath)
		}
		return nil, fmt.Errorf("save lighthouse state %s: %w", paths.StatePath, err)
	}
	return state, nil
}

// loadExistingState returns an actionable not-initialized error instead of
// creating files for commands other than serve.
func loadExistingState(paths Paths) (*State, error) {
	state, err := LoadState(paths.StatePath)
	if err == nil {
		return state, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("lighthouse instance at %s is not initialized; start `fnl serve` to create state", paths.Dir)
	}
	return nil, fmt.Errorf("load lighthouse state %s: %w", paths.StatePath, err)
}

// migrateLegacyState converts the pre-binding Provider/Provisioned/Cache fields
// into one binding and moves the legacy nebula/ directory under it.
func (i *Instance) migrateLegacyState() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(i.state.Bindings) > 0 {
		if i.state.Provider != nil || i.state.Cache != nil || i.state.Provisioned || !i.state.LastProvision.IsZero() {
			i.state.Provider = nil
			i.state.Cache = nil
			i.state.Provisioned = false
			i.state.LastProvision = time.Time{}
			return SaveState(i.paths.StatePath, i.state)
		}
		return nil
	}
	if i.state.Provider == nil {
		if i.state.Cache != nil {
			// An unbound legacy cache carries no provider data and is dropped.
			i.state.Cache = nil
			return SaveState(i.paths.StatePath, i.state)
		}
		return nil
	}
	b := i.state.Provider
	if b.ID == "" {
		b.ID = i.state.InstanceID
	}
	if b.UDPPort == 0 {
		if i.cfg.UDPPort != 0 {
			b.UDPPort = i.cfg.UDPPort
		} else {
			b.UDPPort = i.cfg.UDPPortStart
		}
	}
	b.Provisioned = i.state.Provisioned
	b.LastProvision = i.state.LastProvision
	b.Cache = i.state.Cache
	b.ensureCache()
	i.state.Bindings = append(i.state.Bindings, b)
	i.state.Provider = nil
	i.state.Provisioned = false
	i.state.LastProvision = time.Time{}
	i.state.Cache = nil
	migrateNebulaDir(i.paths.ConfigDir, b.ID, i.logf)
	return SaveState(i.paths.StatePath, i.state)
}

// migrateNebulaDir moves a legacy nebula/ directory into nebula/<binding>/.
func migrateNebulaDir(configDir, bindingID string, logf func(string, ...any)) {
	if bindingID == "" {
		return
	}
	legacyConfig := filepath.Join(configDir, "config.yml")
	if _, err := os.Stat(legacyConfig); err != nil {
		return
	}
	target := filepath.Join(configDir, bindingID)
	if err := os.MkdirAll(target, 0o700); err != nil {
		if logf != nil {
			logf("migrate nebula directory: %v", err)
		}
		return
	}
	for _, name := range []string{"config.yml", "ca.crt", "host.crt", "host.key", "blocklist.txt"} {
		src := filepath.Join(configDir, name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		dst := filepath.Join(target, name)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := os.Rename(src, dst); err != nil && logf != nil {
			logf("migrate nebula file %s: %v", name, err)
		}
	}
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

// Bindings returns a copy of the current binding list.
func (i *Instance) Bindings() []ProviderBinding {
	i.mu.Lock()
	defer i.mu.Unlock()
	out := make([]ProviderBinding, 0, len(i.state.Bindings))
	for _, b := range i.state.Bindings {
		out = append(out, *b)
	}
	return out
}

// bindingByID returns a copy of one binding.
func (i *Instance) bindingByID(id string) *ProviderBinding {
	i.mu.Lock()
	defer i.mu.Unlock()
	b := i.bindingByIDLocked(id)
	if b == nil {
		return nil
	}
	cp := *b
	return &cp
}

func (i *Instance) bindingByIDLocked(id string) *ProviderBinding {
	for _, b := range i.state.Bindings {
		if b.ID == id {
			return b
		}
	}
	return nil
}

func (i *Instance) bindingByNetworkLocked(networkID string) *ProviderBinding {
	for _, b := range i.state.Bindings {
		if b.NetworkID == networkID {
			return b
		}
	}
	return nil
}

func (i *Instance) bindingByPortLocked(port int) *ProviderBinding {
	for _, b := range i.state.Bindings {
		if b.TransferPort == port {
			return b
		}
	}
	return nil
}

// underlay returns a binding's public Nebula underlay address.
func (i *Instance) underlay(b *ProviderBinding) string {
	return net.JoinHostPort(i.cfg.PublicHost, fmt.Sprint(b.UDPPort))
}

// bindingDir returns the per-binding Nebula configuration directory.
func (i *Instance) bindingDir(id string) string {
	return filepath.Join(i.paths.ConfigDir, id)
}

// Run serves the claim/tunnel listener, the admin listener, and every binding's
// transfer listener and Nebula process until ctx is cancelled.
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

	// Restore every binding. One binding's failure must not keep the others
	// from serving.
	for _, b := range i.Bindings() {
		bb := b
		if _, err := i.startTransfer(&bb); err != nil {
			i.logf("binding %s: restore transfer listener on port %d: %v", bb.ID, bb.TransferPort, err)
			continue
		}
		if bb.Provisioned {
			if err := i.runNebula(ctx, &bb, false); err != nil {
				i.logf("binding %s: restore nebula: %v", bb.ID, err)
			}
		}
	}
	i.logClaimGuidance()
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
	i.listeners = map[int]*transferListener{}
	tunnels := i.tunnels
	i.tunnels = map[string]*activeTunnel{}
	children := i.children
	i.children = map[string]*childSupervisor{}
	i.mu.Unlock()
	for _, t := range tunnels {
		t.close()
	}
	for _, ln := range listeners {
		ln.ln.Close()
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
	for _, child := range children {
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
	if err := i.checkClaimCodeLocked(req.Code); err != nil {
		i.mu.Unlock()
		i.writeError(w, err.status, err.err)
		return
	}
	if i.bindingByNetworkLocked(req.NetworkID) != nil {
		i.mu.Unlock()
		i.writeError(w, 409, apiv1.APIError(apiv1.CodeConflict, errDuplicateNetwork.Error()))
		return
	}
	if i.cfg.ClaimRequireApproval {
		if i.cfg.MaxPendingClaims > 0 && len(i.pending) >= i.cfg.MaxPendingClaims {
			i.mu.Unlock()
			i.writeError(w, 429, apiv1.APIError(apiv1.CodeRateLimited, "too many pending claims"))
			return
		}
		pc := &pendingClaim{ID: ids.New("claim"), Request: req, Fingerprint: fp, CreatedAt: time.Now(), decision: make(chan claimDecision, 1)}
		i.pending[pc.ID] = pc
		i.mu.Unlock()

		var decision claimDecision
		select {
		case decision = <-pc.decision:
		case <-r.Context().Done():
			i.removePending(pc.ID)
			return
		case <-time.After(5 * time.Minute):
			i.removePending(pc.ID)
			i.writeError(w, 408, apiv1.APIError(apiv1.CodeUnavailable, "operator did not confirm the claim in time"))
			return
		}
		i.removePending(pc.ID)
		if decision.err != nil {
			i.writeError(w, 409, apiv1.APIError(apiv1.CodeConflict, decision.err.Error()))
			return
		}
		if !decision.approved {
			i.writeError(w, 403, apiv1.APIError(apiv1.CodeForbidden, "claim rejected by lighthouse operator"))
			return
		}
		b := i.bindingByID(decision.bindingID)
		if b == nil {
			i.writeError(w, 500, apiv1.APIError(apiv1.CodeInternal, "claim approval lost its binding"))
			return
		}
		i.writeClaimResponse(w, b)
		return
	}
	b, err := i.createBindingLocked(&req, fp)
	i.mu.Unlock()
	if err != nil {
		status, code := 500, apiv1.CodeInternal
		switch {
		case errors.Is(err, errDuplicateNetwork):
			status, code = 409, apiv1.CodeConflict
		case errors.Is(err, errNoUDPPort):
			status, code = 503, apiv1.CodeUnavailable
		case errors.Is(err, errNoTransferPort):
			status, code = 503, apiv1.CodeUnavailable
		}
		i.writeError(w, status, apiv1.APIError(code, err.Error()))
		return
	}
	i.writeClaimResponse(w, b)
}

type claimCodeError struct {
	status int
	err    apiv1.ErrorResponse
}

func (i *Instance) checkClaimCodeLocked(code string) *claimCodeError {
	if i.state.ClaimCodeHash == "" {
		return &claimCodeError{403, apiv1.APIError(apiv1.CodeForbidden, "no claim code is active; run fnl claim code")}
	}
	if ids.HashToken(code) != i.state.ClaimCodeHash {
		return &claimCodeError{403, apiv1.APIError(apiv1.CodeForbidden, "invalid claim code")}
	}
	if time.Now().After(i.state.ClaimCodeExpiry) {
		i.state.ClaimCodeHash = ""
		i.state.ClaimCodeExpiry = time.Time{}
		_ = SaveState(i.paths.StatePath, i.state)
		return &claimCodeError{410, apiv1.APIError(apiv1.CodeExpired, "claim code expired")}
	}
	return nil
}

func (i *Instance) writeClaimResponse(w http.ResponseWriter, b *ProviderBinding) {
	underlay := i.underlay(b)
	resp := apiv1.ClaimResponse{
		Status: apiv1.ClaimStatusApproved, ClaimID: b.ClaimID, LighthouseID: i.state.InstanceID,
		LighthouseName: i.state.Name, LighthouseIdentityKey: i.state.IdentityPubKey,
		LighthouseNebulaKey: i.state.NebulaPubKey,
		TransferEndpoint: &apiv1.TransferEndpoint{LighthouseID: i.state.InstanceID, Address: b.TransferAddress,
			NebulaUnderlay: underlay},
		Underlay: underlay, UDPPort: b.UDPPort,
	}
	i.writeJSON(w, 200, resp)
}

func (i *Instance) removePending(id string) {
	i.mu.Lock()
	delete(i.pending, id)
	i.mu.Unlock()
}

// approvePending creates one pending claim's binding and answers the waiting
// provider with the real outcome.
func (i *Instance) approvePending(id string) error {
	i.mu.Lock()
	pc := i.pending[id]
	if pc == nil {
		i.mu.Unlock()
		return fmt.Errorf("pending claim %q not found", id)
	}
	if i.bindingByNetworkLocked(pc.Request.NetworkID) != nil {
		i.mu.Unlock()
		pc.decision <- claimDecision{err: errDuplicateNetwork}
		return errDuplicateNetwork
	}
	if i.state.ClaimCodeHash == "" {
		i.mu.Unlock()
		pc.decision <- claimDecision{err: errors.New("claim code is no longer active")}
		return errors.New("claim code is no longer active")
	}
	b, err := i.createBindingLocked(&pc.Request, pc.Fingerprint)
	if err != nil {
		i.mu.Unlock()
		pc.decision <- claimDecision{err: err}
		return err
	}
	delete(i.pending, id)
	i.mu.Unlock()
	pc.decision <- claimDecision{approved: true, bindingID: b.ID}
	return nil
}

func (i *Instance) rejectPending(id string) error {
	i.mu.Lock()
	pc := i.pending[id]
	if pc == nil {
		i.mu.Unlock()
		return fmt.Errorf("pending claim %q not found", id)
	}
	delete(i.pending, id)
	i.state.ClaimCodeHash = ""
	i.state.ClaimCodeExpiry = time.Time{}
	err := SaveState(i.paths.StatePath, i.state)
	i.mu.Unlock()
	if err != nil {
		return err
	}
	pc.decision <- claimDecision{approved: false}
	return nil
}

// createBindingLocked creates one binding atomically. The caller holds i.mu.
func (i *Instance) createBindingLocked(req *apiv1.ClaimRequest, fingerprint string) (*ProviderBinding, error) {
	if i.bindingByNetworkLocked(req.NetworkID) != nil {
		return nil, errDuplicateNetwork
	}
	udp, err := i.allocateUDPPortLocked()
	if err != nil {
		return nil, err
	}
	b := &ProviderBinding{
		ID: ids.New("bind"), ProviderID: req.ProviderID, ProviderName: req.ProviderName,
		NetworkID: req.NetworkID, NetworkName: req.NetworkName,
		ControlPlaneFingerprint: fingerprint, UDPPort: udp,
		ApprovedAt: time.Now(), ClaimID: ids.New("claim"),
	}
	b.ensureCache()
	port, err := i.allocateTransferPortLocked(b.ID)
	if err != nil {
		return nil, err
	}
	b.TransferPort = port
	b.TransferAddress = net.JoinHostPort(i.cfg.PublicHost, fmt.Sprint(port))
	oldHash, oldExpiry := i.state.ClaimCodeHash, i.state.ClaimCodeExpiry
	i.state.Bindings = append(i.state.Bindings, b)
	i.state.ClaimCodeHash = ""
	i.state.ClaimCodeExpiry = time.Time{}
	if err := SaveState(i.paths.StatePath, i.state); err != nil {
		i.state.Bindings = i.state.Bindings[:len(i.state.Bindings)-1]
		i.state.ClaimCodeHash, i.state.ClaimCodeExpiry = oldHash, oldExpiry
		if tl, ok := i.listeners[port]; ok {
			tl.ln.Close()
			delete(i.listeners, port)
		}
		return nil, err
	}
	return b, nil
}

// allocateUDPPortLocked reserves the first free port in the configured range.
func (i *Instance) allocateUDPPortLocked() (int, error) {
	used := map[int]bool{}
	for _, b := range i.state.Bindings {
		if b.UDPPort != 0 {
			used[b.UDPPort] = true
		}
	}
	for p := i.cfg.UDPPortStart; p <= i.cfg.UDPPortEnd; p++ {
		if !used[p] {
			return p, nil
		}
	}
	return 0, errNoUDPPort
}

var errNoTransferPort = errors.New("no free transfer port")

// allocateTransferPortLocked reserves and starts a public transfer port.
func (i *Instance) allocateTransferPortLocked(bindingID string) (int, error) {
	for p := i.cfg.TransferPortStart; p <= i.cfg.TransferPortEnd; p++ {
		if _, used := i.listeners[p]; used {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
		if err != nil {
			continue
		}
		i.listeners[p] = &transferListener{ln: ln, bindingID: bindingID}
		go i.acceptTransfer(p, ln, bindingID)
		return p, nil
	}
	return 0, fmt.Errorf("%w in range %d-%d", errNoTransferPort, i.cfg.TransferPortStart, i.cfg.TransferPortEnd)
}

// allocateTransferPort reserves a public transfer port for a binding.
func (i *Instance) allocateTransferPort(bindingID string) (int, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.allocateTransferPortLocked(bindingID)
}

// startTransfer starts a listener for a persisted binding if not already
// running.
func (i *Instance) startTransfer(b *ProviderBinding) (net.Listener, error) {
	i.mu.Lock()
	if tl, ok := i.listeners[b.TransferPort]; ok {
		tl.bindingID = b.ID
		i.mu.Unlock()
		return tl.ln, nil
	}
	i.mu.Unlock()
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", b.TransferPort))
	if err != nil {
		return nil, err
	}
	i.mu.Lock()
	i.listeners[b.TransferPort] = &transferListener{ln: ln, bindingID: b.ID}
	i.mu.Unlock()
	go i.acceptTransfer(b.TransferPort, ln, b.ID)
	return ln, nil
}

func (i *Instance) acceptTransfer(port int, ln net.Listener, bindingID string) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		if !i.acquireTransfer() {
			conn.Close()
			continue
		}
		go i.handleHostConn(&trackedConn{Conn: conn, release: i.releaseTransfer}, bindingID)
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
	networkID := r.Header.Get(apiv1.HeaderTunnelNetwork)
	if networkID == "" {
		networkID = r.URL.Query().Get("network_id")
	}
	i.mu.Lock()
	var candidates []*ProviderBinding
	for _, b := range i.state.Bindings {
		if b.ControlPlaneFingerprint == fp {
			candidates = append(candidates, b)
		}
	}
	var binding *ProviderBinding
	if networkID != "" {
		for _, b := range candidates {
			if b.NetworkID == networkID {
				binding = b
				break
			}
		}
	} else {
		switch len(candidates) {
		case 1:
			binding = candidates[0]
		case 0:
			// no match
		default:
			i.mu.Unlock()
			http.Error(w, "network_id is required when multiple bindings match this certificate", 400)
			return
		}
	}
	i.mu.Unlock()
	if binding == nil {
		if networkID != "" {
			http.Error(w, "network is not bound to this provider", 403)
		} else {
			http.Error(w, "provider is not enrolled", 403)
		}
		return
	}
	bindingID := binding.ID
	rc := http.NewResponseController(w)
	_ = rc.EnableFullDuplex()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(200)
	_ = rc.Flush()

	mux := tunnel.NewMux(w, rc.Flush, nil, func(payload []byte) ([]byte, error) {
		return i.handleControl(bindingID, payload)
	})
	at := &activeTunnel{mux: mux, stop: make(chan struct{}), done: make(chan struct{})}
	i.mu.Lock()
	old := i.tunnels[bindingID]
	at.previous = old
	i.tunnels[bindingID] = at
	i.mu.Unlock()
	if old != nil {
		// A short-lived CLI process may open its own tunnel to publish an
		// invite. Keep the long-lived tunnel alive while the new one proves it
		// stays connected, so the provider is not briefly unreachable.
		go func() {
			time.Sleep(5 * time.Second)
			i.mu.Lock()
			stillCurrent := i.tunnels[bindingID] == at
			i.mu.Unlock()
			if stillCurrent {
				old.close()
			}
		}()
	}
	defer func() {
		i.mu.Lock()
		if i.tunnels[bindingID] == at {
			if at.previous != nil && !at.previous.isClosed() {
				i.tunnels[bindingID] = at.previous
			} else {
				delete(i.tunnels, bindingID)
			}
		}
		i.mu.Unlock()
		at.close()
	}()
	done := make(chan error, 1)
	go func() { done <- mux.Run(r.Body) }()
	// Deliver observations batched while the provider was disconnected.
	go i.reportObservationsForBinding(context.Background(), bindingID)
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
