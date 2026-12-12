package p2p

import (
	"net"
	"net/netip"
	"sort"
	"strconv"
	"time"
)

var globalUnicast = netip.MustParsePrefix("2000::/3")

// IsGlobalV6 reports whether a is a publicly routable IPv6 unicast address
// (2000::/3). ULA, link-local, loopback and IPv4-mapped are excluded.
func IsGlobalV6(a netip.Addr) bool {
	return a.Is6() && !a.Is4In6() && globalUnicast.Contains(a) && !a.IsLinkLocalUnicast()
}

// LocalAddrs lists this machine's global IPv6 addresses as "[addr]:port",
// sorted. Both stable and temporary (privacy) addresses are included: the
// kernel sources outbound packets from a temporary one by default, and the
// remote must target the address we actually send from.
func LocalAddrs(port int) []string {
	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []string
	for _, ia := range ifaces {
		ipn, ok := ia.(*net.IPNet)
		if !ok {
			continue
		}
		a, ok := netip.AddrFromSlice(ipn.IP)
		if !ok || !IsGlobalV6(a) {
			continue
		}
		out = append(out, net.JoinHostPort(a.String(), strconv.Itoa(port)))
	}
	sort.Strings(out)
	return out
}

// WatchAddrs polls the interface table and calls fn with the new address set
// whenever it changes (prefix rotation, new privacy address, link flap).
// Returns when stop is closed.
func WatchAddrs(port int, every time.Duration, stop <-chan struct{}, fn func([]string)) {
	last := LocalAddrs(port)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			cur := LocalAddrs(port)
			if !equalStrings(cur, last) {
				last = cur
				fn(cur)
			}
		}
	}
}

func equalStrings(a, b []string) bool {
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
