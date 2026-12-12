package provider

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// closedPort returns a loopback port that is (almost certainly) not
// listening, so dials fail immediately.
func closedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func TestCreateInviteRollsBackWhenPublishFails(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	// A registered lighthouse whose tunnel endpoint is unreachable, so the
	// invite hash can never be published.
	rec := LighthouseRecord{
		ID: newID("lh"), NetworkID: n.ID, ProviderID: svc.provider.ID,
		IdentityPubKey: "identity", TLSPin: "pin",
		TunnelAddress: fmt.Sprintf("127.0.0.1:%d", closedPort(t)),
		TransferPort:  20000, TransferAddress: "lh.example:20000",
		UnderlayAddress: "lh.example:4242", UDPPort: 4242,
		NebulaPubKey: "neb", Status: "claimed", CreatedAt: time.Now(),
	}
	if err := svc.store.CreateLighthouse(ctx, rec); err != nil {
		t.Fatal(err)
	}

	res, err := svc.CreateInvite(ctx, "family", time.Hour, "laptop", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "publish invite to lighthouse") {
		t.Fatalf("CreateInvite unexpectedly succeeded: %v", err)
	}
	if res != nil {
		t.Fatal("CreateInvite returned a result despite failing")
	}

	// The invite never became usable: it is revoked and its per-invite key is
	// discarded so no key material survives the failed creation.
	rows, err := svc.store.ListInvites(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("network has %d invites, want 1", len(rows))
	}
	inv := rows[0]
	if inv.RevokedAt == nil {
		t.Fatal("failed invite was not revoked")
	}
	if len(inv.EncryptedPrivateKey) != 0 || inv.EncryptionPublicKey != "" {
		t.Fatalf("failed invite kept its key material: %+v", inv)
	}
}
