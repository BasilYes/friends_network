package provider

import (
	"context"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/hostwire"
	"github.com/basilyes/friends_network/internal/ids"
	"github.com/basilyes/friends_network/internal/pki"
)

// relayInvite is an invite carrying a real per-invite X25519 key pair.
type relayInvite struct {
	svc    *Service
	net    *Network
	token  string
	inv    *Invite
	encPub []byte
}

func newRelayInvite(t *testing.T, svc *Service, n *Network, expires time.Time, lighthouseID string) *relayInvite {
	t.Helper()
	tok, err := ids.Token()
	if err != nil {
		t.Fatal(err)
	}
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := pki.Encrypt(svc.master, priv.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	rec := Invite{ID: newID("inv"), NetworkID: n.ID, TokenHash: ids.HashToken(tok),
		ExpiresAt: expires, CreatedAt: time.Now(),
		EncryptedPrivateKey: enc, EncryptionPublicKey: base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes()),
		LighthouseID: lighthouseID}
	if err := svc.store.CreateInvite(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	return &relayInvite{svc: svc, net: n, token: tok, inv: &rec, encPub: priv.PublicKey().Bytes()}
}

func (r *relayInvite) header() apiv1.InviteRelayHeader {
	return apiv1.InviteRelayHeader{
		APIVersion: apiv1.Version, ProviderID: r.svc.provider.ID, NetworkID: r.net.ID,
		LighthouseID: r.inv.LighthouseID, DeviceKey: "relay-device-key",
		InviteHash: ids.HashToken(r.token),
	}
}

// sealedAcceptance encrypts a valid acceptance to the invite key, letting the
// caller mutate the acceptance first.
func (r *relayInvite) sealedAcceptance(t *testing.T, mutate func(*apiv1.InviteAcceptance)) []byte {
	t.Helper()
	acc := apiv1.InviteAcceptance{
		APIVersion: apiv1.Version, ProviderID: r.svc.provider.ID, NetworkID: r.net.ID,
		Token: r.token, Device: apiv1.DeviceInfo{Name: "laptop", OS: "linux", Arch: "amd64", AgentVersion: "test"},
		// The header pins "relay-device-key", so a valid acceptance must
		// carry the same value.
		DevicePublicKey: "relay-device-key",
	}
	if mutate != nil {
		mutate(&acc)
	}
	plain, err := json.Marshal(acc)
	if err != nil {
		t.Fatal(err)
	}
	box, err := pki.SealTo(r.encPub, plain, pki.InviteAcceptanceAAD(r.svc.provider.ID, r.net.ID, ids.HashToken(r.token)))
	if err != nil {
		t.Fatal(err)
	}
	blob, err := json.Marshal(box)
	if err != nil {
		t.Fatal(err)
	}
	return blob
}

// runRelay drives handleInviteRelay over a fresh relay connection and returns
// the provider's single reply.
func runRelay(t *testing.T, svc *Service, lh LighthouseRecord, hdr apiv1.InviteRelayHeader, blob []byte) apiv1.EnrollmentReply {
	t.Helper()
	conn := newRelayConn()
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		_ = hostwire.WriteJSON(conn, hdr)
		_ = hostwire.WriteBlob(conn, blob)
	}()
	handlerDone := make(chan struct{})
	go func() {
		defer close(handlerDone)
		svc.handleInviteRelay(context.Background(), conn, lh)
	}()
	var reply apiv1.EnrollmentReply
	if err := hostwire.ReadJSON(conn, &reply); err != nil {
		t.Fatalf("reading relay reply: %v", err)
	}
	<-handlerDone
	<-writeDone
	return reply
}

func TestInviteRelayRejections(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	otherKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	invite := func(t *testing.T) *relayInvite {
		t.Helper()
		return newRelayInvite(t, svc, n, time.Now().Add(time.Hour), "lh_relay")
	}

	cases := []struct {
		name string
		code string
		msg  string
		run  func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte)
	}{
		{
			name: "unsupported api version",
			code: apiv1.CodeIncompatibleVersion,
			msg:  "unsupported relay API version",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				hdr := invite(t).header()
				hdr.APIVersion = "999"
				return hdr, hdr.LighthouseID, nil
			},
		},
		{
			name: "relay for another provider",
			code: apiv1.CodeForbidden,
			msg:  "different provider or lighthouse",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				hdr := invite(t).header()
				hdr.ProviderID = "pr_other"
				return hdr, hdr.LighthouseID, nil
			},
		},
		{
			name: "relay for another lighthouse",
			code: apiv1.CodeForbidden,
			msg:  "different provider or lighthouse",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				hdr := invite(t).header()
				hdr.LighthouseID = "lh_other"
				return hdr, "lh_relay", nil
			},
		},
		{
			name: "unknown invite",
			code: apiv1.CodeNotFound,
			msg:  "invite not found",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				hdr := invite(t).header()
				hdr.InviteHash = ids.HashToken("unknown-token")
				return hdr, hdr.LighthouseID, nil
			},
		},
		{
			name: "invite for another network",
			code: apiv1.CodeForbidden,
			msg:  "different network or lighthouse",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				hdr := invite(t).header()
				hdr.NetworkID = "nw_other"
				return hdr, hdr.LighthouseID, nil
			},
		},
		{
			name: "invite designated to another lighthouse",
			code: apiv1.CodeForbidden,
			msg:  "different network or lighthouse",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := newRelayInvite(t, svc, n, time.Now().Add(time.Hour), "lh_other")
				hdr := env.header()
				hdr.LighthouseID = "lh_relay"
				return hdr, "lh_relay", nil
			},
		},
		{
			name: "used invite",
			code: apiv1.CodeUsed,
			msg:  "already been used",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := invite(t)
				if ok, err := svc.store.MarkInviteUsed(ctx, env.inv.ID, "host_x"); err != nil || !ok {
					t.Fatalf("mark invite used: ok=%v err=%v", ok, err)
				}
				hdr := env.header()
				return hdr, hdr.LighthouseID, nil
			},
		},
		{
			name: "revoked invite",
			code: apiv1.CodeForbidden,
			msg:  "invite has been revoked",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := invite(t)
				if err := svc.store.RevokeInvite(ctx, env.inv.ID); err != nil {
					t.Fatal(err)
				}
				hdr := env.header()
				return hdr, hdr.LighthouseID, nil
			},
		},
		{
			name: "expired invite",
			code: apiv1.CodeExpired,
			msg:  "invite expired at",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := newRelayInvite(t, svc, n, time.Now().Add(-time.Minute), "lh_relay")
				hdr := env.header()
				return hdr, hdr.LighthouseID, nil
			},
		},
		{
			name: "invite key unavailable",
			code: apiv1.CodeUnavailable,
			msg:  "no longer available",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := invite(t)
				if err := svc.store.ClearInviteKey(ctx, env.inv.ID); err != nil {
					t.Fatal(err)
				}
				hdr := env.header()
				return hdr, hdr.LighthouseID, nil
			},
		},
		{
			name: "invalid acceptance envelope",
			code: apiv1.CodeBadRequest,
			msg:  "invalid acceptance envelope",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				hdr := invite(t).header()
				return hdr, hdr.LighthouseID, []byte("not json")
			},
		},
		{
			name: "undecryptable acceptance",
			code: apiv1.CodeUnauthorized,
			msg:  "could not be decrypted",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := invite(t)
				box, err := pki.SealTo(otherKey.PublicKey().Bytes(), []byte(`{}`),
					pki.InviteAcceptanceAAD(svc.provider.ID, n.ID, ids.HashToken(env.token)))
				if err != nil {
					t.Fatal(err)
				}
				blob, err := json.Marshal(box)
				if err != nil {
					t.Fatal(err)
				}
				hdr := env.header()
				return hdr, hdr.LighthouseID, blob
			},
		},
		{
			name: "invalid acceptance",
			code: apiv1.CodeBadRequest,
			msg:  "invalid acceptance",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := invite(t)
				box, err := pki.SealTo(env.encPub, []byte(`{"api_version":1}`),
					pki.InviteAcceptanceAAD(svc.provider.ID, n.ID, ids.HashToken(env.token)))
				if err != nil {
					t.Fatal(err)
				}
				blob, err := json.Marshal(box)
				if err != nil {
					t.Fatal(err)
				}
				hdr := env.header()
				return hdr, hdr.LighthouseID, blob
			},
		},
		{
			name: "acceptance for another provider",
			code: apiv1.CodeForbidden,
			msg:  "different provider or network",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := invite(t)
				hdr := env.header()
				return hdr, hdr.LighthouseID, env.sealedAcceptance(t, func(a *apiv1.InviteAcceptance) {
					a.ProviderID = "pr_other"
				})
			},
		},
		{
			name: "acceptance for another network",
			code: apiv1.CodeForbidden,
			msg:  "different provider or network",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := invite(t)
				hdr := env.header()
				return hdr, hdr.LighthouseID, env.sealedAcceptance(t, func(a *apiv1.InviteAcceptance) {
					a.NetworkID = "nw_other"
				})
			},
		},
		{
			name: "acceptance device key does not match preamble",
			code: apiv1.CodeUnauthorized,
			msg:  "device key does not match",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := invite(t)
				hdr := env.header()
				return hdr, hdr.LighthouseID, env.sealedAcceptance(t, func(a *apiv1.InviteAcceptance) {
					a.DevicePublicKey = "a-different-device-key"
				})
			},
		},
		{
			name: "acceptance token does not match invite",
			code: apiv1.CodeForbidden,
			msg:  "token does not match",
			run: func(t *testing.T) (apiv1.InviteRelayHeader, string, []byte) {
				env := invite(t)
				hdr := env.header()
				return hdr, hdr.LighthouseID, env.sealedAcceptance(t, func(a *apiv1.InviteAcceptance) {
					a.Token = "other-token"
				})
			},
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			hdr, lhID, blob := tt.run(t)
			reply := runRelay(t, svc, LighthouseRecord{ID: lhID, InstanceID: lhID}, hdr, blob)
			if reply.Error == nil {
				t.Fatalf("expected a relay rejection, got %+v", reply)
			}
			if reply.Error.Code != tt.code {
				t.Fatalf("code = %q, want %q (message %q)", reply.Error.Code, tt.code, reply.Error.Message)
			}
			if !strings.Contains(reply.Error.Message, tt.msg) {
				t.Fatalf("message %q does not contain %q", reply.Error.Message, tt.msg)
			}
			if reply.Sealed != nil {
				t.Fatal("rejected relay returned a sealed result")
			}
		})
	}
}

func TestInviteRelayEndToEnd(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	env := newRelayInvite(t, svc, n, time.Now().Add(time.Hour), "lh_relay")

	nebPub, nebPriv, _ := pki.GenerateNebulaKey()
	_, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	devKey := base64.StdEncoding.EncodeToString(devPriv.Public().(ed25519.PublicKey))
	acc := apiv1.InviteAcceptance{
		APIVersion: apiv1.Version, ProviderID: svc.provider.ID, NetworkID: n.ID,
		Token: env.token, Device: apiv1.DeviceInfo{Name: "laptop", OS: "linux", Arch: "amd64", AgentVersion: "test"},
		NebulaPublicKey: pki.NebulaPublicPEM(nebPub), DevicePublicKey: devKey,
	}
	plain, err := json.Marshal(acc)
	if err != nil {
		t.Fatal(err)
	}
	box, err := pki.SealTo(env.encPub, plain, pki.InviteAcceptanceAAD(svc.provider.ID, n.ID, ids.HashToken(env.token)))
	if err != nil {
		t.Fatal(err)
	}
	blob, err := json.Marshal(box)
	if err != nil {
		t.Fatal(err)
	}
	hdr := env.header()
	hdr.DeviceKey = devKey

	reply := runRelay(t, svc, LighthouseRecord{ID: env.inv.LighthouseID, InstanceID: env.inv.LighthouseID}, hdr, blob)
	if reply.Error != nil {
		t.Fatalf("relay enrollment failed: %s: %s", reply.Error.Code, reply.Error.Message)
	}
	if reply.Sealed == nil {
		t.Fatal("relay returned no sealed result")
	}

	// The reply is sealed to the host's Nebula key and bound to the device
	// key.
	resultPlain, err := pki.OpenBox(nebPriv, *reply.Sealed, pki.EnrollmentResultAAD(devKey))
	if err != nil {
		t.Fatalf("opening sealed result: %v", err)
	}
	var result apiv1.EnrollmentResult
	if err := json.Unmarshal(resultPlain, &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Entry == nil {
		t.Fatalf("enrollment result = %+v", result)
	}

	hosts, err := svc.store.ListHosts(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 1 {
		t.Fatalf("network has %d hosts, want 1", len(hosts))
	}
	if result.Entry.HostID != hosts[0].ID || result.Entry.DeviceKey != devKey {
		t.Fatalf("entry = %+v, want host %s for device %s", result.Entry, hosts[0].ID, devKey)
	}
	used, err := svc.store.GetInviteByHash(ctx, ids.HashToken(env.token))
	if err != nil {
		t.Fatal(err)
	}
	if used.UsedAt == nil {
		t.Fatal("relay enrollment did not consume the invite")
	}
}

func TestInviteRelayDistinguishesRegistrationAndInstance(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	// The invite's foreign key points at the provider-local registration.
	nebPub, _, _ := pki.GenerateNebulaKey()
	_, devPriv, _ := ed25519.GenerateKey(rand.Reader)
	devKey := base64.StdEncoding.EncodeToString(devPriv.Public().(ed25519.PublicKey))
	env := newRelayInvite(t, svc, n, time.Now().Add(time.Hour), "lh_local")
	hdr := env.header()
	hdr.LighthouseID = "lh_instance"
	hdr.DeviceKey = devKey
	lh := LighthouseRecord{ID: "lh_local", InstanceID: "lh_instance"}
	blob := env.sealedAcceptance(t, func(a *apiv1.InviteAcceptance) {
		a.DevicePublicKey = devKey
		a.NebulaPublicKey = pki.NebulaPublicPEM(nebPub)
	})
	reply := runRelay(t, svc, lh, hdr, blob)
	if reply.Error != nil {
		t.Fatalf("matching registration and instance rejected: %+v", reply.Error)
	}

	// A header naming another instance is refused.
	bad := hdr
	bad.InviteHash = ids.HashToken("other")
	bad.LighthouseID = "lh_other"
	bad.NetworkID = n.ID
	// Use a fresh invite because the first one was consumed.
	env2 := newRelayInvite(t, svc, n, time.Now().Add(time.Hour), "lh_local")
	bad.InviteHash = ids.HashToken(env2.token)
	reply = runRelay(t, svc, lh, bad, env2.sealedAcceptance(t, nil))
	if reply.Error == nil || reply.Error.Code != apiv1.CodeForbidden {
		t.Fatalf("mismatched instance accepted: %+v", reply)
	}

	// An invite designated to another local registration is refused even when
	// the instance ID matches.
	env3 := newRelayInvite(t, svc, n, time.Now().Add(time.Hour), "lh_other_local")
	hdr3 := env3.header()
	hdr3.LighthouseID = "lh_instance"
	reply = runRelay(t, svc, lh, hdr3, env3.sealedAcceptance(t, nil))
	if reply.Error == nil || reply.Error.Code != apiv1.CodeForbidden || !strings.Contains(reply.Error.Message, "different network or lighthouse") {
		t.Fatalf("mismatched registration accepted: %+v", reply)
	}
}
