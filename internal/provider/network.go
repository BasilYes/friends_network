package provider

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"math/big"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/basilyes/friends_network/internal/pki"
)

// DefaultGroups is the starter group catalog for a new network.
var DefaultGroups = []string{"admin", "friends", "family"}

var nameRE = regexp.MustCompile(`[^a-z0-9-]+`)

// SanitizeName converts arbitrary text to a Nebula-safe host name.
func SanitizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nameRE.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "host"
	}
	if len(s) > 63 {
		s = s[:63]
	}
	return s
}

// RandomPrefixes creates a random IPv6 /64 ULA and IPv4 /24.
func RandomPrefixes() (v6 netip.Prefix, v4 netip.Prefix, err error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return v6, v4, err
	}
	// fd00::/8 ULA with 40 random bits of global ID and a 16-bit subnet.
	ip6 := make([]byte, 16)
	ip6[0] = 0xfd
	copy(ip6[1:8], b[:7])
	v6 = netip.PrefixFrom(netip.AddrFrom16([16]byte(ip6)), 64)

	for i := 0; i < 100; i++ {
		if _, err := rand.Read(b[:2]); err != nil {
			return v6, v4, err
		}
		first := int(b[0])%223 + 1
		if first == 10 || first == 127 || first == 0 {
			continue
		}
		if first >= 224 {
			continue
		}
		if first == 172 && b[1] >= 16 && b[1] <= 31 {
			continue
		}
		if first == 192 && b[1] == 168 {
			continue
		}
		if first == 169 && b[1] == 254 {
			continue
		}
		v4 = netip.PrefixFrom(netip.AddrFrom4([4]byte{byte(first), b[1], 0, 0}), 24)
		return v6, v4, nil
	}
	return v6, v4, fmt.Errorf("could not generate a non-private IPv4 prefix")
}

// CreateNetwork creates a network with a fresh CA and random dual-stack
// prefixes.
func (s *Service) CreateNetwork(ctx context.Context, name string, groups []string) (*Network, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("network name is required")
	}
	name = SanitizeName(name)
	if _, err := s.store.GetNetworkByName(ctx, name); err == nil {
		return nil, fmt.Errorf("network %q already exists", name)
	}
	if len(groups) == 0 {
		groups = append([]string{}, DefaultGroups...)
	}
	groups = dedupe(groups)
	networks, err := s.store.ListNetworks(ctx)
	if err != nil {
		return nil, err
	}
	used6 := map[string]bool{}
	used4 := map[string]bool{}
	for _, n := range networks {
		used6[n.PrefixV6] = true
		used4[n.PrefixV4] = true
	}
	var v6, v4 netip.Prefix
	for i := 0; i < 32; i++ {
		v6, v4, err = RandomPrefixes()
		if err != nil {
			return nil, err
		}
		if !used6[v6.String()] && !used4[v4.String()] {
			break
		}
	}
	if used6[v6.String()] || used4[v4.String()] {
		return nil, fmt.Errorf("could not generate unique prefixes")
	}
	now := s.Now()
	n := Network{
		ID: newID("nw"), ProviderID: s.provider.ID, Name: name,
		PrefixV4: v4.String(), PrefixV6: v6.String(), Groups: groups,
		Revision: 1, CreatedAt: now,
	}
	ca, err := pki.NewCA(name+"-ca", []netip.Prefix{v6, v4}, now.Add(-time.Minute), now.AddDate(0, 0, s.cfg.CAExpiryDays), s.master)
	if err != nil {
		return nil, err
	}
	if err := s.store.CreateNetwork(ctx, n); err != nil {
		return nil, err
	}
	rec := CARecord{
		ID: newID("ca"), NetworkID: n.ID, Name: name + "-ca", CertPEM: ca.CertPEM,
		KeyEnc: ca.KeyEnc, Fingerprint: ca.Fingerprint, NotBefore: ca.NotBefore,
		NotAfter: ca.NotAfter, Status: CAStatusActive, CreatedAt: now,
	}
	if err := s.store.CreateCA(ctx, rec); err != nil {
		return nil, err
	}
	_ = s.store.Audit(ctx, "admin", "network.create", n.ID, map[string]any{"name": name, "prefix_v4": n.PrefixV4, "prefix_v6": n.PrefixV6})
	return &n, nil
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// NetworkPrefixes returns the network's parsed prefixes.
func NetworkPrefixes(n *Network) (v6, v4 netip.Prefix, err error) {
	v6, err = netip.ParsePrefix(n.PrefixV6)
	if err != nil {
		return v6, v4, err
	}
	v4, err = netip.ParsePrefix(n.PrefixV4)
	if err != nil {
		return v6, v4, err
	}
	return v6, v4, nil
}

// AllocateAddresses returns the next free v4/v6 addresses. Host number 1 is
// reserved for a lighthouse; hosts start at 2.
func (s *Service) AllocateAddresses(ctx context.Context, n *Network, dualStack bool) ([]netip.Prefix, error) {
	v6p, v4p, err := NetworkPrefixes(n)
	if err != nil {
		return nil, err
	}
	hosts, err := s.store.ListHosts(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	lhs, err := s.store.ListLighthouses(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	used4 := map[int]bool{1: true}
	used6 := map[int]bool{1: true}
	collect := func(addrs []string) {
		for _, a := range addrs {
			pfx, err := netip.ParsePrefix(a)
			if err != nil {
				continue
			}
			addr := pfx.Addr()
			if addr.Is4() {
				b := addr.As4()
				used4[int(b[3])] = true
			} else {
				b := addr.As16()
				used6[int(binary.BigEndian.Uint16(b[14:16]))] = true
			}
		}
	}
	for _, h := range hosts {
		collect(h.Addresses)
	}
	for _, l := range lhs {
		collect(l.OverlayIPs())
	}
	var out []netip.Prefix
	if dualStack {
		host := 2
		for used4[host] && host < 255 {
			host++
		}
		if host < 255 {
			b := v4p.Addr().As4()
			b[3] = byte(host)
			out = append(out, netip.PrefixFrom(netip.AddrFrom4(b), 32))
		} else {
			dualStack = false
		}
	}
	host6 := 2
	for used6[host6] && host6 < 65535 {
		host6++
	}
	if host6 >= 65535 {
		return nil, fmt.Errorf("IPv6 address space exhausted")
	}
	b := v6p.Addr().As16()
	binary.BigEndian.PutUint16(b[14:16], uint16(host6))
	out = append(out, netip.PrefixFrom(netip.AddrFrom16(b), 128))
	return out, nil
}

// AllocateLighthouseAddresses reserves host number 1 in each family.
func (s *Service) AllocateLighthouseAddresses(ctx context.Context, n *Network) ([]netip.Prefix, error) {
	v6p, v4p, err := NetworkPrefixes(n)
	if err != nil {
		return nil, err
	}
	// If another lighthouse already has .1/.1, pick the next free address.
	out, err := s.AllocateAddresses(ctx, n, true)
	if err != nil {
		return nil, err
	}
	// Prefer .1 for the first lighthouse.
	lhs, err := s.store.ListLighthouses(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	if len(lhs) == 0 {
		b6 := v6p.Addr().As16()
		binary.BigEndian.PutUint16(b6[14:16], 1)
		b4 := v4p.Addr().As4()
		b4[3] = 1
		return []netip.Prefix{
			netip.PrefixFrom(netip.AddrFrom4(b4), 32),
			netip.PrefixFrom(netip.AddrFrom16(b6), 128),
		}, nil
	}
	return out, nil
}

// PrefixOverlaps reports whether any candidate prefix overlaps one of the
// existing prefixes.
func PrefixOverlaps(candidate netip.Prefix, existing []string) (string, bool) {
	for _, s := range existing {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			continue
		}
		if candidate.Overlaps(p) || p.Overlaps(candidate) {
			return s, true
		}
	}
	return "", false
}

// GroupsValid filters requested groups against a catalog.
func GroupsValid(requested, catalog []string) (valid []string, unknown []string) {
	cat := map[string]bool{}
	for _, g := range catalog {
		cat[g] = true
	}
	for _, g := range dedupe(requested) {
		if cat[g] {
			valid = append(valid, g)
		} else {
			unknown = append(unknown, g)
		}
	}
	return valid, unknown
}

// ExpiryWarning returns true when a certificate is inside the warning window.
func (s *Service) ExpiryWarning(notAfter time.Time) bool {
	warnDays := s.cfg.ExpiryWarnDays
	if warnDays <= 0 {
		warnDays = 14
	}
	return time.Until(notAfter) <= time.Duration(warnDays)*24*time.Hour
}

// randomInt is used for test-friendly randomness.
func randomInt(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil || n <= 0 {
		return 0
	}
	return int(v.Int64())
}
