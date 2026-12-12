package lighthouse

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/claimurl"
	"github.com/basilyes/friends_network/internal/pki"
	"github.com/basilyes/friends_network/internal/tunnel"
	"golang.org/x/net/http2"
)

// testClientCert builds a self-signed control-plane identity like the
// provider's, returning the parsed leaf certificate and its SPKI
// fingerprint.
func testClientCert(t *testing.T) (*x509.Certificate, string) {
	t.Helper()
	master, err := pki.NewMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := pki.NewControlPlane("test-provider", master, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(cp.TLSCert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return leaf, cp.Fingerprint
}

// newClaimRequest builds the POST handleClaim expects, with a provider
// client certificate in the request's TLS state.
func newClaimRequest(t *testing.T, cert *x509.Certificate, req *apiv1.ClaimRequest) *http.Request {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/claim", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.RemoteAddr = "127.0.0.1:60000"
	r.Header.Set("Content-Type", "application/json")
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
	return r
}

func doClaim(t *testing.T, inst *Instance, cert *x509.Certificate, method, rawBody string, req *apiv1.ClaimRequest) *httptest.ResponseRecorder {
	t.Helper()
	if method == "" {
		method = http.MethodPost
	}
	var body io.Reader
	switch {
	case rawBody != "":
		body = strings.NewReader(rawBody)
	case req != nil:
		b, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	r := httptest.NewRequest(method, "/v1/claim", body)
	r.RemoteAddr = "127.0.0.1:60000"
	if cert != nil {
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
	}
	w := httptest.NewRecorder()
	inst.handleClaim(w, r)
	return w
}

func decodeErr(t *testing.T, w *httptest.ResponseRecorder) apiv1.ErrorResponse {
	t.Helper()
	var er apiv1.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &er); err != nil {
		t.Fatalf("bad error envelope %q: %v", w.Body.String(), err)
	}
	return er
}

func TestHandleClaimGuards(t *testing.T) {
	cert, _ := testClientCert(t)
	baseReq := func(res *InitResult) apiv1.ClaimRequest {
		return apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: res.ClaimCode,
			ProviderID: "pr_guards", ProviderName: "Alice", NetworkID: "nw_guards", NetworkName: "family"}
	}
	cases := []struct {
		name       string
		noCert     bool
		method     string
		rawBody    string
		mutate     func(*apiv1.ClaimRequest)
		prepare    func(*Instance, *InitResult)
		wantStatus int
		wantCode   string
		wantMsg    string
	}{
		{
			name: "wrong method", method: http.MethodGet,
			wantStatus: 405, wantMsg: "method not allowed",
		},
		{
			name: "missing client certificate", noCert: true,
			wantStatus: 401, wantCode: apiv1.CodeUnauthorized,
			wantMsg: "provider client certificate is required",
		},
		{
			name: "malformed body", rawBody: `{"api_version":`,
			wantStatus: 400, wantCode: apiv1.CodeBadRequest,
		},
		{
			name: "unknown body field", rawBody: `{"api_version":"1","code":"x","surprise":true}`,
			wantStatus: 400, wantCode: apiv1.CodeBadRequest,
		},
		{
			name:       "unsupported api version",
			mutate:     func(r *apiv1.ClaimRequest) { r.APIVersion = "999" },
			wantStatus: 400, wantCode: apiv1.CodeIncompatibleVersion,
		},
		{
			name:       "already claimed",
			prepare:    func(i *Instance, _ *InitResult) { i.state.Provider = &ProviderBinding{} },
			wantStatus: 409, wantCode: apiv1.CodeConflict, wantMsg: "lighthouse is already claimed",
		},
		{
			name:       "no active claim code",
			prepare:    func(i *Instance, _ *InitResult) { i.state.ClaimCodeHash = "" },
			wantStatus: 403, wantCode: apiv1.CodeForbidden, wantMsg: "no claim code is active",
		},
		{
			name:       "invalid claim code",
			mutate:     func(r *apiv1.ClaimRequest) { r.Code = "not-the-code" },
			wantStatus: 403, wantCode: apiv1.CodeForbidden, wantMsg: "invalid claim code",
		},
		{
			name:       "expired claim code",
			prepare:    func(i *Instance, _ *InitResult) { i.state.ClaimCodeExpiry = time.Now().Add(-time.Minute) },
			wantStatus: 410, wantCode: apiv1.CodeExpired, wantMsg: "claim code expired",
		},
		{
			name: "pending claim limit",
			prepare: func(i *Instance, _ *InitResult) {
				i.cfg.MaxPendingClaims = 2
				i.pending["a"] = &pendingClaim{}
				i.pending["b"] = &pendingClaim{}
			},
			wantStatus: 429, wantCode: apiv1.CodeRateLimited, wantMsg: "too many pending claims",
		},
		{
			name: "claim rate limited",
			prepare: func(i *Instance, _ *InitResult) {
				i.cfg.ClaimRateLimit = 1
				i.cfg.ClaimRateWindowSeconds = 60
				i.limiter.allow("claim:127.0.0.1", 1, time.Minute)
			},
			wantStatus: 429, wantCode: apiv1.CodeRateLimited, wantMsg: "too many claim attempts",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, res := initInstance(t)
			inst, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer inst.Close()
			if tc.prepare != nil {
				tc.prepare(inst, res)
			}
			req := baseReq(res)
			if tc.mutate != nil {
				tc.mutate(&req)
			}
			caseCert := cert
			if tc.noCert {
				caseCert = nil
			}
			w := doClaim(t, inst, caseCert, tc.method, tc.rawBody, &req)
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", w.Code, tc.wantStatus, w.Body.String())
			}
			if tc.wantMsg != "" && !strings.Contains(w.Body.String(), tc.wantMsg) {
				t.Fatalf("body %q misses %q", w.Body.String(), tc.wantMsg)
			}
			if tc.wantCode == "" {
				return
			}
			if er := decodeErr(t, w); er.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q (body %s)", er.Code, tc.wantCode, w.Body.String())
			}
		})
	}
}

func TestClaimRejectFlow(t *testing.T) {
	dir, res := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	admin := http.NewServeMux()
	inst.adminRoutes(admin)
	cert, _ := testClientCert(t)
	post := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		return w
	}

	// A provider presents the claim code; the claim parks as pending.
	req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: res.ClaimCode,
		ProviderID: "pr_reject", ProviderName: "Alice", NetworkID: "nw_reject", NetworkName: "family"}
	out := make(chan *httptest.ResponseRecorder, 1)
	startClaim := func(code string) {
		r := req
		r.Code = code
		go func() {
			w := httptest.NewRecorder()
			inst.handleClaim(w, newClaimRequest(t, cert, &r))
			out <- w
		}()
	}
	startClaim(res.ClaimCode)
	waitFor(t, 3*time.Second, func() bool { return len(inst.Status().PendingClaims) == 1 })
	id := inst.Status().PendingClaims[0].ID

	// The operator rejects the claim over the admin route.
	w := post("/claims/reject?id=" + id)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "rejected") {
		t.Fatalf("reject: %d %s", w.Code, w.Body.String())
	}

	// The provider learns its claim was rejected...
	w2 := <-out
	if w2.Code != 403 {
		t.Fatalf("claim response status = %d, want 403 (body %s)", w2.Code, w2.Body.String())
	}
	if er := decodeErr(t, w2); er.Code != apiv1.CodeForbidden || !strings.Contains(er.Message, "rejected by lighthouse operator") {
		t.Fatalf("%+v", er)
	}
	// ...the pending claim is gone...
	waitFor(t, 3*time.Second, func() bool { return len(inst.Status().PendingClaims) == 0 })
	// ...and the claim code is dead, in memory and on disk.
	if inst.State().ClaimCodeHash != "" {
		t.Fatal("claim code hash survived the rejection")
	}
	disk, err := LoadState(Layout(dir).StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if disk.ClaimCodeHash != "" {
		t.Fatal("rejected claim code hash persisted to disk")
	}

	// The old code can no longer start a claim.
	w3 := doClaim(t, inst, cert, "", "", &req)
	if w3.Code != 403 {
		t.Fatalf("old code: status %d body %s", w3.Code, w3.Body.String())
	}
	if er := decodeErr(t, w3); !strings.Contains(er.Message, "no claim code is active") {
		t.Fatalf("%+v", er)
	}

	// Only a rotated code makes the lighthouse claimable again.
	w4 := post("/claim-code")
	if w4.Code != 200 {
		t.Fatalf("rotation: %d %s", w4.Code, w4.Body.String())
	}
	var rotated struct {
		ClaimURL string `json:"claim_url"`
	}
	if err := json.Unmarshal(w4.Body.Bytes(), &rotated); err != nil {
		t.Fatal(err)
	}
	cu, err := claimurl.Parse(rotated.ClaimURL)
	if err != nil {
		t.Fatal(err)
	}
	if cu.Code == res.ClaimCode {
		t.Fatal("rotation reused the rejected code")
	}

	// The rotated code parks a fresh pending claim; reject it to clean up.
	startClaim(cu.Code)
	waitFor(t, 3*time.Second, func() bool { return len(inst.Status().PendingClaims) == 1 })
	id2 := inst.Status().PendingClaims[0].ID
	if w := post("/claims/reject?id=" + id2); w.Code != 200 {
		t.Fatalf("second reject: %d %s", w.Code, w.Body.String())
	}
	<-out
}

func TestClaimApproveFlow(t *testing.T) {
	dir, res := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	admin := http.NewServeMux()
	inst.adminRoutes(admin)
	cert, fp := testClientCert(t)
	post := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		return w
	}

	// Route guards: missing id and unknown id are refused without state
	// changes.
	if w := post("/claims/accept"); w.Code != 400 {
		t.Fatalf("accept without id: %d", w.Code)
	}
	if w := post("/claims/accept?id=nope"); w.Code != 409 || !strings.Contains(w.Body.String(), "not found") {
		t.Fatalf("accept unknown id: %d %s", w.Code, w.Body.String())
	}

	req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: res.ClaimCode,
		ProviderID: "pr_approve", ProviderName: "Alice", NetworkID: "nw_approve", NetworkName: "family"}
	out := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		inst.handleClaim(w, newClaimRequest(t, cert, &req))
		out <- w
	}()
	waitFor(t, 3*time.Second, func() bool { return len(inst.Status().PendingClaims) == 1 })
	id := inst.Status().PendingClaims[0].ID

	w := post("/claims/accept?id=" + id)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "approved") {
		t.Fatalf("accept: %d %s", w.Code, w.Body.String())
	}

	// The provider receives an approved claim response.
	w2 := <-out
	if w2.Code != 200 {
		t.Fatalf("claim response: %d %s", w2.Code, w2.Body.String())
	}
	var cr apiv1.ClaimResponse
	if err := apiv1.DecodeStrictBytes(w2.Body.Bytes(), &cr); err != nil {
		t.Fatal(err)
	}
	if cr.Status != apiv1.ClaimStatusApproved || cr.ClaimID != id || cr.LighthouseID != inst.State().InstanceID {
		t.Fatalf("%+v", cr)
	}
	if cr.LighthouseIdentityKey == "" || cr.LighthouseNebulaKey == "" {
		t.Fatalf("response misses lighthouse keys: %+v", cr)
	}
	want := net.JoinHostPort(inst.cfg.PublicHost, fmt.Sprint(inst.cfg.TransferPortStart))
	if cr.TransferEndpoint == nil || cr.TransferEndpoint.Address != want {
		t.Fatalf("transfer endpoint: %+v want %s", cr.TransferEndpoint, want)
	}

	// The binding is live and persisted, and the claim code is spent.
	st := inst.State()
	if st.Provider == nil || st.Provider.ProviderID != "pr_approve" || st.Provider.ControlPlaneFingerprint != fp {
		t.Fatalf("binding: %+v", st.Provider)
	}
	if st.ClaimCodeHash != "" {
		t.Fatal("claim code survived the approval")
	}
	disk, err := LoadState(Layout(dir).StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if disk.Provider == nil {
		t.Fatal("binding not persisted")
	}

	// The allocated transfer port is serving.
	c, err := net.DialTimeout("tcp", want, 500*time.Millisecond)
	if err != nil {
		t.Fatalf("transfer port not listening: %v", err)
	}
	c.Close()

	// The pending claim is gone; re-accepting it fails.
	waitFor(t, 3*time.Second, func() bool { return len(inst.Status().PendingClaims) == 0 })
	if w := post("/claims/accept?id=" + id); w.Code != 409 || !strings.Contains(w.Body.String(), "not found") {
		t.Fatalf("re-accept: %d %s", w.Code, w.Body.String())
	}

	// Approving any other pending claim reports the double claim.
	inst.mu.Lock()
	inst.pending["ghost"] = &pendingClaim{ID: "ghost", decision: make(chan bool, 1)}
	inst.mu.Unlock()
	if w := post("/claims/accept?id=ghost"); w.Code != 409 || !strings.Contains(w.Body.String(), "already claimed") {
		t.Fatalf("double claim: %d %s", w.Code, w.Body.String())
	}
}

func TestAdminClaimRouteGuards(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	admin := http.NewServeMux()
	inst.adminRoutes(admin)
	do := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}

	if w := do(http.MethodGet, "/claims/accept?id=x"); w.Code != 405 {
		t.Fatalf("GET accept: %d", w.Code)
	}
	if w := do(http.MethodGet, "/claims/reject?id=x"); w.Code != 405 {
		t.Fatalf("GET reject: %d", w.Code)
	}
	// A missing or unknown id is reported as a conflict, not silently
	// accepted.
	if w := do(http.MethodPost, "/claims/reject"); w.Code != 409 || !strings.Contains(w.Body.String(), "not found") {
		t.Fatalf("reject without id: %d %s", w.Code, w.Body.String())
	}
	if w := do(http.MethodPost, "/claims/reject?id=nope"); w.Code != 409 || !strings.Contains(w.Body.String(), "not found") {
		t.Fatalf("reject unknown id: %d %s", w.Code, w.Body.String())
	}
}

func TestClaimApprovalLostBinding(t *testing.T) {
	// A positive decision that arrives without a binding (an approve raced
	// a revoke) is reported as an internal error instead of a half-approved
	// claim.
	dir, res := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	cert, _ := testClientCert(t)
	req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: res.ClaimCode,
		ProviderID: "pr_lost", NetworkID: "nw_lost"}
	out := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		inst.handleClaim(w, newClaimRequest(t, cert, &req))
		out <- w
	}()
	waitFor(t, 3*time.Second, func() bool { return len(inst.Status().PendingClaims) == 1 })

	// Push the approval decision directly, without creating a binding.
	inst.mu.Lock()
	var pc *pendingClaim
	for _, p := range inst.pending {
		pc = p
	}
	pc.decision <- true
	inst.mu.Unlock()

	w := <-out
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 (body %s)", w.Code, w.Body.String())
	}
	if er := decodeErr(t, w); er.Code != apiv1.CodeInternal || !strings.Contains(er.Message, "lost its binding") {
		t.Fatalf("%+v", er)
	}
	if len(inst.Status().PendingClaims) != 0 {
		t.Fatal("pending claim not cleaned up")
	}
}

func TestClaimRequestCancel(t *testing.T) {
	// A provider that walks away mid-claim frees its pending slot.
	dir, res := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	cert, _ := testClientCert(t)
	ctx, cancel := context.WithCancel(context.Background())
	req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: res.ClaimCode,
		ProviderID: "pr_cancel", NetworkID: "nw_cancel"}
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "/v1/claim", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.RemoteAddr = "127.0.0.1:60000"
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
	out := make(chan struct{}, 1)
	go func() {
		w := httptest.NewRecorder()
		inst.handleClaim(w, r)
		out <- struct{}{}
	}()
	waitFor(t, 3*time.Second, func() bool { return len(inst.Status().PendingClaims) == 1 })
	cancel()
	<-out
	waitFor(t, 3*time.Second, func() bool { return len(inst.Status().PendingClaims) == 0 })
}

func TestCloseIsIdempotent(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	port, err := inst.allocateTransferPort()
	if err != nil {
		t.Fatal(err)
	}
	inst.mu.Lock()
	inst.pending["waiting"] = &pendingClaim{ID: "waiting", decision: make(chan bool, 1)}
	inst.tunnels["pr"] = &activeTunnel{
		mux:  tunnel.NewMux(io.Discard, nil, nil, nil),
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	at := inst.tunnels["pr"]
	inst.mu.Unlock()

	inst.Close()
	inst.Close() // the second call must return immediately without panicking

	if !at.isClosed() {
		t.Fatal("live tunnel was not closed")
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	if c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
		c.Close()
		t.Fatalf("transfer listener %s survived Close", addr)
	}
}

func TestOpenInitializesMissingCache(t *testing.T) {
	dir, _ := initInstance(t)
	paths := Layout(dir)
	st, err := LoadState(paths.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	st.Cache = nil
	if err := SaveState(paths.StatePath, st); err != nil {
		t.Fatal(err)
	}
	// A state persisted without a cache opens with an empty one.
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	c := inst.state.Cache
	if c == nil || c.Entries == nil || c.Invites == nil || c.Observations == nil {
		t.Fatalf("cache not initialized: %+v", c)
	}
	// Accessors.
	if got := inst.Config(); got != inst.cfg || got.PublicHost != "127.0.0.1" {
		t.Fatalf("Config accessor: %+v", got)
	}
	s := inst.State()
	if s.InstanceID != inst.state.InstanceID || s.Cache != inst.state.Cache {
		t.Fatalf("State accessor: %+v", s)
	}
	// An empty supervision mode means auto.
	if err := inst.SetNebulaMode(""); err != nil {
		t.Fatal(err)
	}
	if inst.nebulaMode != NebulaModeAuto {
		t.Fatalf("mode = %q, want auto", inst.nebulaMode)
	}
}

// tunnelSession is a live provider tunnel: the request pipe feeds the
// lighthouse's request body and the response body carries its frames.
type tunnelSession struct {
	pw   *io.PipeWriter
	body io.ReadCloser
	conn net.Conn
}

func (s *tunnelSession) Close() {
	s.pw.Close()
	s.body.Close()
	s.conn.Close()
}

// dialTunnel mirrors the provider's tunnel client: a pinned TLS connection
// with an optional control-plane client certificate, then an HTTP/2 CONNECT.
// Non-200 answers are returned with their status and body.
func dialTunnel(t *testing.T, addr, pin string, clientCert *tls.Certificate) (*tunnelSession, int, string) {
	t.Helper()
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	cfg := pki.VerifyPinnedConnection(pin, host)
	if clientCert != nil {
		cfg.Certificates = []tls.Certificate{*clientCert}
	}
	cfg.NextProtos = []string{"h2"}
	raw, err := (&net.Dialer{Timeout: 5 * time.Second}).Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	tlsConn := tls.Client(raw, cfg)
	if err := tlsConn.HandshakeContext(context.Background()); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	_ = raw.SetDeadline(time.Time{})
	tr := &http2.Transport{
		DialTLSContext: func(context.Context, string, string, *tls.Config) (net.Conn, error) {
			return tlsConn, nil
		},
	}
	pr, pw := io.Pipe()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodConnect, "https://"+addr+"/tunnel", pr)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = addr
	resp, err := tr.RoundTrip(req)
	if err != nil {
		pw.Close()
		raw.Close()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		pw.Close()
		raw.Close()
		return nil, resp.StatusCode, string(b)
	}
	return &tunnelSession{pw: pw, body: resp.Body, conn: raw}, http.StatusOK, ""
}

func clientMux(t *testing.T, sess *tunnelSession) *tunnel.Mux {
	t.Helper()
	m := tunnel.NewMux(sess.pw, nil, nil, nil)
	go m.Run(sess.body)
	return m
}

// startServing runs the instance's listeners and returns once the claim port
// accepts connections.
func startServing(t *testing.T, inst *Instance) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		inst.Close()
	})
	go func() { _ = inst.Run(ctx) }()
	waitFor(t, 3*time.Second, func() bool {
		c, err := net.DialTimeout("tcp", inst.cfg.ClaimAddr, 100*time.Millisecond)
		if err == nil {
			c.Close()
			return true
		}
		return false
	})
}

// newTunnelInstance opens an instance already bound to a provider whose
// control-plane identity is cp, ready to serve tunnels.
func newTunnelInstance(t *testing.T) (*Instance, *pki.ControlPlane) {
	t.Helper()
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	master, err := pki.NewMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := pki.NewControlPlane("tunnel-provider", master, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	inst.state.Provider = &ProviderBinding{
		ProviderID: "pr_tunnel", ProviderName: "Alice", NetworkID: "nw_tunnel",
		ControlPlaneFingerprint: cp.Fingerprint,
		TransferPort:            inst.cfg.TransferPortStart,
		TransferAddress:         net.JoinHostPort(inst.cfg.PublicHost, fmt.Sprint(inst.cfg.TransferPortStart)),
	}
	return inst, cp
}

func TestHandleTunnelAuthProvider(t *testing.T) {
	inst, cp := newTunnelInstance(t)
	startServing(t, inst)
	addr := inst.cfg.ClaimAddr
	pin := inst.State().TLSPin

	t.Run("wrong method", func(t *testing.T) {
		leaf, err := x509.ParseCertificate(cp.TLSCert.Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodGet, "/tunnel", nil)
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{leaf}}
		w := httptest.NewRecorder()
		inst.handleTunnel(w, r)
		if w.Code != 405 || !strings.Contains(w.Body.String(), "method not allowed") {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	})

	t.Run("without a client certificate", func(t *testing.T) {
		_, status, body := dialTunnel(t, addr, pin, nil)
		if status != 401 || !strings.Contains(body, "client certificate required") {
			t.Fatalf("status=%d body=%q", status, body)
		}
	})

	t.Run("with an unenrolled provider", func(t *testing.T) {
		master, err := pki.NewMasterKey()
		if err != nil {
			t.Fatal(err)
		}
		other, err := pki.NewControlPlane("other-provider", master, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		_, status, body := dialTunnel(t, addr, pin, &other.TLSCert)
		if status != 403 || !strings.Contains(body, "provider is not enrolled") {
			t.Fatalf("status=%d body=%q", status, body)
		}
	})

	t.Run("enrolled provider connects", func(t *testing.T) {
		sess, status, body := dialTunnel(t, addr, pin, &cp.TLSCert)
		if status != 200 {
			t.Fatalf("status=%d body=%q", status, body)
		}
		defer sess.Close()
		m := clientMux(t, sess)
		// The lighthouse answers control exchanges over the tunnel.
		payload, err := json.Marshal(apiv1.TunnelControl{Type: "bogus"})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := m.Control(payload)
		if err != nil {
			t.Fatal(err)
		}
		var pr apiv1.ProvisionResult
		if err := apiv1.DecodeStrictBytes(resp, &pr); err != nil {
			t.Fatal(err)
		}
		if pr.OK || pr.Message != "unknown control message type" {
			t.Fatalf("%+v", pr)
		}
	})
}

func TestTunnelReplacementKeepsPreviousAlive(t *testing.T) {
	inst, cp := newTunnelInstance(t)
	startServing(t, inst)
	addr := inst.cfg.ClaimAddr
	pin := inst.State().TLSPin
	const providerID = "pr_tunnel"

	sess1, status, body := dialTunnel(t, addr, pin, &cp.TLSCert)
	if status != 200 {
		t.Fatalf("first tunnel: %d %q", status, body)
	}
	defer sess1.Close()
	m1 := clientMux(t, sess1)
	waitFor(t, 3*time.Second, func() bool {
		inst.mu.Lock()
		defer inst.mu.Unlock()
		return len(inst.tunnels) == 1
	})
	inst.mu.Lock()
	at1 := inst.tunnels[providerID]
	inst.mu.Unlock()
	if at1 == nil {
		t.Fatal("first tunnel was not registered")
	}

	// A second tunnel from the same provider supersedes the first but keeps
	// it alive while the replacement proves itself.
	sess2, status, body := dialTunnel(t, addr, pin, &cp.TLSCert)
	if status != 200 {
		t.Fatalf("second tunnel: %d %q", status, body)
	}
	defer sess2.Close()
	m2 := clientMux(t, sess2)
	waitFor(t, 3*time.Second, func() bool {
		inst.mu.Lock()
		defer inst.mu.Unlock()
		return inst.tunnels[providerID] != nil && inst.tunnels[providerID] != at1
	})
	inst.mu.Lock()
	at2 := inst.tunnels[providerID]
	prev := at2.previous
	inst.mu.Unlock()
	if prev != at1 {
		t.Fatal("replacement did not chain to the previous tunnel")
	}
	if at1.isClosed() {
		t.Fatal("the long-lived tunnel was closed before the replacement proved itself")
	}

	// Both tunnels carry control exchanges during the grace window.
	probe := func(m *tunnel.Mux) {
		t.Helper()
		payload, err := json.Marshal(apiv1.TunnelControl{Type: "bogus"})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := m.Control(payload)
		if err != nil {
			t.Fatal(err)
		}
		var pr apiv1.ProvisionResult
		if err := apiv1.DecodeStrictBytes(resp, &pr); err != nil {
			t.Fatal(err)
		}
		if pr.Message != "unknown control message type" {
			t.Fatalf("%+v", pr)
		}
	}
	probe(m1)
	probe(m2)

	// Closing the replacement restores the long-lived tunnel.
	sess2.Close()
	waitFor(t, 3*time.Second, func() bool {
		inst.mu.Lock()
		defer inst.mu.Unlock()
		return inst.tunnels[providerID] == at1
	})

	// Closing the survivor tears the binding's tunnels down for good.
	sess1.Close()
	waitFor(t, 3*time.Second, func() bool {
		inst.mu.Lock()
		defer inst.mu.Unlock()
		return len(inst.tunnels) == 0
	})

	// Close is idempotent with live listeners and a served admin port.
	inst.Close()
	inst.Close()
}
