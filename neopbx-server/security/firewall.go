package security

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sipfirewall"
)

// The firewall set (decisions P154, P154a, P154b, #1187). Where the
// firewall helper runs, packets to the SIP ports from a blocked network
// are dropped in the operating system's packet filter (nftables), without
// an answer and without a log line per packet. The set holds only the
// block list's networks, minus every address that must never be cut off,
// and only the SIP ports; the server works the set out and hands it to
// the helper (sipfirewall), which alone may change the firewall, and
// empties it when it stops. Elsewhere Asterisk's ACL rejects such packets
// as before.

// SIPPort is a SIP listener's port with its protocol (sipfirewall.Port).
type SIPPort = sipfirewall.Port

// FirewallEntries are the networks of the block list the firewall drops:
// each blocked network minus every protected one (an allowed network, a
// trunk's or a registered phone's address, loopback, the server's own),
// split into the smallest number of CIDR networks that leave them out.
// The result holds no protected address, whatever the block list says.
func FirewallEntries(blocked, protected []netip.Prefix) []netip.Prefix {
	var keep []netip.Prefix
	for _, p := range protected {
		if p.IsValid() {
			keep = append(keep, p.Masked())
		}
	}
	var out []netip.Prefix
	for _, b := range blocked {
		if !b.IsValid() {
			continue
		}
		b = b.Masked()
		if Protected(b) {
			// Loopback or the unspecified address: never, not even in part
			continue
		}
		out = append(out, subtract(b, keep)...)
	}
	return normalize(out)
}

// subtract is p without every network of cut.
func subtract(p netip.Prefix, cut []netip.Prefix) []netip.Prefix {
	for _, c := range cut {
		if c.Addr().BitLen() != p.Addr().BitLen() || !c.Overlaps(p) {
			continue
		}
		if c.Bits() <= p.Bits() {
			// c holds all of p
			return nil
		}
		// c lies inside p: split p in two and cut each half
		lo, hi := halves(p)
		return append(subtract(lo, cut), subtract(hi, cut)...)
	}
	return []netip.Prefix{p}
}

// halves splits a network into its two halves.
func halves(p netip.Prefix) (netip.Prefix, netip.Prefix) {
	bits := p.Bits() + 1
	lo := netip.PrefixFrom(p.Addr(), bits).Masked()
	b := lo.Addr().AsSlice()
	idx := (bits - 1) / 8
	b[idx] |= 0x80 >> ((bits - 1) % 8)
	a, _ := netip.AddrFromSlice(b)
	return lo, netip.PrefixFrom(a, bits)
}

// normalize sorts the networks and drops each one another holds. CIDR
// networks either nest or do not overlap, so what is left is disjoint, as
// an nftables interval set needs.
func normalize(in []netip.Prefix) []netip.Prefix {
	slices.SortFunc(in, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})
	var out []netip.Prefix
	for _, p := range in {
		if n := len(out); n > 0 && out[n-1].Addr().BitLen() == p.Addr().BitLen() && out[n-1].Contains(p.Addr()) && out[n-1].Bits() <= p.Bits() {
			continue
		}
		out = append(out, p)
	}
	return out
}

// Firewall is the packet filter the server keeps its table in.
type Firewall interface {
	// Apply replaces the table with these entries and ports. It answers
	// the entries the firewall left out (those that hold one of the host's
	// own addresses); the others went in.
	Apply(ctx context.Context, entries []netip.Prefix, ports []SIPPort) ([]netip.Prefix, error)
	// Clear removes the table.
	Clear(ctx context.Context) error
	// Present reports whether the table is there: a reload of the host's
	// firewall rules (flush ruleset) removes it.
	Present(ctx context.Context) (bool, error)
	// Watch holds a connection to the firewall's keeper: the channel
	// closes the moment it goes (the helper stopped or starts again).
	Watch(ctx context.Context) (<-chan struct{}, error)
}

// Helper is the firewall helper, which alone may change the firewall,
// over its socket (decision P154b).
type Helper struct{ C sipfirewall.Client }

// Apply implements Firewall.
func (h Helper) Apply(ctx context.Context, entries []netip.Prefix, ports []SIPPort) ([]netip.Prefix, error) {
	return h.C.Apply(ctx, entries, ports)
}

// reasonOf is the reason of a status for a failed request to the helper:
// what its answer says, and no_helper when none answers.
func reasonOf(err error) string {
	var e *sipfirewall.Error
	if errors.As(err, &e) {
		switch e.Code {
		case sipfirewall.CodeNoNFT:
			return FirewallNoNFT
		case sipfirewall.CodeNoPermission:
			return FirewallNoPermission
		}
		return FirewallFailed
	}
	return FirewallNoHelper
}

// Clear implements Firewall.
func (h Helper) Clear(ctx context.Context) error { return h.C.Clear(ctx) }

// Present implements Firewall.
func (h Helper) Present(ctx context.Context) (bool, error) { return h.C.Present(ctx) }

// Watch implements Firewall.
func (h Helper) Watch(ctx context.Context) (<-chan struct{}, error) { return h.C.Watch(ctx) }

// Why the server does not manage the firewall.
const (
	FirewallOff          = "off"           // NEOPBX_SIP_FIREWALL=off
	FirewallNoHelper     = "no_helper"     // the firewall helper does not run
	FirewallHelperGone   = "helper_gone"   // the firewall helper answered, then went
	FirewallNoNFT        = "no_nft"        // nft is not installed where the helper runs
	FirewallNoPermission = "no_permission" // the helper may not change the firewall
	FirewallFailed       = "failed"        // nft refused the table
)

// DetectHelper asks the firewall helper whether it runs for this instance
// and may keep its table. It answers the helper's side of the socket in
// any case, since a helper that starts later is taken up then
// (SIPBlocker.Run), and the reason when it does not answer yes now.
func DetectHelper(ctx context.Context, socket, instance string) (Firewall, string) {
	c := sipfirewall.Client{Socket: socket, Instance: instance}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := c.Hello(ctx); err != nil {
		return Helper{C: c}, reasonOf(err)
	}
	return Helper{C: c}, ""
}

// RemoveTable asks the helper, where one answers, to remove its table: a
// server with the switch off no longer keeps it in step, so it must not
// keep dropping what was blocked once.
func RemoveTable(ctx context.Context, socket, instance string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return sipfirewall.Client{Socket: socket, Instance: instance}.Clear(ctx)
}
