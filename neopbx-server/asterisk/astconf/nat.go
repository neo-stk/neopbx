package astconf

import (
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

// local reports whether a host is an address in the local networks.
func (s System) local(host string) bool {
	ip, err := netip.ParseAddr(host)
	return err == nil && slices.ContainsFunc(s.LocalNetworks, func(n string) bool {
		p, err := netip.ParsePrefix(n)
		return err == nil && p.Contains(ip.Unmap())
	})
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
	if ip, err := netip.ParseAddr(s.ExternalAddress); err == nil && localIPv4(ip) {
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
