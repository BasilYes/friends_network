package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/hostwire"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
)

func makeEntry(t *testing.T) (*LighthouseClient, *apiv1.HostEntry) {
	t.Helper()
	master, _ := pki.NewMasterKey()
	cp, err := pki.NewControlPlane("alice", master, time.Now().Add(-time.Minute), time.Now().AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	devPub, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	devKey := base64.StdEncoding.EncodeToString(devPub)
	nebPub, nebPriv, _ := pki.GenerateNebulaKey()
	state := apiv1.State{APIVersion: apiv1.Version, ProviderID: "pr", NetworkID: "nw",
		ControlPlanePublicKey: cp.SigningPublicKey()}
	plain, _ := json.Marshal(state)
	aad := pki.StateEnvelopeAAD("pr", "nw", "host", devKey, 7)
	box, err := pki.SealTo(nebPub, plain, aad)
	if err != nil {
		t.Fatal(err)
	}
	env := apiv1.StateEnvelope{ProviderID: "pr", NetworkID: "nw", HostID: "host", DeviceKey: devKey,
		Revision: 7, StateID: pki.StateID(box.Ciphertext), EphemeralPublicKey: box.EphemeralPublicKey,
		Nonce: box.Nonce, Ciphertext: box.Ciphertext}
	sig, err := cp.Sign([]byte(pki.StateEnvelopeCanonical(env)))
	if err != nil {
		t.Fatal(err)
	}
	env.Signature = base64.StdEncoding.EncodeToString(sig)
	entry := &apiv1.HostEntry{DeviceKey: devKey, HostID: "host", Revision: 7, StateID: env.StateID,
		IssuedAt: time.Now(), Envelope: env}
	client := &LighthouseClient{ProviderID: "pr", NetworkID: "nw", ControlPlanePublicKey: cp.SigningPublicKey(),
		DeviceKey: devPriv, NebulaPrivateKey: nebPriv}
	return client, entry
}

func TestOpenEntryVerifiesSignatureAndBinding(t *testing.T) {
	client, entry := makeEntry(t)
	pin := client.ControlPlanePublicKey
	state, err := client.openEntry(entry)
	if err != nil {
		t.Fatal(err)
	}
	if state.ProviderID != "pr" {
		t.Fatalf("state: %+v", state)
	}
	// Unknown signer.
	otherMaster, _ := pki.NewMasterKey()
	other, err := pki.NewControlPlane("mallory", otherMaster, time.Now().Add(-time.Minute), time.Now().AddDate(1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	client.ControlPlanePublicKey = other.SigningPublicKey()
	if _, err := client.openEntry(entry); err == nil {
		t.Fatal("accepted state signed by an unknown key")
	}
	client.ControlPlanePublicKey = pin
	// Wrong device key.
	bad := *entry
	bad.DeviceKey = "different"
	if _, err := client.openEntry(&bad); err == nil {
		t.Fatal("accepted a misbound device key")
	}
	// Tampered ciphertext.
	bad = *entry
	bad.Envelope = entry.Envelope
	bad.Envelope.Ciphertext = entry.Envelope.Ciphertext[:len(entry.Envelope.Ciphertext)-4] + "AAAA"
	bad.StateID = pki.StateID(bad.Envelope.Ciphertext)
	bad.Envelope.StateID = bad.StateID
	if _, err := client.openEntry(&bad); err == nil {
		t.Fatal("accepted tampered ciphertext")
	}
}

// deadLoopbackAddr returns a loopback address with nothing listening on it.
func deadLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// startTransferFake serves every connection with handle, mimicking a
// lighthouse transfer endpoint.
func startTransferFake(t *testing.T, handle func(conn net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handle(conn)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String()
}

// serveStateResult answers one host state request with res.
func serveStateResult(conn net.Conn, res apiv1.StateResult) {
	defer conn.Close()
	var auth apiv1.HostAuth
	if err := hostwire.ReadJSON(conn, &auth); err != nil {
		return
	}
	_ = hostwire.WriteJSON(conn, res)
}

// serveEnrollReply reads a relay acceptance and answers an enrollment with
// reply.
func serveEnrollReply(conn net.Conn, reply apiv1.EnrollmentReply) {
	defer conn.Close()
	var auth apiv1.HostAuth
	if err := hostwire.ReadJSON(conn, &auth); err != nil {
		return
	}
	if _, err := hostwire.ReadBlob(conn); err != nil {
		return
	}
	_ = hostwire.WriteJSON(conn, reply)
}

// sealEnrollmentResult seals a provider answer to the client's membership
// Nebula key, the way the provider-side relay does.
func sealEnrollmentResult(t *testing.T, c *LighthouseClient, result apiv1.EnrollmentResult) *apiv1.SealedBox {
	t.Helper()
	pub, err := nebulaPublicFromPrivate(c.NebulaPrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	box, err := pki.SealTo(pub, plain, pki.EnrollmentResultAAD(c.deviceKeyString()))
	if err != nil {
		t.Fatal(err)
	}
	return &box
}

// testInvite builds a structurally valid invite whose encryption key pair is
// known to the test.
func testInvite(t *testing.T) (*apiv1.Invite, []byte) {
	t.Helper()
	invPub, invPriv, err := pki.GenerateNebulaKey()
	if err != nil {
		t.Fatal(err)
	}
	inv := &apiv1.Invite{
		APIVersion: apiv1.Version, Token: "tok", ProviderID: "pr", ProviderName: "Alice",
		NetworkID: "nw", NetworkName: "family", ControlPlaneFingerprint: "sha256:cp",
		ControlPlanePublicKey:     "cp-key",
		InviteEncryptionPublicKey: base64.StdEncoding.EncodeToString(invPub),
		CAFingerprint:             "sha256:ca",
		TransferEndpoints:         []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: "127.0.0.1:1"}},
		ExpiresAt:                 time.Now().Add(time.Hour),
	}
	return inv, invPriv
}

func TestFetchStateNoEndpoints(t *testing.T) {
	client, _ := makeEntry(t)
	_, _, err := client.FetchState(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no advertised transfer endpoints") {
		t.Fatalf("missing-endpoints error: %v", err)
	}
}

func TestFetchStateFailoverBetweenEndpoints(t *testing.T) {
	client, entry := makeEntry(t)
	live := startTransferFake(t, func(conn net.Conn) {
		serveStateResult(conn, apiv1.StateResult{OK: true, Entry: entry})
	})
	client.Endpoints = []apiv1.TransferEndpoint{
		{LighthouseID: "lh", Address: deadLoopbackAddr(t)},
		{LighthouseID: "lh", Address: live},
	}
	entry2, state, err := client.FetchState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state == nil || state.ProviderID != "pr" {
		t.Fatalf("state: %+v", state)
	}
	if entry2 == nil || entry2.HostID != entry.HostID {
		t.Fatalf("entry: %+v", entry2)
	}
	if client.UsedEndpoint != live {
		t.Fatalf("UsedEndpoint = %q, want the live endpoint %q", client.UsedEndpoint, live)
	}
}

func TestFetchStateAllEndpointsDead(t *testing.T) {
	client, _ := makeEntry(t)
	dead1, dead2 := deadLoopbackAddr(t), deadLoopbackAddr(t)
	client.Endpoints = []apiv1.TransferEndpoint{
		{LighthouseID: "lh", Address: dead1},
		{LighthouseID: "lh", Address: dead2},
	}
	_, _, err := client.FetchState(context.Background())
	if err == nil {
		t.Fatal("all-dead fetch succeeded")
	}
	// A multi-endpoint transport failure is not a typed refusal.
	var apiErr *apiv1.ErrorResponse
	if errors.As(err, &apiErr) {
		t.Fatalf("dead endpoints produced a typed error: %v", err)
	}
	if !strings.Contains(err.Error(), "no lighthouse could serve state") {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, addr := range []string{dead1, dead2} {
		if !strings.Contains(err.Error(), addr) {
			t.Fatalf("error does not name endpoint %s: %v", addr, err)
		}
	}
	if client.UsedEndpoint != "" {
		t.Fatalf("UsedEndpoint = %q after total failure", client.UsedEndpoint)
	}
}

func TestFetchStateSingleEndpointFailure(t *testing.T) {
	client, _ := makeEntry(t)
	refusal := apiv1.APIError(apiv1.CodeNotFound, "host is revoked")
	cases := []struct {
		name      string
		reply     *apiv1.StateResult // nil: nothing listens on the endpoint
		wantTyped bool
		wantCode  string
	}{
		{
			name:      "typed refusal is preserved",
			reply:     &apiv1.StateResult{OK: false, Error: &refusal},
			wantTyped: true,
			wantCode:  apiv1.CodeNotFound,
		},
		{name: "dead endpoint returns the raw transport error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr := deadLoopbackAddr(t)
			if tc.reply != nil {
				addr = startTransferFake(t, func(conn net.Conn) { serveStateResult(conn, *tc.reply) })
			}
			client.Endpoints = []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: addr}}
			_, _, err := client.FetchState(context.Background())
			if err == nil {
				t.Fatal("fetch succeeded on a failing endpoint")
			}
			// A single-endpoint failure is returned unwrapped so the
			// sync layer can classify it.
			if strings.Contains(err.Error(), "no lighthouse could serve state") {
				t.Fatalf("single-endpoint failure was wrapped: %v", err)
			}
			var apiErr *apiv1.ErrorResponse
			if errors.As(err, &apiErr) != tc.wantTyped {
				t.Fatalf("typed = %v, want %v: %v", errors.As(err, &apiErr), tc.wantTyped, err)
			}
			if tc.wantTyped && apiErr.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q", apiErr.Code, tc.wantCode)
			}
			if client.UsedEndpoint != "" {
				t.Fatalf("UsedEndpoint = %q after failure", client.UsedEndpoint)
			}
		})
	}
}

func TestEnrollClientRequiresExactlyOneEndpoint(t *testing.T) {
	inv, _ := testInvite(t)
	zero := *inv
	zero.TransferEndpoints = nil
	if _, err := EnrollClient(&zero, nil, nil); err == nil || !strings.Contains(err.Error(), "exactly one lighthouse") {
		t.Fatalf("zero endpoints: %v", err)
	}
	two := *inv
	two.TransferEndpoints = append(two.TransferEndpoints, apiv1.TransferEndpoint{LighthouseID: "lh2", Address: "h2:1"})
	if _, err := EnrollClient(&two, nil, nil); err == nil || !strings.Contains(err.Error(), "exactly one lighthouse") {
		t.Fatalf("two endpoints: %v", err)
	}
	_, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	_, nebPriv, _ := pki.GenerateNebulaKey()
	c, err := EnrollClient(inv, devPriv, nebPriv)
	if err != nil {
		t.Fatal(err)
	}
	if c.ProviderID != "pr" || c.NetworkID != "nw" || c.LighthouseID != "lh" {
		t.Fatalf("client pinned to the wrong audience: %+v", c)
	}
	if c.ControlPlanePublicKey != inv.ControlPlanePublicKey {
		t.Fatalf("client did not pin the invite signing key: %+v", c)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].Address != inv.TransferEndpoints[0].Address {
		t.Fatalf("client endpoints: %+v", c.Endpoints)
	}
	if c.Timeout != 30*time.Second {
		t.Fatalf("client timeout = %v", c.Timeout)
	}
}

func TestEnrollRequiresSingleDesignatedEndpoint(t *testing.T) {
	client, _ := makeEntry(t)
	for _, n := range []int{0, 2} {
		eps := make([]apiv1.TransferEndpoint, n)
		for i := range eps {
			eps[i] = apiv1.TransferEndpoint{LighthouseID: "lh", Address: "127.0.0.1:1"}
		}
		client.Endpoints = eps
		inv, _ := testInvite(t)
		_, _, err := client.Enroll(context.Background(), inv, apiv1.DeviceInfo{}, "pub", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "exactly one designated lighthouse") {
			t.Fatalf("%d endpoints: %v", n, err)
		}
	}
}

func TestEnrollEndpointRejectsBadInviteKey(t *testing.T) {
	client, _ := makeEntry(t)
	short := base64.StdEncoding.EncodeToString(make([]byte, 31))
	cases := []struct {
		name string
		key  string
	}{
		{name: "not base64", key: "not base64 !!"},
		{name: "wrong key length", key: short},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inv, _ := testInvite(t)
			inv.InviteEncryptionPublicKey = tc.key
			client.Endpoints = []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: "127.0.0.1:1"}}
			_, _, err := client.enrollEndpoint(context.Background(), inv, "127.0.0.1:1",
				apiv1.DeviceInfo{}, "pub", nil, nil)
			if err == nil || !strings.Contains(err.Error(), "invite encryption key") {
				t.Fatalf("bad invite key accepted: %v", err)
			}
		})
	}
}

func TestEnrollEndpointRefusals(t *testing.T) {
	client, _ := makeEntry(t)
	inv, _ := testInvite(t)
	relayRefusal := apiv1.APIError(apiv1.CodeUsed, "invite already redeemed")
	resultRefusal := apiv1.APIError(apiv1.CodeForbidden, "device blocked")
	cases := []struct {
		name    string
		reply   apiv1.EnrollmentReply
		wantErr string
		typed   bool
	}{
		{
			name:    "typed relay error",
			reply:   apiv1.EnrollmentReply{Error: &relayRefusal},
			wantErr: "used",
			typed:   true,
		},
		{
			name:    "empty sealed response",
			reply:   apiv1.EnrollmentReply{},
			wantErr: "empty enrollment response",
		},
		{
			name: "undecryptable sealed response",
			reply: apiv1.EnrollmentReply{Sealed: &apiv1.SealedBox{
				EphemeralPublicKey: "!!", Nonce: "!!", Ciphertext: "!!",
			}},
			wantErr: "decrypt enrollment response",
		},
		{
			name:    "rejected without an error",
			reply:   apiv1.EnrollmentReply{Sealed: sealEnrollmentResult(t, client, apiv1.EnrollmentResult{OK: false})},
			wantErr: "enrollment rejected",
		},
		{
			name: "typed result error",
			reply: apiv1.EnrollmentReply{Sealed: sealEnrollmentResult(t, client,
				apiv1.EnrollmentResult{OK: false, Error: &resultRefusal})},
			wantErr: "forbidden",
			typed:   true,
		},
		{
			name:    "result without an entry",
			reply:   apiv1.EnrollmentReply{Sealed: sealEnrollmentResult(t, client, apiv1.EnrollmentResult{OK: true})},
			wantErr: "enrollment response has no state",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr := startTransferFake(t, func(conn net.Conn) { serveEnrollReply(conn, tc.reply) })
			client.Endpoints = []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: addr}}
			_, _, err := client.enrollEndpoint(context.Background(), inv, addr,
				apiv1.DeviceInfo{}, "pub", nil, nil)
			if err == nil {
				t.Fatal("refusing reply accepted")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
			var apiErr *apiv1.ErrorResponse
			if errors.As(err, &apiErr) != tc.typed {
				t.Fatalf("typed = %v, want %v: %v", errors.As(err, &apiErr), tc.typed, err)
			}
		})
	}
}

func TestEnrollReturnsSealedResult(t *testing.T) {
	client, entry := makeEntry(t)
	inv, _ := testInvite(t)
	addr := startTransferFake(t, func(conn net.Conn) {
		serveEnrollReply(conn, apiv1.EnrollmentReply{
			Sealed: sealEnrollmentResult(t, client, apiv1.EnrollmentResult{OK: true, Entry: entry}),
		})
	})
	client.Endpoints = []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: addr}}
	gotEntry, state, err := client.Enroll(context.Background(), inv,
		apiv1.DeviceInfo{Name: "laptop"}, "pub", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if state == nil || state.ProviderID != "pr" {
		t.Fatalf("state: %+v", state)
	}
	if gotEntry == nil || gotEntry.HostID != entry.HostID {
		t.Fatalf("entry: %+v", gotEntry)
	}
	if client.UsedEndpoint != addr {
		t.Fatalf("UsedEndpoint = %q, want %q", client.UsedEndpoint, addr)
	}
}

func TestEnrollRecoversLostResponseFromCache(t *testing.T) {
	client, entry := makeEntry(t)
	inv, invPriv := testInvite(t)
	accepted := make(chan apiv1.InviteAcceptance, 1)
	addr := startTransferFake(t, func(conn net.Conn) {
		defer conn.Close()
		var auth apiv1.HostAuth
		if err := hostwire.ReadJSON(conn, &auth); err != nil {
			return
		}
		switch auth.Purpose {
		case apiv1.PurposeEnroll:
			// The relay processes the acceptance, then the reply is
			// lost: the connection closes without answering.
			blob, err := hostwire.ReadBlob(conn)
			if err != nil {
				return
			}
			var box apiv1.SealedBox
			if err := json.Unmarshal(blob, &box); err != nil {
				return
			}
			plain, err := pki.OpenBox(invPriv, box,
				pki.InviteAcceptanceAAD(inv.ProviderID, inv.NetworkID, ids.HashToken(inv.Token)))
			if err != nil {
				return
			}
			var acc apiv1.InviteAcceptance
			if err := apiv1.DecodeStrictBytes(plain, &acc); err != nil {
				return
			}
			accepted <- acc
		case apiv1.PurposeState:
			// The processed acceptance is already in the cache.
			_ = hostwire.WriteJSON(conn, apiv1.StateResult{OK: true, Entry: entry})
		}
	})
	inv.TransferEndpoints[0].Address = addr
	client.Endpoints = []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: addr}}
	gotEntry, state, err := client.Enroll(context.Background(), inv,
		apiv1.DeviceInfo{Name: "laptop", OS: "linux"}, "nebula-pub",
		[]string{"10.9.0.0/24"}, []string{"192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if state == nil || state.ProviderID != "pr" {
		t.Fatalf("recovered state: %+v", state)
	}
	if gotEntry == nil || gotEntry.HostID != entry.HostID {
		t.Fatalf("recovered entry: %+v", gotEntry)
	}
	if client.UsedEndpoint != addr {
		t.Fatalf("UsedEndpoint = %q, want %q", client.UsedEndpoint, addr)
	}
	select {
	case acc := <-accepted:
		if acc.Token != inv.Token {
			t.Fatalf("acceptance token = %q", acc.Token)
		}
		if acc.ProviderID != "pr" || acc.NetworkID != "nw" {
			t.Fatalf("acceptance audience: %+v", acc)
		}
		if acc.DevicePublicKey != client.deviceKeyString() {
			t.Fatal("acceptance names a different device key")
		}
		if acc.Device.Name != "laptop" || acc.Device.OS != "linux" {
			t.Fatalf("acceptance device info: %+v", acc.Device)
		}
		if acc.NebulaPublicKey != "nebula-pub" {
			t.Fatalf("acceptance nebula key = %q", acc.NebulaPublicKey)
		}
		if len(acc.ExistingPrefixes) != 1 || acc.ExistingPrefixes[0] != "10.9.0.0/24" {
			t.Fatalf("acceptance prefixes: %v", acc.ExistingPrefixes)
		}
		if len(acc.ConflictingRoutes) != 1 || acc.ConflictingRoutes[0] != "192.0.2.0/24" {
			t.Fatalf("acceptance conflicting routes: %v", acc.ConflictingRoutes)
		}
	default:
		t.Fatal("the acceptance never reached the lighthouse")
	}
}
