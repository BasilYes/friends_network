package lighthouse

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/signing"
	"github.com/basilyes/friends_network/internal/tunnel"
)

func TestValidateHostAuth(t *testing.T) {
	b := &ProviderBinding{ProviderID: "pr_1", NetworkID: "nw_1"}
	const lhID = "lh_1"
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	deviceKey := signing.PublicKeyHeader(pub)
	now := time.Now().Unix()

	signed := func(purpose, inviteHash string, ts int64) apiv1.HostAuth {
		sig := signing.SignHost(priv, b.ProviderID, b.NetworkID, lhID, purpose, deviceKey, inviteHash, ts, "nonce")
		return apiv1.HostAuth{
			APIVersion: apiv1.Version, ProviderID: b.ProviderID, NetworkID: b.NetworkID,
			LighthouseID: lhID, DeviceKey: deviceKey, Purpose: purpose, InviteHash: inviteHash,
			Timestamp: ts, Nonce: "nonce", Signature: sig,
		}
	}

	cases := []struct {
		name      string
		auth      apiv1.HostAuth
		tamper    func(*apiv1.HostAuth)
		wantErr   string
		wantStale bool
	}{
		{name: "valid state preamble", auth: signed(apiv1.PurposeState, "", now)},
		{name: "valid enroll preamble", auth: signed(apiv1.PurposeEnroll, "invite-hash", now)},
		{
			name:    "wrong api version",
			auth:    signed(apiv1.PurposeState, "", now),
			tamper:  func(a *apiv1.HostAuth) { a.APIVersion = "999" },
			wantErr: "unsupported API version",
		},
		{
			name:    "wrong provider",
			auth:    signed(apiv1.PurposeState, "", now),
			tamper:  func(a *apiv1.HostAuth) { a.ProviderID = "pr_2" },
			wantErr: "different provider or network",
		},
		{
			name:    "wrong network",
			auth:    signed(apiv1.PurposeState, "", now),
			tamper:  func(a *apiv1.HostAuth) { a.NetworkID = "nw_2" },
			wantErr: "different provider or network",
		},
		{
			name:    "wrong lighthouse",
			auth:    signed(apiv1.PurposeState, "", now),
			tamper:  func(a *apiv1.HostAuth) { a.LighthouseID = "lh_2" },
			wantErr: "different lighthouse",
		},
		{
			name:    "enroll without an invite hash",
			auth:    signed(apiv1.PurposeEnroll, "", now),
			wantErr: "enrollment preamble has no invite hash",
		},
		{
			name:    "state preamble carries an invite hash",
			auth:    signed(apiv1.PurposeState, "invite-hash", now),
			wantErr: "state preamble carries an invite hash",
		},
		{
			name:      "timestamp outside the clock skew",
			auth:      signed(apiv1.PurposeState, "", now-int64(3*signing.MaxClockSkew/time.Second)),
			wantErr:   "timestamp",
			wantStale: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			auth := tc.auth
			if tc.tamper != nil {
				tc.tamper(&auth)
			}
			err := validateHostAuth(auth, b, lhID)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got %v, want %q", err, tc.wantErr)
			}
			if tc.wantStale && !errors.Is(err, signing.ErrStale) {
				t.Fatalf("stale preamble returned %v, want ErrStale", err)
			}
		})
	}
}

func TestMaintenanceStopsOnContextCancel(t *testing.T) {
	i, _ := cacheInstance(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		i.maintenance(ctx)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("maintenance did not stop when the context was cancelled")
	}
}

func TestReportObservationsDeliveredToProviderTunnel(t *testing.T) {
	i, _ := cacheInstance(t)
	if err := i.recordObservation(testBindingID, "dev1", "host1", 7, time.Now()); err != nil {
		t.Fatal(err)
	}
	// The lighthouse side of a provider tunnel: the mux writes toward the
	// peer and reads the peer's answers.
	lhOut, peerIn := net.Pipe()
	peerOut, lhIn := net.Pipe()
	mux := tunnel.NewMux(lhOut, nil, nil, nil)
	go mux.Run(lhIn)
	t.Cleanup(func() {
		mux.CloseAll()
		lhOut.Close()
		peerIn.Close()
		peerOut.Close()
		lhIn.Close()
	})
	at := &activeTunnel{mux: mux, stop: make(chan struct{}), done: make(chan struct{})}
	i.mu.Lock()
	if i.tunnels == nil {
		i.tunnels = map[string]*activeTunnel{}
	}
	i.tunnels[testBindingID] = at
	i.mu.Unlock()

	go i.reportObservationsForBinding(context.Background(), testBindingID)

	_ = peerIn.SetReadDeadline(time.Now().Add(2 * time.Second))
	f, err := tunnel.ReadFrame(peerIn)
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != tunnel.FrameControl || f.StreamID != 0 || len(f.Payload) == 0 || f.Payload[0] != 0 {
		t.Fatalf("observation not sent as a control request: %+v", f)
	}
	var msg apiv1.TunnelControl
	if err := apiv1.DecodeStrictBytes(f.Payload[1:], &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Type != apiv1.TunnelControlObserve || len(msg.Observed) != 1 {
		t.Fatalf("%+v", msg)
	}
	obs := msg.Observed[0]
	if obs.DeviceKey != "dev1" || obs.HostID != "host1" || obs.Revision != 7 {
		t.Fatalf("%+v", obs)
	}
	// Answer so the control exchange completes.
	if err := tunnel.WriteFrame(peerOut, tunnel.Frame{Type: tunnel.FrameControl, StreamID: 0, Payload: []byte{1}}); err != nil {
		t.Fatal(err)
	}
}
