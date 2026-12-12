package agent

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func containsPrefix(list []netip.Prefix, p netip.Prefix) bool {
	for _, x := range list {
		if x == p {
			return true
		}
	}
	return false
}

func samePrefixes(a, b []netip.Prefix) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestLocalRoutePrefixesExcludeDevice(t *testing.T) {
	full := LocalRoutePrefixes()
	// Tests throughout this repo bind 127.0.0.1, so the loopback address is
	// expected to exist and be reported.
	loop := netip.MustParsePrefix("127.0.0.1/8")
	if !containsPrefix(full, loop) {
		t.Fatalf("local routes do not contain loopback: %v", full)
	}
	for i := 1; i < len(full); i++ {
		if full[i-1].String() > full[i].String() {
			t.Fatalf("local routes are not sorted: %v", full)
		}
	}
	// Excluding the membership's own TUN drops its route and keeps the rest.
	excl := LocalRoutePrefixesExcluding("lo")
	if containsPrefix(excl, loop) {
		t.Fatalf("excluded device's route survived: %v", excl)
	}
	for _, p := range excl {
		if !containsPrefix(full, p) {
			t.Fatalf("exclusion invented a route %s not present in %v", p, full)
		}
	}
	// Empty device names are ignored rather than excluding nothing at all.
	if got := LocalRoutePrefixesExcluding(""); !samePrefixes(got, full) {
		t.Fatalf("empty exclusion changed the route set:\n%v\n%v", got, full)
	}
}

func TestLocalRoutePrefixesFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "routes.json")
	if err := os.WriteFile(path, []byte(`["10.1.2.0/24","fd00::/64","bogus"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LocalRoutePrefixesFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("prefixes = %v", got)
	}
	if !containsPrefix(got, netip.MustParsePrefix("10.1.2.0/24")) ||
		!containsPrefix(got, netip.MustParsePrefix("fd00::/64")) {
		t.Fatalf("prefixes = %v", got)
	}
	if _, err := LocalRoutePrefixesFromFile(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("missing fixture accepted")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LocalRoutePrefixesFromFile(path); err == nil {
		t.Fatal("invalid fixture accepted")
	}
}
