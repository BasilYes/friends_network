package lighthouse

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/basilyes/friends_network/internal/apiv1"
	"github.com/basilyes/friends_network/internal/pki"
)

func controlResult(t *testing.T, payload []byte) apiv1.ProvisionResult {
	t.Helper()
	var pr apiv1.ProvisionResult
	if err := json.Unmarshal(payload, &pr); err != nil {
		t.Fatalf("bad provision result %q: %v", payload, err)
	}
	return pr
}

func TestHandleControlDispatch(t *testing.T) {
	t.Run("invalid json", func(t *testing.T) {
		i, _ := cacheInstance(t)
		resp, err := i.handleControl(testBindingID, []byte(`{"type":`))
		if err != nil {
			t.Fatal(err)
		}
		pr := controlResult(t, resp)
		if pr.OK || !strings.Contains(pr.Message, "invalid control message") {
			t.Fatalf("%+v", pr)
		}
	})

	t.Run("unknown control type", func(t *testing.T) {
		i, _ := cacheInstance(t)
		payload, err := json.Marshal(apiv1.TunnelControl{Type: "mystery"})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := i.handleControl(testBindingID, payload)
		if err != nil {
			t.Fatal(err)
		}
		if pr := controlResult(t, resp); pr.OK || pr.Message != "unknown control message type" {
			t.Fatalf("%+v", pr)
		}
	})

	t.Run("provision without a payload", func(t *testing.T) {
		i, _ := cacheInstance(t)
		payload, err := json.Marshal(apiv1.TunnelControl{Type: apiv1.TunnelControlProvision})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := i.handleControl(testBindingID, payload)
		if err != nil {
			t.Fatal(err)
		}
		if pr := controlResult(t, resp); pr.OK || pr.Message != "missing provisioning payload" {
			t.Fatalf("%+v", pr)
		}
	})

	t.Run("cache update applies", func(t *testing.T) {
		i, _ := cacheInstance(t)
		up := &apiv1.CacheUpdate{Revision: 4, Mode: apiv1.CacheModeSnapshot,
			HostsPut: []apiv1.HostEntry{entry("d9", 4, "ct9")}}
		payload, err := json.Marshal(apiv1.TunnelControl{Type: apiv1.TunnelControlUpdate, Update: up})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := i.handleControl(testBindingID, payload)
		if err != nil {
			t.Fatal(err)
		}
		if pr := controlResult(t, resp); !pr.OK {
			t.Fatalf("%+v", pr)
		}
		if e, ok := i.lookupState(testBindingID, "d9"); !ok || e.Revision != 4 {
			t.Fatalf("update not applied: %+v", e)
		}
	})

	t.Run("revoke tears down the association", func(t *testing.T) {
		dir, _ := initInstance(t)
		inst, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer inst.Close()
		b := &ProviderBinding{ID: "bind_revoke", ProviderID: "pr_revoke", NetworkID: "nw", TransferPort: freePort(t)}
		inst.mu.Lock()
		inst.state.Bindings = []*ProviderBinding{b}
		inst.mu.Unlock()
		payload, err := json.Marshal(apiv1.TunnelControl{Type: apiv1.TunnelControlRevoke,
			Revoke: &apiv1.TunnelRevoke{Reason: "unit revocation"}})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := inst.handleControl(b.ID, payload)
		if err != nil {
			t.Fatal(err)
		}
		if pr := controlResult(t, resp); !pr.OK || pr.Message != "unit revocation" {
			t.Fatalf("%+v", pr)
		}
		// The teardown is deferred so the provider can finish its exchange;
		// afterwards only this binding is gone and no claim code was minted.
		waitFor(t, 3*time.Second, func() bool {
			st := inst.State()
			return len(st.Bindings) == 0 && st.ClaimCodeHash == ""
		})
	})
}

func TestHandleProvisionGuards(t *testing.T) {
	t.Run("no approved provider", func(t *testing.T) {
		dir, _ := initInstance(t)
		inst, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer inst.Close()
		resp, err := inst.handleProvision("bind_missing", &apiv1.LighthouseConfig{APIVersion: apiv1.Version})
		if err != nil {
			t.Fatal(err)
		}
		if pr := controlResult(t, resp); pr.OK || pr.Message != "no approved provider" {
			t.Fatalf("%+v", pr)
		}
	})

	t.Run("configuration for a different provider", func(t *testing.T) {
		dir, _ := initInstance(t)
		inst, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer inst.Close()
		b := &ProviderBinding{ID: "bind_a", ProviderID: "pr_a", NetworkID: "nw_a"}
		inst.mu.Lock()
		inst.state.Bindings = []*ProviderBinding{b}
		inst.mu.Unlock()
		cfg, _ := testConfig(t) // ProviderID pr_test, NetworkID nw_test
		resp, err := inst.handleProvision(b.ID, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if pr := controlResult(t, resp); pr.OK || !strings.Contains(pr.Message, "different provider or network") {
			t.Fatalf("%+v", pr)
		}
	})

	t.Run("listen port must match the binding", func(t *testing.T) {
		dir, _ := initInstance(t)
		inst, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer inst.Close()
		b := &ProviderBinding{ID: "bind_a", ProviderID: "pr_test", NetworkID: "nw_test", UDPPort: 6001}
		inst.mu.Lock()
		inst.state.Bindings = []*ProviderBinding{b}
		inst.mu.Unlock()
		cfg, _ := testConfig(t) // ListenPort 4242
		resp, err := inst.handleProvision(b.ID, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if pr := controlResult(t, resp); pr.OK || !strings.Contains(pr.Message, "does not match the binding's UDP port") {
			t.Fatalf("%+v", pr)
		}
	})
}

func TestValidateConfigAuthority(t *testing.T) {
	cfg, inst := testConfig(t)

	// A local CA for the lighthouse-certificate-is-a-CA case.
	master, err := pki.NewMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	ca, err := pki.NewCA("authority-ca", []netip.Prefix{netip.MustParsePrefix("fd12:3456:789a::/64")},
		time.Now().Add(-time.Hour), time.Now().AddDate(1, 0, 0), master)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		mutate  func(*apiv1.LighthouseConfig)
		wantErr string
	}{
		{
			name:    "missing underlay",
			mutate:  func(c *apiv1.LighthouseConfig) { c.Underlay = "" },
			wantErr: "missing public underlay address",
		},
		{
			name:    "missing overlay addresses",
			mutate:  func(c *apiv1.LighthouseConfig) { c.OverlayIPs = nil },
			wantErr: "missing overlay addresses",
		},
		{
			name:    "missing certificate",
			mutate:  func(c *apiv1.LighthouseConfig) { c.CertPEM = "" },
			wantErr: "missing Nebula certificate",
		},
		{
			name:    "lighthouse certificate is a CA",
			mutate:  func(c *apiv1.LighthouseConfig) { c.CertPEM = ca.CertPEM },
			wantErr: "must not be a CA",
		},
		{
			name:    "empty trust bundle",
			mutate:  func(c *apiv1.LighthouseConfig) { c.CACertPEM = nil },
			wantErr: "not signed by a supplied CA",
		},
		{
			name:    "non-CA in the trust bundle",
			mutate:  func(c *apiv1.LighthouseConfig) { c.CACertPEM = []string{c.CertPEM} },
			wantErr: "trust bundle contains a non-CA",
		},
		{
			name:    "listen port out of range",
			mutate:  func(c *apiv1.LighthouseConfig) { c.ListenPort = 65536 },
			wantErr: "invalid listen port",
		},
		{
			name:    "empty blocklist fingerprint",
			mutate:  func(c *apiv1.LighthouseConfig) { c.Blocklist = []string{"sha256:abc", ""} },
			wantErr: "empty blocklist fingerprint",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := *cfg
			tc.mutate(&bad)
			err := inst.validateConfig(&bad)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got %v, want %q", err, tc.wantErr)
			}
		})
	}

	// The guard that stops a malicious provider from self-assigning an
	// address its CA never permitted. A nebula CA without networks skips
	// the library's sign-time containment check, so a provider holding
	// such a key can mint a certificate for any address; the signature
	// verifies, which is precisely why the lighthouse must re-check the
	// assignment itself.
	t.Run("certificate address outside the CA networks", func(t *testing.T) {
		m2, err := pki.NewMasterKey()
		if err != nil {
			t.Fatal(err)
		}
		rogueCA, err := pki.NewCA("rogue-ca", nil, time.Now().Add(-time.Hour), time.Now().AddDate(1, 0, 0), m2)
		if err != nil {
			t.Fatal(err)
		}
		nebPub, _, _ := pki.GenerateNebulaKey()
		hc, err := rogueCA.Sign("rogue-lh", []netip.Prefix{netip.MustParsePrefix("fd99:1234:5678::1/128")},
			nil, nebPub, time.Now().Add(-time.Minute), time.Now().AddDate(0, 0, 1))
		if err != nil {
			t.Fatalf("could not mint the rogue certificate: %v", err)
		}
		bad := &apiv1.LighthouseConfig{APIVersion: apiv1.Version, ProviderID: "pr_test", NetworkID: "nw_test",
			OverlayIPs: []string{"fd99:1234:5678::1/128"}, Underlay: "lh.example:4242", ListenPort: 4242,
			CACertPEM: []string{rogueCA.CertPEM}, CertPEM: hc.CertPEM}
		err = inst.validateConfig(bad)
		if err == nil || !strings.Contains(err.Error(), "outside the CA's allowed prefixes") {
			t.Fatalf("got %v, want an out-of-network rejection", err)
		}
	})
}
