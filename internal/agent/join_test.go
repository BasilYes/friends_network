package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/agentconfig"
	"github.com/basilyes/friends_network/internal/apiv1"
)

// joinInvite builds a syntactically valid invite for provider p / network n.
// The trust anchors deliberately do not exist as real keys: every test in this
// file stops before any dialing.
func joinInvite() apiv1.Invite {
	return apiv1.Invite{APIVersion: apiv1.Version, Token: "t", ProviderID: "p", ProviderName: "Alice",
		NetworkID: "n", NetworkName: "family", ControlPlaneFingerprint: "sha256:cp",
		ControlPlanePublicKey: "cp-key", InviteEncryptionPublicKey: "enc-key", CAFingerprint: "sha256:ca",
		TransferEndpoints: []apiv1.TransferEndpoint{{LighthouseID: "lh", Address: "127.0.0.1:1"}},
		ExpiresAt:         time.Now().Add(time.Hour)}
}

func TestJoinFingerprintMismatchBeforeEnrollment(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inv := joinInvite()
	link, err := inviteEncode(inv)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		cp, ca  string
		wantErr string
	}{
		// The CA pin branch is only exercised here; integration covers the
		// control-plane one.
		{name: "CA pin mismatch", cp: inv.ControlPlaneFingerprint, ca: "sha256:other-ca", wantErr: "CA fingerprint mismatch"},
		{name: "control-plane pin mismatch", cp: "sha256:other-cp", ca: inv.CAFingerprint, wantErr: "control-plane fingerprint mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := a.Join(context.Background(), link, JoinOptions{
				Yes: true, ExpectedControlPlane: tc.cp, ExpectedCA: tc.ca,
			})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("mismatch accepted: %v", err)
			}
		})
	}
}

func TestJoinRefusesDuplicateMembership(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.Cfg.UpsertMembership(agentconfig.Membership{
		Key: agentconfig.MembershipKey("p", "n"), ProviderID: "p", NetworkID: "n",
	})
	inv := joinInvite()
	link, err := inviteEncode(inv)
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.Join(context.Background(), link, JoinOptions{
		Yes: true, ExpectedControlPlane: inv.ControlPlaneFingerprint, ExpectedCA: inv.CAFingerprint,
	})
	if err == nil || !strings.Contains(err.Error(), "already has a membership in Alice/family") {
		t.Fatalf("duplicate membership accepted: %v", err)
	}
}

func TestJoinInteractivePreviewCarriesTrustAnchors(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inv := joinInvite()
	link, err := inviteEncode(inv)
	if err != nil {
		t.Fatal(err)
	}
	var preview JoinPreview
	_, err = a.Join(context.Background(), link, JoinOptions{Confirm: func(p JoinPreview) error {
		preview = p
		return errors.New("user declined")
	}})
	if err == nil || !strings.Contains(err.Error(), "user declined") {
		t.Fatalf("declined confirmation: %v", err)
	}
	// Interactive enrollment must show both trust anchors before anything is
	// sent, so the owner can compare them out of band.
	if preview.ControlPlaneFingerprint != inv.ControlPlaneFingerprint {
		t.Fatalf("preview control-plane pin = %q, want %q", preview.ControlPlaneFingerprint, inv.ControlPlaneFingerprint)
	}
	if preview.CAFingerprint != inv.CAFingerprint {
		t.Fatalf("preview CA fingerprint = %q, want %q", preview.CAFingerprint, inv.CAFingerprint)
	}
	if preview.ProviderName != "Alice" || preview.NetworkName != "family" {
		t.Fatalf("preview identity: %+v", preview)
	}
	if len(preview.Endpoints) != 1 || preview.Endpoints[0] != "127.0.0.1:1" {
		t.Fatalf("preview endpoints: %v", preview.Endpoints)
	}
	if preview.ExpiresAt.IsZero() || !preview.ExpiresAt.After(time.Now()) {
		t.Fatalf("preview expiry not carried: %v", preview.ExpiresAt)
	}
}
