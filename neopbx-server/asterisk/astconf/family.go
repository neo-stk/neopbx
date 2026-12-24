package astconf

import (
	"context"
	"net"
	"net/netip"
	"slices"
)

// IPVersion is the IP version a trunk reaches the names of its servers over.
type IPVersion string

// The choices of a line. IPAuto asks the name's addresses
// (WithTrunkFamilies).
const (
	IPAuto IPVersion = ""
	IPv4   IPVersion = "ipv4"
	IPv6   IPVersion = "ipv6"
)

// WithTrunkFamilies returns cfg with the IP version of every trunk that
// leaves it to the server (IPAuto) and reaches its provider by name, now
// that SIP over IPv6 is on (#2657). IPv4 wins while the name has an IPv4
// address this machine has a route to: turning IPv6 on, for phones above
// all, must not move a line that works, whose provider may know the server
// by its IPv4 address. A name with IPv6 addresses only, or a server without
// a way to the IPv4 ones, takes IPv6. The provider's audio follows, since
// the endpoint's RTP goes with its transport (renderTrunks).
//
// Asterisk itself looks up only addresses of the transport's version, so the
// version has to be known before the configuration is written. The addresses
// are the ones Asterisk will use: those of the name's SRV records before its
// own (nextHopAddresses, #2981).
//
// was are the answers of the last time, by the name asked for (nextHopKey).
// They hold for a name the resolver gives no answer for, and with keep for
// every name they have, without asking. The second result is this time's.
// hasRoute nil takes every address as reachable, and a nil lookup changes
// nothing. cfg itself is not changed.
func WithTrunkFamilies(ctx context.Context, cfg Config, lookup Lookup, hasRoute func(netip.Addr) bool, was map[string]bool, keep bool) (Config, map[string]bool) {
	now := map[string]bool{}
	if lookup == nil {
		return cfg, now
	}
	ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
	defer cancel()
	over6 := func(t Trunk) bool {
		name := t.nextHopKey()
		if v, ok := now[name]; ok {
			return v
		}
		if v, ok := was[name]; ok && keep {
			now[name] = v
			return v
		}
		addrs, err := t.nextHopAddresses(ctx, lookup)
		if err != nil && !notFound(err) {
			if v, ok := was[name]; ok {
				now[name] = v
			}
			return was[name]
		}
		has6 := slices.ContainsFunc(addrs, func(a netip.Addr) bool { return a.Unmap().Is6() })
		by4 := slices.ContainsFunc(addrs, func(a netip.Addr) bool {
			return a.Unmap().Is4() && (hasRoute == nil || hasRoute(a.Unmap()))
		})
		now[name] = has6 && !by4
		return now[name]
	}
	cfg.Trunks = slices.Clone(cfg.Trunks)
	for i := range cfg.Trunks {
		t := &cfg.Trunks[i]
		if t.Mode == TrunkPeer || t.IPVersion != IPAuto || !cfg.System.ReachesIPv6(t.Transport) {
			continue
		}
		if hop := t.nextHop(); !isAddress(hop) {
			t.NameOverIPv6 = over6(*t)
		}
		if t.Second != nil {
			if hop := t.atSecond().nextHop(); !isAddress(hop) {
				sec := *t.Second
				sec.NameOverIPv6 = over6(t.atSecond())
				t.Second = &sec
			}
		}
	}
	return cfg, now
}

func isAddress(host string) bool {
	_, err := netip.ParseAddr(host)
	return err == nil
}

// HasRoute reports whether this machine has a route to an address.
func HasRoute(ip netip.Addr) bool {
	_, ok := source(ip)
	return ok
}

func source(ip netip.Addr) (netip.Addr, bool) {
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 5060)))
	if err != nil {
		return netip.Addr{}, false
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap(), true
}
