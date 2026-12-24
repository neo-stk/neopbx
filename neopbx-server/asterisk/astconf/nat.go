package astconf

import (
	"context"
	"net/netip"
	"slices"
)

var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")

// AutomaticLocalNetworks lists the host routes the IPv4 NAT transports
// need to recognize Asterisk's own SDP addresses.
func (s System) AutomaticLocalNetworks() []string {
	added := []string{}
	if s.ExternalAddress == "" {
		return added
	}
	admin := make([]netip.Prefix, 0, len(s.LocalNetworks))
	for _, n := range s.LocalNetworks {
		if p, err := netip.ParsePrefix(n); err == nil {
			admin = append(admin, p)
		}
	}
	addresses := s.InterfaceAddresses
	if s.MediaAddress != "" {
		if ip, err := netip.ParseAddr(s.MediaAddress); err == nil {
			addresses = []netip.Addr{ip}
		}
	}
	for _, ip := range addresses {
		ip = ip.Unmap()
		if !localIPv4(ip) {
			continue
		}
		if !slices.ContainsFunc(admin, func(p netip.Prefix) bool { return p.Contains(ip) }) {
			added = append(added, netip.PrefixFrom(ip, 32).String())
		}
	}
	slices.Sort(added)
	return slices.Compact(added)
}

// local reports whether a host is an address in the local networks, or, for
// a server that names its own public address, any private one.
func (s System) local(host string) bool {
	ip, err := netip.ParseAddr(host)
	if err == nil && s.ExternalAddress == "" && s.PublicAddress.IsValid() && localIPv4(ip.Unmap()) {
		// A server with a public address of its own needs no list for that
		return true
	}
	return err == nil && slices.ContainsFunc(s.LocalNetworks, func(n string) bool {
		p, err := netip.ParsePrefix(n)
		return err == nil && p.Contains(ip.Unmap())
	})
}

// WithLocalTrunks returns cfg with Trunk.NameLocal of every trunk that
// reaches its provider by name while From names a public address: the address
// the name has says whether the provider is told the external one, as with a
// provider at an address (trunkFromDomain). was and the second result are as
// in WithTrunkFamilies. cfg itself is not changed.
func WithLocalTrunks(ctx context.Context, cfg Config, lookup Lookup, was map[string]bool) (Config, map[string]bool) {
	now := map[string]bool{}
	if lookup == nil || cfg.System.fromAddress() == "" || len(cfg.System.LocalNetworks) == 0 && !cfg.System.PublicAddress.IsValid() {
		return cfg, now
	}
	ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
	defer cancel()
	inside := func(t Trunk) bool {
		name := t.nextHopKey()
		if v, ok := now[name]; ok {
			return v
		}
		addrs, err := t.nextHopAddresses(ctx, lookup)
		if err != nil && !notFound(err) {
			now[name] = was[name]
			return now[name]
		}
		addrs = slices.DeleteFunc(slices.Clone(addrs), func(a netip.Addr) bool { return !a.Unmap().Is4() })
		now[name] = len(addrs) > 0 && !slices.ContainsFunc(addrs, func(a netip.Addr) bool { return !cfg.System.local(a.Unmap().String()) })
		return now[name]
	}
	cfg.Trunks = slices.Clone(cfg.Trunks)
	for i := range cfg.Trunks {
		t := &cfg.Trunks[i]
		if t.Mode == TrunkPeer {
			continue
		}
		if hop := t.nextHop(); !isAddress(hop) {
			t.NameLocal = inside(*t)
		}
		if t.Second != nil {
			if hop := t.atSecond().nextHop(); !isAddress(hop) {
				sec := *t.Second
				sec.NameLocal = inside(t.atSecond())
				t.Second = &sec
			}
		}
	}
	return cfg, now
}

// PublicIPv4 reports whether an address is one the internet reaches, not a
// private, shared or special one.
func PublicIPv4(ip netip.Addr) bool {
	return ip.Is4() && ip.IsGlobalUnicast() && !localIPv4(ip)
}

func localIPv4(ip netip.Addr) bool {
	return ip.Is4() && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || sharedAddressSpace.Contains(ip))
}

// NATMayAdvertisePrivateMedia reports when the available settings and
// interface addresses cannot account for IPv4 SDP rewriting.
func (s System) NATMayAdvertisePrivateMedia() bool {
	if s.ExternalAddress == "" {
		return false
	}
	if ip, err := netip.ParseAddr(s.externalAddress()); err == nil && localIPv4(ip) {
		return true
	}
	if s.MediaAddress == "" && len(s.InterfaceAddresses) == 0 {
		return true
	}
	private := slices.ContainsFunc(s.InterfaceAddresses, func(ip netip.Addr) bool { return localIPv4(ip.Unmap()) })
	if ip, err := netip.ParseAddr(s.MediaAddress); err == nil {
		private = localIPv4(ip.Unmap())
	}
	for _, n := range s.LocalNetworks {
		if p, err := netip.ParsePrefix(n); err == nil && p.Addr().Is4() && p.Bits() == 0 {
			return private
		}
	}
	return false
}
