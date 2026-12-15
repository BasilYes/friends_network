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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/claimurl"
	"github.com/basilyes/friends_network/internal/ids"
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
	baseReq := func(code string) apiv1.ClaimRequest {
		return apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: code,
			ProviderID: "pr_guards", ProviderName: "Alice", NetworkID: "nw_guards", NetworkName: "family"}
	}
	cases := []struct {
		name       string
		noCert     bool
		method     string
		rawBody    string
		mutate     func(*apiv1.ClaimRequest)
		prepare    func(*Instance, string)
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
			name: "duplicate network",
			prepare: func(i *Instance, _ string) {
				i.mu.Lock()
				i.state.Bindings = append(i.state.Bindings, &ProviderBinding{ID: "bind_existing", ProviderID: "pr_other", NetworkID: "nw_guards"})
				i.mu.Unlock()
			},
			wantStatus: 409, wantCode: apiv1.CodeConflict, wantMsg: "already bound",
		},
		{
			name:       "no active claim code",
			prepare:    func(i *Instance, _ string) { i.state.ClaimCodeHash = "" },
			wantStatus: 403, wantCode: apiv1.CodeForbidden, wantMsg: "no claim code is active",
		},
		{
			name:       "invalid claim code",
			mutate:     func(r *apiv1.ClaimRequest) { r.Code = "not-the-code" },
			wantStatus: 403, wantCode: apiv1.CodeForbidden, wantMsg: "invalid claim code",
		},
		{
			name:       "expired claim code",
			prepare:    func(i *Instance, _ string) { i.state.ClaimCodeExpiry = time.Now().Add(-time.Minute) },
			wantStatus: 410, wantCode: apiv1.CodeExpired, wantMsg: "claim code expired",
		},
		{
			name: "pending claim limit",
			prepare: func(i *Instance, _ string) {
				i.cfg.ClaimRequireApproval = true
				i.cfg.MaxPendingClaims = 2
				i.pending["a"] = &pendingClaim{}
				i.pending["b"] = &pendingClaim{}
			},
			wantStatus: 429, wantCode: apiv1.CodeRateLimited, wantMsg: "too many pending claims",
		},
		{
			name: "claim rate limited",
			prepare: func(i *Instance, _ string) {
				i.cfg.ClaimRateLimit = 1
				i.cfg.ClaimRateWindowSeconds = 60
				i.limiter.allow("claim:127.0.0.1", 1, time.Minute)
			},
			wantStatus: 429, wantCode: apiv1.CodeRateLimited, wantMsg: "too many claim attempts",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, _ := initInstance(t)
			inst, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer inst.Close()
			code, _ := mintCode(t, inst)
			if tc.prepare != nil {
				tc.prepare(inst, code)
			}
			req := baseReq(code)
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

func TestClaimAutoAcceptFlow(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	code, _ := mintCode(t, inst)
	cert, fp := testClientCert(t)

	req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: code,
		ProviderID: "pr_auto", ProviderName: "Alice", NetworkID: "nw_auto", NetworkName: "family"}
	w := doClaim(t, inst, cert, "", "", &req)
	if w.Code != 200 {
		t.Fatalf("claim: %d %s", w.Code, w.Body.String())
	}
	var cr apiv1.ClaimResponse
	if err := apiv1.DecodeStrictBytes(w.Body.Bytes(), &cr); err != nil {
		t.Fatal(err)
	}
	if cr.Status != apiv1.ClaimStatusApproved || cr.LighthouseID != inst.State().InstanceID {
		t.Fatalf("%+v", cr)
	}
	if cr.TransferEndpoint == nil || cr.UDPPort != 4242 {
		t.Fatalf("claim response: %+v", cr)
	}
	wantUnderlay := net.JoinHostPort(inst.cfg.PublicHost, "4242")
	if cr.Underlay != wantUnderlay || cr.TransferEndpoint.NebulaUnderlay != wantUnderlay {
		t.Fatalf("underlay = %q", cr.Underlay)
	}
	st := inst.State()
	if len(st.Bindings) != 1 {
		t.Fatalf("bindings: %+v", st.Bindings)
	}
	b := st.Bindings[0]
	if b.ProviderID != "pr_auto" || b.ControlPlaneFingerprint != fp || b.UDPPort != 4242 || b.TransferPort != inst.cfg.TransferPortStart {
		t.Fatalf("binding: %+v", b)
	}
	if st.ClaimCodeHash != "" {
		t.Fatal("claim code survived an auto-accepted claim")
	}
	// The allocated transfer port is serving.
	c, err := net.DialTimeout("tcp", b.TransferAddress, 500*time.Millisecond)
	if err != nil {
		t.Fatalf("transfer port not listening: %v", err)
	}
	c.Close()
	// The code is single use.
	w2 := doClaim(t, inst, cert, "", "", &req)
	if w2.Code != 403 {
		t.Fatalf("reused code: %d %s", w2.Code, w2.Body.String())
	}
}

func TestClaimCodeTTL(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	link, _, err := inst.MintClaimCode(30 * time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	cu, err := claimurl.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	st := inst.State()
	if st.ClaimCodeHash != ids.HashToken(cu.Code) {
		t.Fatal("claim code hash not stored")
	}
	if d := time.Until(st.ClaimCodeExpiry); d < 29*time.Minute || d > 31*time.Minute {
		t.Fatalf("expiry = %s", d)
	}
	// Rotating invalidates the previous code.
	link2, _, err := inst.MintClaimCode(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cu2, _ := claimurl.Parse(link2)
	if cu2.Code == cu.Code {
		t.Fatal("rotation reused the code")
	}
	cert, _ := testClientCert(t)
	oldReq := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: cu.Code, ProviderID: "pr_old", NetworkID: "nw_old"}
	if w := doClaim(t, inst, cert, "", "", &oldReq); w.Code != 403 {
		t.Fatalf("rotated-out code: %d %s", w.Code, w.Body.String())
	}
}

func TestClaimRejectFlow(t *testing.T) {
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	inst.cfg.ClaimRequireApproval = true
	code, _ := mintCode(t, inst)
	admin := http.NewServeMux()
	inst.adminRoutes(admin)
	cert, _ := testClientCert(t)
	post := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		return w
	}

	// A provider presents the claim code; the claim parks as pending.
	req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: code,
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
	startClaim(code)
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
	w4 := post("/claim-code?ttl=30m")
	if w4.Code != 200 {
		t.Fatalf("rotation: %d %s", w4.Code, w4.Body.String())
	}
	var rotated struct {
		ClaimURL  string `json:"claim_url"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(w4.Body.Bytes(), &rotated); err != nil {
		t.Fatal(err)
	}
	if rotated.ExpiresAt == "" {
		t.Fatal("rotation did not report an expiry")
	}
	cu, err := claimurl.Parse(rotated.ClaimURL)
	if err != nil {
		t.Fatal(err)
	}
	if cu.Code == code {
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
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	inst.cfg.ClaimRequireApproval = true
	code, _ := mintCode(t, inst)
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

	req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: code,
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
	if cr.Status != apiv1.ClaimStatusApproved || cr.ClaimID == "" || cr.LighthouseID != inst.State().InstanceID {
		t.Fatalf("%+v", cr)
	}
	if cr.LighthouseIdentityKey == "" || cr.LighthouseNebulaKey == "" || cr.UDPPort != 4242 {
		t.Fatalf("response misses lighthouse details: %+v", cr)
	}
	want := net.JoinHostPort(inst.cfg.PublicHost, fmt.Sprint(inst.cfg.TransferPortStart))
	if cr.TransferEndpoint == nil || cr.TransferEndpoint.Address != want {
		t.Fatalf("transfer endpoint: %+v want %s", cr.TransferEndpoint, want)
	}

	// The binding is live and persisted, and the claim code is spent.
	st := inst.State()
	if len(st.Bindings) != 1 || st.Bindings[0].ProviderID != "pr_approve" || st.Bindings[0].ControlPlaneFingerprint != fp {
		t.Fatalf("binding: %+v", st.Bindings)
	}
	if st.ClaimCodeHash != "" {
		t.Fatal("claim code survived the approval")
	}
	disk, err := LoadState(Layout(dir).StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(disk.Bindings) != 1 {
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

	// Approving a claim for a network that is already bound reports the real
	// failure to both the operator and the waiting provider.
	inst.mu.Lock()
	ghost := &pendingClaim{ID: "ghost", Request: apiv1.ClaimRequest{NetworkID: "nw_approve"}, decision: make(chan claimDecision, 1)}
	inst.pending["ghost"] = ghost
	inst.mu.Unlock()
	if w := post("/claims/accept?id=ghost"); w.Code != 409 || !strings.Contains(w.Body.String(), "already bound") {
		t.Fatalf("duplicate network: %d %s", w.Code, w.Body.String())
	}
	if d := <-ghost.decision; d.err == nil {
		t.Fatalf("approval did not report the failure: %+v", d)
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
	if w := do(http.MethodPost, "/claims/reject"); w.Code != 400 || !strings.Contains(w.Body.String(), "missing id") {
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
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	inst.cfg.ClaimRequireApproval = true
	code, _ := mintCode(t, inst)
	cert, _ := testClientCert(t)
	req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: code,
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
	pc.decision <- claimDecision{approved: true, bindingID: "missing"}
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
	dir, _ := initInstance(t)
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	inst.cfg.ClaimRequireApproval = true
	code, _ := mintCode(t, inst)
	cert, _ := testClientCert(t)
	ctx, cancel := context.WithCancel(context.Background())
	req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: code,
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
	port, err := inst.allocateTransferPort("bind_one")
	if err != nil {
		t.Fatal(err)
	}
	inst.mu.Lock()
	inst.pending["waiting"] = &pendingClaim{ID: "waiting", decision: make(chan claimDecision, 1)}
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
	st.Bindings = []*ProviderBinding{{ID: "bind_one", ProviderID: "pr", NetworkID: "nw"}}
	if err := SaveState(paths.StatePath, st); err != nil {
		t.Fatal(err)
	}
	// A binding persisted without a cache opens with an empty one.
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	c := inst.state.Bindings[0].Cache
	if c == nil || c.Entries == nil || c.Invites == nil || c.Observations == nil {
		t.Fatalf("cache not initialized: %+v", c)
	}
	// Accessors.
	if got := inst.Config(); got != inst.cfg || got.PublicHost != "127.0.0.1" {
		t.Fatalf("Config accessor: %+v", got)
	}
	s := inst.State()
	if s.InstanceID != inst.state.InstanceID || len(s.Bindings) != 1 {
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

func TestOpenMigratesLegacyState(t *testing.T) {
	dir, _ := initInstance(t)
	paths := Layout(dir)
	st, err := LoadState(paths.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	st.Provider = &ProviderBinding{
		ProviderID: "pr_legacy", ProviderName: "Legacy", NetworkID: "nw_legacy", NetworkName: "legacy",
		ControlPlaneFingerprint: "fp", TransferPort: freePort(t), TransferAddress: "127.0.0.1:1",
	}
	st.Provisioned = true
	st.LastProvision = time.Now().Add(-time.Hour).Truncate(time.Second)
	st.Cache = &Cache{}
	st.Cache.ensure()
	st.Cache.Entries["dev"] = entry("dev", 1, "ct")
	if err := SaveState(paths.StatePath, st); err != nil {
		t.Fatal(err)
	}
	// A legacy nebula/ directory moves under the binding.
	if err := os.MkdirAll(paths.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.ConfigDir, "config.yml"), []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}

	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	got := inst.State()
	if got.Provider != nil || got.Cache != nil || got.Provisioned {
		t.Fatalf("legacy fields survived migration: %+v", got)
	}
	if len(got.Bindings) != 1 {
		t.Fatalf("bindings: %+v", got.Bindings)
	}
	b := got.Bindings[0]
	if b.ID != got.InstanceID || b.ProviderID != "pr_legacy" || !b.Provisioned || b.LastProvision.IsZero() {
		t.Fatalf("binding: %+v", b)
	}
	if b.UDPPort != 4242 {
		t.Fatalf("migrated udp port = %d", b.UDPPort)
	}
	if _, ok := inst.lookupState(b.ID, "dev"); !ok {
		t.Fatal("legacy cache was not moved into the binding")
	}
	moved := filepath.Join(paths.ConfigDir, b.ID, "config.yml")
	if data, err := os.ReadFile(moved); err != nil || string(data) != "legacy" {
		t.Fatalf("legacy nebula directory not migrated: %q, %v", data, err)
	}
	// A second open is a no-op and the legacy fields stay absent on disk.
	reloaded, err := LoadState(paths.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Provider != nil || len(reloaded.Bindings) != 1 {
		t.Fatalf("saved state: %+v", reloaded)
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
	return dialTunnelQuery(t, addr, pin, clientCert, "")
}

func dialTunnelQuery(t *testing.T, addr, pin string, clientCert *tls.Certificate, networkID string) (*tunnelSession, int, string) {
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
	if networkID != "" {
		req.Header.Set(apiv1.HeaderTunnelNetwork, networkID)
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
	b := &ProviderBinding{
		ID: "bind_tunnel", ProviderID: "pr_tunnel", ProviderName: "Alice", NetworkID: "nw_tunnel",
		ControlPlaneFingerprint: cp.Fingerprint,
		TransferPort:            inst.cfg.TransferPortStart,
		TransferAddress:         net.JoinHostPort(inst.cfg.PublicHost, fmt.Sprint(inst.cfg.TransferPortStart)),
		UDPPort:                 4242,
	}
	b.ensureCache()
	inst.state.Bindings = []*ProviderBinding{b}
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
	const providerID = "bind_tunnel"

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

// contiguousFreePorts returns the first port of a contiguous block of n free
// TCP ports.
func contiguousFreePorts(t *testing.T, n int) int {
	t.Helper()
	for tries := 0; tries < 200; tries++ {
		base := freePort(t)
		var lns []net.Listener
		ok := true
		for p := base; p < base+n; p++ {
			ln, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
			if err != nil {
				ok = false
				break
			}
			lns = append(lns, ln)
		}
		for _, ln := range lns {
			ln.Close()
		}
		if ok {
			return base
		}
	}
	t.Fatal("no contiguous free port block")
	return 0
}

func TestSecondClaimGetsDistinctPorts(t *testing.T) {
	dir := t.TempDir()
	base := contiguousFreePorts(t, 2)
	p := freePort(t)
	if _, err := initTestState(testInitOptions{Dir: dir, Name: "lh", PublicHost: "127.0.0.1", ClaimPort: p,
		ClaimAddr: fmt.Sprintf("127.0.0.1:%d", p), AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		TransferPortStart: base, TransferPortEnd: base + 1, UDPPortStart: 6001, UDPPortEnd: 6002}); err != nil {
		t.Fatal(err)
	}
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	cert, _ := testClientCert(t)

	claim := func(network string) apiv1.ClaimResponse {
		code, _ := mintCode(t, inst)
		req := apiv1.ClaimRequest{APIVersion: apiv1.Version, Code: code,
			ProviderID: "pr_multi", ProviderName: "Alice", NetworkID: network, NetworkName: network}
		w := doClaim(t, inst, cert, "", "", &req)
		if w.Code != 200 {
			t.Fatalf("claim %s: %d %s", network, w.Code, w.Body.String())
		}
		var cr apiv1.ClaimResponse
		if err := apiv1.DecodeStrictBytes(w.Body.Bytes(), &cr); err != nil {
			t.Fatal(err)
		}
		return cr
	}
	first := claim("nw_one")
	second := claim("nw_two")
	if first.UDPPort == second.UDPPort {
		t.Fatalf("bindings share UDP port %d", first.UDPPort)
	}
	if first.TransferEndpoint.Address == second.TransferEndpoint.Address {
		t.Fatalf("bindings share transfer endpoint %s", first.TransferEndpoint.Address)
	}
	if first.TransferEndpoint.NebulaUnderlay == second.TransferEndpoint.NebulaUnderlay {
		t.Fatalf("bindings share underlay %s", first.TransferEndpoint.NebulaUnderlay)
	}
	bs := inst.Bindings()
	if len(bs) != 2 {
		t.Fatalf("bindings: %+v", bs)
	}
	if bs[0].ProviderID != bs[1].ProviderID {
		t.Fatal("same provider did not keep both registrations")
	}
	if bs[0].UDPPort == bs[1].UDPPort || bs[0].TransferPort == bs[1].TransferPort {
		t.Fatalf("ports: %+v", bs)
	}
}

func TestTunnelRoutesByNetwork(t *testing.T) {
	inst, cp := newTunnelInstance(t)
	second := &ProviderBinding{
		ID: "bind_two", ProviderID: "pr_tunnel", ProviderName: "Alice", NetworkID: "nw_two",
		ControlPlaneFingerprint: cp.Fingerprint,
		TransferPort:            inst.cfg.TransferPortStart + 1,
		TransferAddress:         net.JoinHostPort(inst.cfg.PublicHost, fmt.Sprint(inst.cfg.TransferPortStart+1)),
		UDPPort:                 4243,
	}
	second.ensureCache()
	inst.state.Bindings = append(inst.state.Bindings, second)
	// Widen the transfer range so Run can restore the second binding.
	inst.cfg.TransferPortEnd = second.TransferPort
	startServing(t, inst)
	addr := inst.cfg.ClaimAddr
	pin := inst.State().TLSPin

	// Without a network identifier two bindings match, so the tunnel is
	// ambiguous.
	if _, status, body := dialTunnel(t, addr, pin, &cp.TLSCert); status != 400 || !strings.Contains(body, "network_id is required") {
		t.Fatalf("ambiguous tunnel: %d %q", status, body)
	}
	// An unknown network is rejected.
	if _, status, body := dialTunnelQuery(t, addr, pin, &cp.TLSCert, "nw_unknown"); status != 403 || !strings.Contains(body, "not bound") {
		t.Fatalf("unknown network: %d %q", status, body)
	}
	// A certificate that matches no binding is rejected.
	master, err := pki.NewMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	other, err := pki.NewControlPlane("other", master, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, status, body := dialTunnelQuery(t, addr, pin, &other.TLSCert, "nw_two"); status != 403 {
		t.Fatalf("certificate mismatch: %d %q", status, body)
	}
	// The network selector routes to the matching binding.
	sess, status, body := dialTunnelQuery(t, addr, pin, &cp.TLSCert, "nw_two")
	if status != 200 {
		t.Fatalf("second binding tunnel: %d %q", status, body)
	}
	defer sess.Close()
	clientMux(t, sess)
	waitFor(t, 3*time.Second, func() bool {
		inst.mu.Lock()
		defer inst.mu.Unlock()
		return inst.tunnels["bind_two"] != nil
	})
}

// newControlPlane builds a provider control-plane identity for tunnel tests.
func newControlPlane(t *testing.T, name string) *pki.ControlPlane {
	t.Helper()
	master, err := pki.NewMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := pki.NewControlPlane(name, master, time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return cp
}

// TestTwoProvidersShareOneLighthouse proves one instance can serve two
// independent providers: each certificate routes only to the binding it owns,
// and both bindings keep distinct ports and live tunnels.
func TestTwoProvidersShareOneLighthouse(t *testing.T) {
	dir := t.TempDir()
	base := contiguousFreePorts(t, 2)
	p := freePort(t)
	if _, err := initTestState(testInitOptions{Dir: dir, Name: "lh", PublicHost: "127.0.0.1", ClaimPort: p,
		ClaimAddr: fmt.Sprintf("127.0.0.1:%d", p), AdminAddr: fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		TransferPortStart: base, TransferPortEnd: base + 1, UDPPortStart: 6101, UDPPortEnd: 6102}); err != nil {
		t.Fatal(err)
	}
	inst, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	cpA := newControlPlane(t, "provider-a")
	cpB := newControlPlane(t, "provider-b")
	binding := func(id, provider, network string, cp *pki.ControlPlane, port, udp int) *ProviderBinding {
		b := &ProviderBinding{
			ID: id, ProviderID: provider, ProviderName: provider, NetworkID: network,
			ControlPlaneFingerprint: cp.Fingerprint, TransferPort: port,
			TransferAddress: net.JoinHostPort(inst.cfg.PublicHost, fmt.Sprint(port)), UDPPort: udp,
		}
		b.ensureCache()
		return b
	}
	a := binding("bind_a", "pr_a", "nw_a", cpA, base, 6101)
	b := binding("bind_b", "pr_b", "nw_b", cpB, base+1, 6102)
	inst.mu.Lock()
	inst.state.Bindings = []*ProviderBinding{a, b}
	inst.mu.Unlock()
	startServing(t, inst)
	addr, pin := inst.cfg.ClaimAddr, inst.State().TLSPin

	sessA, status, body := dialTunnelQuery(t, addr, pin, &cpA.TLSCert, "nw_a")
	if status != 200 {
		t.Fatalf("Alice's tunnel: %d %q", status, body)
	}
	defer sessA.Close()
	clientMux(t, sessA)
	sessB, status, body := dialTunnelQuery(t, addr, pin, &cpB.TLSCert, "nw_b")
	if status != 200 {
		t.Fatalf("Bob's tunnel: %d %q", status, body)
	}
	defer sessB.Close()
	clientMux(t, sessB)
	waitFor(t, 3*time.Second, func() bool {
		inst.mu.Lock()
		defer inst.mu.Unlock()
		return inst.tunnels[a.ID] != nil && inst.tunnels[b.ID] != nil
	})

	// A provider certificate only selects that provider's bindings.
	if _, status, body := dialTunnelQuery(t, addr, pin, &cpA.TLSCert, "nw_b"); status != 403 {
		t.Fatalf("Alice reached Bob's network: %d %q", status, body)
	}
	if _, status, body := dialTunnelQuery(t, addr, pin, &cpB.TLSCert, "nw_a"); status != 403 {
		t.Fatalf("Bob reached Alice's network: %d %q", status, body)
	}

	st := inst.Status()
	if len(st.Bindings) != 2 {
		t.Fatalf("bindings: %+v", st.Bindings)
	}
	seenTransfer := map[int]bool{}
	seenUDP := map[int]bool{}
	for _, got := range st.Bindings {
		if !got.TunnelOnline {
			t.Fatalf("binding %s is offline: %+v", got.ID, got)
		}
		if seenTransfer[got.TransferPort] || seenUDP[got.UDPPort] {
			t.Fatalf("bindings share ports: %+v", st.Bindings)
		}
		seenTransfer[got.TransferPort] = true
		seenUDP[got.UDPPort] = true
	}
}
