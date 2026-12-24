package astconf

import (
	"context"
	"net/netip"
	"slices"
)

// What is wrong with the external address and the local networks
// (NATProblem.Kind). Each lets the server name an address the other side
// cannot reach, so calls have no sound (#156).
const (
	// NATExternalUnknown: the external address is a host name without an
	// IPv4 address.
	NATExternalUnknown = "external_unknown"
	// NATExternalUnresolved: the external address is a host name whose
	// address the server never learned, and a line needs it. Such a line
	// takes emergency calls only (LinesWithoutAddress).
	NATExternalUnresolved = "external_unresolved"
	// NATExternalPrivate: the external address is a private one.
	NATExternalPrivate = "external_private"
	// NATExternalWrong: the server reaches the provider from another public
	// address than the external one.
	NATExternalWrong = "external_wrong"
	// NATProviderLocal: the local networks hold the provider's public
	// address, so it is told the server's private one.
	NATProviderLocal = "provider_local"
	// NATExternalMissing: the server has only a private address towards the
	// provider, and no external address is set.
	NATExternalMissing = "external_missing"
	// NATPhonesNotLocal: phones on a private address outside the local
	// networks are told the external address.
	NATPhonesNotLocal = "phones_not_local"
)

// NATProblem is one thing wrong with the NAT settings.
type NATProblem struct {
	Kind string
	// Address is what the kind is about: the address the server is seen at
	// (external_wrong; external_missing when known), the provider's
	// (provider_local), the external one (external_private) or a phone's.
	Address netip.Addr
	// Network is the local network that holds the provider's address, or one
	// that would hold the phone's.
	Network string
	// Trunks are the lines it concerns, Phones how many phones.
	Trunks []string
	Phones int
}

// NATView is what the check reads besides the configuration: names through
// Lookup, and the address the machine sends from through Source.
type NATView struct {
	Lookup Lookup
	Source func(netip.Addr) (netip.Addr, bool)
}

// Source returns the address this machine sends from towards ip, false
// without a route. The kernel says it when a UDP socket is connected, which
// sends nothing.
func Source(ip netip.Addr) (netip.Addr, bool) { return source(ip) }

// ExternalIPs are the IPv4 addresses the external address stands for; ok is
// false while nothing is known. Without an answer of the resolver it is the
// address Asterisk was given.
func (v NATView) ExternalIPs(ctx context.Context, s System) (ips []netip.Addr, ok bool) {
	if s.ExternalAddress == "" {
		return nil, true
	}
	if ips, ok = v.ipv4(ofHost(ctx), s.ExternalAddress, v.Lookup); !ok && s.ExternalIP.IsValid() {
		return []netip.Addr{s.ExternalIP}, true
	}
	return ips, ok
}

// LinesWithoutAddress are the ids of the lines whose provider would be told
// a private address: the external address is a name the server never got an
// address for, and it reaches the provider from a private address. Their
// calls would have no sound. A name that leads to a private address, as a
// resolver inside may answer, takes no line away: its provider was told a
// private address before too, and many send the sound back to where ours
// comes from. NATExternalPrivate says so.
func (v NATView) LinesWithoutAddress(ctx context.Context, cfg Config) []string {
	s := cfg.System
	if !s.ExternalUnresolved() {
		return nil
	}
	if ips, _ := v.ExternalIPs(ctx, s); slices.ContainsFunc(ips, netip.Addr.IsPrivate) {
		return nil
	}
	s.ExternalAddress = ""
	var out []string
	for _, t := range cfg.Trunks {
		if p, _ := v.Line(ctx, s, t); p.Kind == NATExternalMissing {
			out = append(out, t.ID)
		}
	}
	return out
}

func (v NATView) ipv4(ctx context.Context, host string, lookup Lookup) ([]netip.Addr, bool) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return slices.DeleteFunc([]netip.Addr{ip.Unmap()}, func(a netip.Addr) bool { return !a.Is4() }), true
	}
	if v.Lookup == nil {
		return nil, false
	}
	addrs, err := lookup(ctx, host)
	if err != nil && !notFound(err) {
		return nil, false
	}
	var out []netip.Addr
	for _, a := range addrs {
		if a = a.Unmap(); a.Is4() {
			out = append(out, a)
		}
	}
	return out, true
}

// nextHop are the IPv4 addresses a trunk's requests go to.
func (v NATView) nextHop(ctx context.Context, t Trunk) []netip.Addr {
	ips, _ := v.ipv4(ctx, t.nextHop(), func(ctx context.Context, _ string) ([]netip.Addr, error) {
		return t.nextHopAddresses(ctx, v.Lookup)
	})
	return ips
}

// Line checks the settings against where one line's provider is. Public is
// the provider's address when it is a public one that the server reaches
// from a private address, so only the provider can tell where the server is
// seen. A line over IPv6, one the other side registers at and one to an
// address in a private network need no external address.
func (v NATView) Line(ctx context.Context, s System, t Trunk) (p NATProblem, public netip.Addr) {
	if t.Mode == TrunkPeer || t.IPv6() || v.Source == nil {
		return NATProblem{}, netip.Addr{}
	}
	provider := v.nextHop(ctx, t)
	i := slices.IndexFunc(provider, PublicIPv4)
	if i < 0 {
		return NATProblem{}, netip.Addr{}
	}
	to := provider[i]
	from, ok := v.Source(to)
	if bind, err := netip.ParseAddr(s.UDP.Address); err == nil && !bind.IsUnspecified() {
		from, ok = bind, true
	}
	if from = from.Unmap(); !ok || !from.Is4() {
		return NATProblem{}, netip.Addr{}
	}
	private := localIPv4(from)
	if private {
		public = to
	}
	problem := func(kind string, a netip.Addr) (NATProblem, netip.Addr) {
		return NATProblem{Kind: kind, Address: a, Trunks: []string{t.ID}}, public
	}
	if s.ExternalAddress == "" {
		if private {
			return problem(NATExternalMissing, netip.Addr{})
		}
		return NATProblem{}, public
	}
	external, known := v.ExternalIPs(ctx, s)
	switch {
	case !known || len(external) == 0:
		// NATProblems says it once for the server
		return NATProblem{}, public
	case !slices.ContainsFunc(external, func(a netip.Addr) bool { return !localIPv4(a) }):
		return problem(NATExternalPrivate, external[0])
	case !private && !slices.Contains(external, from) && !slices.ContainsFunc(external, func(a netip.Addr) bool { return slices.Contains(s.InterfaceAddresses, a) }):
		return problem(NATExternalWrong, from)
	}
	if private {
		for _, n := range s.LocalNetworks {
			if net, err := netip.ParsePrefix(n); err == nil && net.Contains(to) {
				p, _ := problem(NATProviderLocal, to)
				p.Network = net.Masked().String()
				return p, public
			}
		}
	}
	return NATProblem{}, public
}

// Problems checks the settings against every line and the addresses phones
// registered from, the worst first.
func (v NATView) Problems(ctx context.Context, cfg Config, phones []netip.Addr) []NATProblem {
	s := cfg.System
	var out []NATProblem
	if lines := v.LinesWithoutAddress(ctx, cfg); len(lines) > 0 {
		out = append(out, NATProblem{Kind: NATExternalUnresolved, Trunks: lines})
	} else if ips, known := v.ExternalIPs(ctx, s); known && len(ips) == 0 && s.ExternalAddress != "" {
		out = append(out, NATProblem{Kind: NATExternalUnknown})
	}
	kinds := map[string]*NATProblem{}
	for _, t := range cfg.Trunks {
		p, _ := v.Line(ctx, s, t)
		if p.Kind == "" {
			continue
		}
		if had := kinds[p.Kind]; had != nil {
			had.Trunks = append(had.Trunks, p.Trunks...)
			continue
		}
		kinds[p.Kind] = &p
	}
	for _, kind := range []string{NATExternalPrivate, NATExternalWrong, NATProviderLocal, NATExternalMissing} {
		if p := kinds[kind]; p != nil {
			out = append(out, *p)
		}
	}
	if p := s.phonesNotLocal(phones); p.Phones > 0 {
		out = append(out, p)
	}
	return out
}

// phonesNotLocal counts the phones on private addresses that get the
// external address, which a router seldom leads back inside. The server's
// own addresses are those of its web callers and of remote sites.
func (s System) phonesNotLocal(phones []netip.Addr) NATProblem {
	p := NATProblem{Kind: NATPhonesNotLocal}
	if s.ExternalAddress == "" {
		return p
	}
	for _, a := range phones {
		if a = a.Unmap(); !localIPv4(a) || a.IsLoopback() || a.IsLinkLocalUnicast() || s.local(a.String()) || slices.Contains(s.InterfaceAddresses, a) {
			continue
		}
		if p.Phones++; p.Phones == 1 {
			p.Address, p.Network = a, netip.PrefixFrom(a, 24).Masked().String()
		}
	}
	return p
}
