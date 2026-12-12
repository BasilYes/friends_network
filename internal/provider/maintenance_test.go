package provider

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/pki"
)

// newStoredLighthouse creates a lighthouse record in the store whose
// certificate was signed by the network's active CA.
func newStoredLighthouse(t *testing.T, svc *Service, n *Network) *LighthouseRecord {
	t.Helper()
	ctx := context.Background()
	caRec, err := svc.store.GetActiveCA(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := pki.UnlockCA(caRec.CertPEM, caRec.KeyEnc, svc.master)
	if err != nil {
		t.Fatal(err)
	}
	nebPub, _, _ := pki.GenerateNebulaKey()
	addrs, err := svc.AllocateLighthouseAddresses(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	hc, err := ca.Sign("lighthouse-test", addrs, []string{"lighthouse"}, nebPub,
		now.Add(-time.Minute), now.Add(svc.CertLifetime()))
	if err != nil {
		t.Fatal(err)
	}
	id := newID("lh")
	rec := LighthouseRecord{
		ID: id, NetworkID: n.ID, ProviderID: svc.provider.ID,
		IdentityPubKey: "identity", TLSPin: "pin", TunnelAddress: "127.0.0.1:1",
		TransferPort: 20000, TransferAddress: id + ":20000",
		UnderlayAddress: "lh.example:4242", UDPPort: 4242,
		NebulaPubKey: pki.NebulaPublicPEM(nebPub), CertPEM: hc.CertPEM,
		NebulaIP: firstIP(addrStrings(addrs)), NebulaIPs: addrStrings(addrs),
		Groups: []string{"lighthouse"}, Status: "ready",
		LastSeen: now, CreatedAt: now,
	}
	if err := svc.store.CreateLighthouse(ctx, rec); err != nil {
		t.Fatal(err)
	}
	return &rec
}

func TestRenewLighthouseCertificateNotDue(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := newStoredLighthouse(t, svc, n)

	_, err = svc.RenewLighthouseCertificate(ctx, rec.ID)
	if err == nil || !strings.Contains(err.Error(), "not due") {
		t.Fatalf("fresh certificate was renewed: %v", err)
	}
	fresh, err := svc.store.GetLighthouse(ctx, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.CertPEM != rec.CertPEM {
		t.Fatal("record changed despite refusing renewal")
	}
}

func TestRenewLighthouseCertificateAtHalfLife(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := newStoredLighthouse(t, svc, n)
	oldCert, err := pki.ParseCertificate([]byte(rec.CertPEM))
	if err != nil {
		t.Fatal(err)
	}
	oldFP, err := oldCert.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}

	// Age the provider clock past the certificate half-life.
	realNow := svc.Now
	svc.Now = func() time.Time { return time.Now().Add(46 * 24 * time.Hour) }
	defer func() { svc.Now = realNow }()

	fresh, err := svc.RenewLighthouseCertificate(ctx, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	newCert, err := pki.ParseCertificate([]byte(fresh.CertPEM))
	if err != nil {
		t.Fatal(err)
	}
	newFP, err := newCert.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if newFP == oldFP || fresh.CertPEM == rec.CertPEM {
		t.Fatal("lighthouse certificate was not re-signed")
	}
	if fresh.Status != "ready" {
		t.Fatalf("status = %q, want ready", fresh.Status)
	}
	if len(fresh.OverlayIPs()) == 0 {
		t.Fatal("renewal lost the overlay addresses")
	}
	// The store record was updated in place.
	stored, err := svc.store.GetLighthouse(ctx, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.CertPEM != fresh.CertPEM {
		t.Fatal("store was not updated with the renewed certificate")
	}
}

func TestRenewLighthouseCertificateFailurePaths(t *testing.T) {
	ctx := context.Background()

	t.Run("unknown lighthouse", func(t *testing.T) {
		svc := newTestService(t)
		if _, err := svc.RenewLighthouseCertificate(ctx, "lh_nope"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("unparsable certificate", func(t *testing.T) {
		svc := newTestService(t)
		n, err := svc.CreateNetwork(ctx, "family", nil)
		if err != nil {
			t.Fatal(err)
		}
		rec := newStoredLighthouse(t, svc, n)
		if err := svc.store.UpdateLighthouseCert(ctx, rec.ID, "not-a-cert", rec.OverlayIPs(), rec.Groups); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RenewLighthouseCertificate(ctx, rec.ID); err == nil {
			t.Fatal("renewed an unparsable certificate")
		}
	})

	t.Run("no active CA", func(t *testing.T) {
		svc := newTestService(t)
		n, err := svc.CreateNetwork(ctx, "family", nil)
		if err != nil {
			t.Fatal(err)
		}
		rec := newStoredLighthouse(t, svc, n)
		ca, err := svc.store.GetActiveCA(ctx, n.ID)
		if err != nil {
			t.Fatal(err)
		}
		realNow := svc.Now
		svc.Now = func() time.Time { return time.Now().Add(46 * 24 * time.Hour) }
		defer func() { svc.Now = realNow }()
		if err := svc.store.SetCAStatus(ctx, ca.ID, CAStatusRetired); err != nil {
			t.Fatal(err)
		}
		_, err = svc.RenewLighthouseCertificate(ctx, rec.ID)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound from GetActiveCA", err)
		}
	})

	t.Run("unparsable nebula key", func(t *testing.T) {
		svc := newTestService(t)
		n, err := svc.CreateNetwork(ctx, "family", nil)
		if err != nil {
			t.Fatal(err)
		}
		rec := newStoredLighthouse(t, svc, n)
		realNow := svc.Now
		svc.Now = func() time.Time { return time.Now().Add(46 * 24 * time.Hour) }
		defer func() { svc.Now = realNow }()
		// Corrupt the stored Nebula public key directly; no store setter
		// exists for this column.
		if _, err := svc.store.DB().ExecContext(ctx,
			`UPDATE lighthouses SET nebula_pubkey='junk' WHERE id=?`, rec.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RenewLighthouseCertificate(ctx, rec.ID); err == nil {
			t.Fatal("renewed with an unparsable Nebula public key")
		}
	})
}
