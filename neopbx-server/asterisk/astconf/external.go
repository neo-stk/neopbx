package astconf

import (
	"context"
	"net/netip"
	"slices"
)

// The external address as a host name (#2980). Asterisk would look the name
// up at every reload of res_pjsip.so and forget the address it had when no
// answer comes: the SDP then says "c=IN IP4 (null)" and every call outside
// fails, emergency calls too. So the server looks the name up and writes the
// address: a reload needs no name server, and what Asterisk names stays the
// last answer until there is another one. The address in the written
// pjsip_transports.conf is also what the server knows after a restart.

// externalAddress is the address the IPv4 transports name to the outside:
// the external address itself, or the address its name has (ExternalIP), ""
// while nothing is known.
func (s System) externalAddress() string {
	if s.ExternalAddress == "" || isAddress(s.ExternalAddress) {
		return s.ExternalAddress
	}
	if !s.ExternalIP.IsValid() {
		return ""
	}
	return s.ExternalIP.String()
}

// fromAddress is the address From and P-Asserted-Identity name to phones and
// to providers outside: the external address, as it is set, or the machine's
// own public one. "" leaves the choice to Asterisk, which takes one of the
// machine's addresses, a private one too when it has both (#2973).
func (s System) fromAddress() string {
	if s.ExternalAddress != "" || !s.PublicAddress.IsValid() {
		return s.ExternalAddress
	}
	return s.PublicAddress.String()
}

// anywhere is an address of no network in particular (RFC 5737): the kernel
// answers with the default route's address. Nothing is sent there.
var anywhere = netip.MustParseAddr("192.0.2.1")

// WithPublicAddress returns cfg with System.PublicAddress. source is the
// address the machine sends from towards another (Source); the providers of
// the lines come first, since a line's way out may be another than the
// default one. A server with an external address, or without a public one of
// its own, gets none.
func WithPublicAddress(ctx context.Context, cfg Config, lookup Lookup, source func(netip.Addr) (netip.Addr, bool)) Config {
	cfg.System.PublicAddress = netip.Addr{}
	if source == nil || cfg.System.ExternalAddress != "" {
		return cfg
	}
	if bind, err := netip.ParseAddr(cfg.System.UDP.Address); err == nil && !bind.IsUnspecified() {
		if bind = bind.Unmap(); PublicIPv4(bind) {
			cfg.System.PublicAddress = bind
		}
		return cfg
	}
	ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
	defer cancel()
	v := NATView{Lookup: lookup}
	var to []netip.Addr
	for _, t := range cfg.Trunks {
		if t.Mode != TrunkPeer && !t.Bridge && !t.IPv6() {
			to = append(to, v.nextHop(ctx, t)...)
		}
	}
	for _, a := range append(to, anywhere) {
		if from, ok := source(a); ok && (PublicIPv4(a) || a == anywhere) && PublicIPv4(from.Unmap()) {
			cfg.System.PublicAddress = from.Unmap()
			return cfg
		}
	}
	return cfg
}

// ExternalUnresolved reports whether the external address is a name whose
// address the server never learned.
func (s System) ExternalUnresolved() bool {
	return s.ExternalAddress != "" && s.externalAddress() == ""
}

// WrittenExternalIP reads the address outside peers are told from a written
// pjsip_transports.conf; the zero address when it names none.
func WrittenExternalIP(conf []byte) netip.Addr {
	for _, opts := range confSections(conf) {
		for _, v := range opts["external_media_address"] {
			if ip, err := netip.ParseAddr(v); err == nil && ip.Is4() {
				return ip
			}
		}
	}
	return netip.Addr{}
}

// LookupExternal asks for the address of an external host name. It returns
// was while that is among the name's IPv4 addresses, so a name with several
// does not change at each answer, else the first of them. Only a public
// address counts: a resolver inside may answer with the server's private one,
// and some dynamic DNS services give a loopback address while the router is
// offline. ok is false when there is none: no answer, or a name without a
// public IPv4 address. was holds then.
func LookupExternal(ctx context.Context, lookup Lookup, name string, was netip.Addr) (ip netip.Addr, ok bool) {
	if !PublicIPv4(was) {
		was = netip.Addr{}
	}
	if lookup == nil {
		return was, false
	}
	ctx, cancel := context.WithTimeout(ctx, trunkNamesBudget)
	defer cancel()
	addrs, err := lookup(ofHost(ctx), name)
	if err != nil {
		return was, false
	}
	var v4 []netip.Addr
	for _, a := range addrs {
		if a = a.Unmap(); PublicIPv4(a) {
			v4 = append(v4, a)
		}
	}
	switch {
	case len(v4) == 0:
		return was, false
	case slices.Contains(v4, was):
		return was, true
	}
	slices.SortFunc(v4, netip.Addr.Compare)
	return v4[0], true
}

// externalComment says in pjsip_transports.conf where the address comes
// from.
func externalComment(s System) []string {
	switch {
	case s.ExternalAddress == "" || isAddress(s.ExternalAddress):
		return nil
	case s.ExternalUnresolved():
		return []string{"The external address " + s.ExternalAddress + " has no public IPv4 address yet."}
	}
	return []string{"The external address is the one of " + s.ExternalAddress + ". The server looks it up."}
}
