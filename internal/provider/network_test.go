package provider

import (
	"context"
	"encoding/binary"
	"net/netip"
	"testing"
	"time"
)

func overlayHosts(t *testing.T, addrs []netip.Prefix) (v4 netip.Prefix, v6 netip.Prefix) {
	t.Helper()
	for _, a := range addrs {
		if a.Addr().Is4() {
			v4 = a
		} else {
			v6 = a
		}
	}
	if !v4.IsValid() || !v6.IsValid() {
		t.Fatalf("expected dual-stack addresses, got %v", addrs)
	}
	return v4, v6
}

func TestRandomPrefixesStayInPrivateRanges(t *testing.T) {
	ula := netip.MustParsePrefix("fd00::/8")
	private4 := netip.MustParsePrefix("10.0.0.0/8")
	seen4 := map[netip.Prefix]bool{}
	for i := 0; i < 128; i++ {
		v6, v4, err := RandomPrefixes()
		if err != nil {
			t.Fatal(err)
		}
		if v6.Bits() != 64 || v4.Bits() != 24 {
			t.Fatalf("prefix lengths = %d/%d, want 64/24", v6.Bits(), v4.Bits())
		}
		if !ula.Contains(v6.Addr()) {
			t.Fatalf("IPv6 prefix %s is outside fd00::/8", v6)
		}
		if !private4.Contains(v4.Addr()) {
			t.Fatalf("IPv4 prefix %s is outside 10.0.0.0/8", v4)
		}
		if v6.Masked() != v6 || v4.Masked() != v4 {
			t.Fatalf("prefixes contain host bits: %s %s", v6, v4)
		}
		seen4[v4] = true
	}
	if len(seen4) < 2 {
		t.Fatal("IPv4 prefixes are not randomized")
	}
}

func TestAllocateLighthouseAddressesFirstGetsHostOne(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	addrs, err := svc.AllocateLighthouseAddresses(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	v4, v6 := overlayHosts(t, addrs)
	if v4.Addr().As4()[3] != 1 {
		t.Fatalf("first lighthouse IPv4 = %s, want host number 1", v4)
	}
	b := v6.Addr().As16()
	if binary.BigEndian.Uint16(b[14:]) != 1 {
		t.Fatalf("first lighthouse IPv6 = %s, want host number 1", v6)
	}
}

func TestAllocateLighthouseAddressesAreDistinct(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	n, err := svc.CreateNetwork(ctx, "family", nil)
	if err != nil {
		t.Fatal(err)
	}
	v6, v4, err := NetworkPrefixes(n)
	if err != nil {
		t.Fatal(err)
	}

	// The first lighthouse already holds .1 in both families.
	b4 := v4.Addr().As4()
	b4[3] = 1
	b6 := v6.Addr().As16()
	binary.BigEndian.PutUint16(b6[14:], 1)
	first := []netip.Prefix{
		netip.PrefixFrom(netip.AddrFrom4(b4), 32),
		netip.PrefixFrom(netip.AddrFrom16(b6), 128),
	}
	rec := LighthouseRecord{ID: newID("lh"), NetworkID: n.ID, ProviderID: svc.provider.ID,
		IdentityPubKey: "identity", TransferAddress: "lh1.example:20000",
		NebulaIPs: addrStrings(first), Status: "ready", CreatedAt: time.Now()}
	if err := svc.store.CreateLighthouse(ctx, rec); err != nil {
		t.Fatal(err)
	}

	// A second lighthouse must get a different, non-.1 address pair.
	addrs, err := svc.AllocateLighthouseAddresses(ctx, n)
	if err != nil {
		t.Fatal(err)
	}
	v4b, v6b := overlayHosts(t, addrs)
	b16 := v6b.Addr().As16()
	if v4b.Addr().As4()[3] != 2 || binary.BigEndian.Uint16(b16[14:]) != 2 {
		t.Fatalf("second lighthouse addresses = %v, want host number 2", addrs)
	}
	for _, a := range addrs {
		for _, f := range first {
			if a == f {
				t.Fatalf("second lighthouse reuses the first lighthouse address %s", a)
			}
		}
	}
}

func TestPrefixOverlaps(t *testing.T) {
	cases := []struct {
		name      string
		candidate string
		existing  []string
		wantHit   string
		want      bool
	}{
		{"overlapping", "10.0.0.0/24", []string{"10.0.0.0/16"}, "10.0.0.0/16", true},
		{"contained", "10.0.1.0/24", []string{"10.0.0.0/8"}, "10.0.0.0/8", true},
		{"disjoint", "192.168.7.0/24", []string{"10.0.0.0/8", "172.16.0.0/12"}, "", false},
		{"ipv6 contained", "fd00::/64", []string{"fd00::/48"}, "fd00::/48", true},
		{"invalid entries ignored", "10.0.0.0/24", []string{"not-a-prefix", ""}, "", false},
		{"empty catalog", "10.9.0.0/24", nil, "", false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			candidate, err := netip.ParsePrefix(tt.candidate)
			if err != nil {
				t.Fatal(err)
			}
			hit, ok := PrefixOverlaps(candidate, tt.existing)
			if ok != tt.want || hit != tt.wantHit {
				t.Fatalf("PrefixOverlaps(%s, %v) = (%q, %v), want (%q, %v)",
					tt.candidate, tt.existing, hit, ok, tt.wantHit, tt.want)
			}
		})
	}
}

func TestGroupsValid(t *testing.T) {
	catalog := []string{"admin", "friends", "family"}
	cases := []struct {
		name      string
		requested []string
		wantValid []string
		wantUnk   []string
	}{
		{"filters unknown groups", []string{"admin", "devops", "family"}, []string{"admin", "family"}, []string{"devops"}},
		{"deduplicates and sorts", []string{"family", "admin", "admin"}, []string{"admin", "family"}, nil},
		{"all unknown", []string{"x"}, nil, []string{"x"}},
		{"empty request", nil, nil, nil},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			valid, unknown := GroupsValid(tt.requested, catalog)
			if len(valid) != len(tt.wantValid) {
				t.Fatalf("valid = %v, want %v", valid, tt.wantValid)
			}
			for i := range valid {
				if valid[i] != tt.wantValid[i] {
					t.Fatalf("valid = %v, want %v", valid, tt.wantValid)
				}
			}
			if len(unknown) != len(tt.wantUnk) {
				t.Fatalf("unknown = %v, want %v", unknown, tt.wantUnk)
			}
			for i := range unknown {
				if unknown[i] != tt.wantUnk[i] {
					t.Fatalf("unknown = %v, want %v", unknown, tt.wantUnk)
				}
			}
		})
	}
}

func TestExpiryWarning(t *testing.T) {
	svc := newTestService(t)
	now := time.Now()
	// The default warning window is 14 days.
	if svc.ExpiryWarning(now.Add(15 * 24 * time.Hour)) {
		t.Fatal("warning raised 15 days ahead of the default 14-day window")
	}
	if !svc.ExpiryWarning(now.Add(13 * 24 * time.Hour)) {
		t.Fatal("warning not raised 13 days ahead of the default 14-day window")
	}
	// A configured window is honored.
	svc.UpdateConfigCertificateLifetime(90, 1)
	if svc.ExpiryWarning(now.Add(48 * time.Hour)) {
		t.Fatal("warning raised 48 hours ahead of a 1-day window")
	}
	if !svc.ExpiryWarning(now.Add(12 * time.Hour)) {
		t.Fatal("warning not raised 12 hours ahead of a 1-day window")
	}
	// A zero window falls back to the default.
	svc.cfg.ExpiryWarnDays = 0
	if !svc.ExpiryWarning(now.Add(13 * 24 * time.Hour)) {
		t.Fatal("zero warning window did not fall back to 14 days")
	}
	if svc.ExpiryWarning(now.Add(20 * 24 * time.Hour)) {
		t.Fatal("fallback window larger than 14 days")
	}
}
