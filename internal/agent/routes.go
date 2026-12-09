package agent

import (
	"encoding/json"
	"net"
	"net/netip"
	"os"
	"sort"
)

// A wire-compatible subset of the Linux route structures. Reading the kernel
// tables is best effort; failures simply yield no local routes.
type localRoute struct {
	Prefix netip.Prefix
}

// LocalRoutePrefixes returns the interface subnets configured on this host.
func LocalRoutePrefixes() []netip.Prefix { return LocalRoutePrefixesExcluding() }

// LocalRoutePrefixesExcluding returns interface subnets except those on the
// named devices. It is used to avoid treating a membership's own TUN route as a
// conflict when its state is re-applied.
func LocalRoutePrefixesExcluding(exclude ...string) []netip.Prefix {
	skip := map[string]bool{}
	for _, name := range exclude {
		if name != "" {
			skip[name] = true
		}
	}
	var out []netip.Prefix
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, iface := range ifaces {
		if skip[iface.Name] {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ipnet *net.IPNet
			switch v := a.(type) {
			case *net.IPNet:
				ipnet = v
			case *net.IPAddr:
				mask := net.CIDRMask(32, 32)
				if v.IP.To4() == nil {
					mask = net.CIDRMask(128, 128)
				}
				ipnet = &net.IPNet{IP: v.IP, Mask: mask}
			}
			if ipnet == nil {
				continue
			}
			ones, bits := ipnet.Mask.Size()
			addr, ok := netip.AddrFromSlice(ipnet.IP)
			if !ok {
				continue
			}
			_ = bits
			out = append(out, netip.PrefixFrom(addr.Unmap(), ones))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// LocalRoutePrefixesFromFile reads prefixes from a JSON fixture, used by
// tests and for reproducible conflict reporting.
func LocalRoutePrefixesFromFile(path string) ([]netip.Prefix, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s []string
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return ParsePrefixes(s), nil
}
