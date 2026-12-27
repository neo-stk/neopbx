package security

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"github.com/neodeskapp/neopbx/neopbx-server/sipfirewall"
	"net/netip"
	"slices"
	"sync/atomic"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Part writes the address list into Asterisk's configuration: the blocked
// networks as the SIP ACL (pjsip_acl.conf), and the manager interface
// that reports Asterisk's security events to the server. Add it after the
// parts that add trunks: their addresses are always permitted, so a block
// can never cut a provider off.
type Part struct {
	S *Service
	// AMIPort is the manager interface's port; 0 leaves it off.
	AMIPort int
	// AMISecret is the manager user's password (AMISecretFrom).
	AMISecret string
}

var _ pbx.Part = Part{}

// AMISecretFrom makes the manager user's password from the ARI password,
// so the server needs no second file of its own.
func AMISecretFrom(ariPassword string) string {
	m := hmac.New(sha256.New, []byte(ariPassword))
	m.Write([]byte("neopbx ami security events"))
	return hex.EncodeToString(m.Sum(nil))
}

// aclState is what the last Fill wrote, for the status.
type aclState struct {
	deny, permit, left int
}

var lastACL atomic.Pointer[aclState]

// ACLStatus is how many networks the last configuration denied and
// permitted, and how many feed networks were left out because the ACL
// was full.
func ACLStatus() (deny, permit, left int) {
	if s := lastACL.Load(); s != nil {
		return s.deny, s.permit, s.left
	}
	return 0, 0, 0
}

// Fill implements pbx.Part.
func (p Part) Fill(ctx context.Context, m *pbx.Model) error {
	if p.AMIPort > 0 {
		m.Asterisk.System.AMI = astconf.AMIServer{Port: p.AMIPort, Secret: p.AMISecret}
	}
	if p.S == nil {
		return nil
	}
	var own []netip.Addr
	if a, err := netip.ParseAddr(m.Asterisk.System.HTTP.Address); err == nil {
		own = append(own, a.Unmap())
	}
	// The host's interface addresses (a private address behind NAT,
	// docker0, link-local IPv6)
	host, _ := hostAddrs()
	// Never blocked, with or without the firewall: the trunks' networks,
	// the addresses phones and trunks were registered from or looked up
	// to in the last day, and the server's own addresses, its external one
	// and the host's included, each permitted after the denies of a
	// network that holds it (decisions P154a, P154c)
	extra := append(trunkNetworks(m.Asterisk.Trunks), p.S.sipBlocker.Load().Exceptions()...)
	extra = append(extra, p.S.phonePrefixes(p.S.now())...)
	self := append(slices.Clone(own), host...)
	if a, err := netip.ParseAddr(m.Asterisk.System.ExternalAddress); err == nil {
		self = append(self, a)
	}
	for _, a := range self {
		if a = a.Unmap().WithZone(""); a.IsValid() && !a.IsUnspecified() {
			extra = append(extra, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	deny, permit, left := p.S.Matcher().acl(astconf.MaxACLEntries, own, extra)
	m.Asterisk.ACL = astconf.ACL{Deny: deny, Permit: permit}
	m.Asterisk.RequestLimit = p.S.requestLimit(m.Asterisk.Trunks, host)
	lastACL.Store(&aclState{deny: len(deny), permit: len(permit), left: left})
	// The firewall's cut keeps the same addresses out: the helper takes no
	// network that holds one
	lastSIP.Store(sipModelOf(m.Asterisk, append(slices.Clone(own), host...)))
	return nil
}

// hostAddrs are the host's interface addresses; tests replace it.
var hostAddrs = sipfirewall.HostAddrs

// sipModelOf is what the firewall set needs of the configuration: the
// ports of the SIP listeners, the trunks' servers and match entries, and
// the server's own addresses.
func sipModelOf(c astconf.Config, own []netip.Addr) *sipModel {
	out := &sipModel{own: slices.Clone(own), fromConnection: map[string]bool{}}
	for _, d := range c.Devices {
		out.fromConnection[astconf.DeviceEndpoint(d.ID)] = d.RewritesContact()
	}
	s := c.System
	// Each listener with its own protocol: TLS is TCP
	for _, l := range []struct {
		astconf.Listener
		proto string
	}{{s.UDP, "udp"}, {s.TCP, "tcp"}, {s.TLS, "tcp"}} {
		p := SIPPort{Proto: l.proto, Port: l.Port}
		if l.Enabled && p.Valid() && !slices.Contains(out.ports, p) {
			out.ports = append(out.ports, p)
		}
	}
	if a, err := netip.ParseAddr(s.ExternalAddress); err == nil {
		out.own = append(out.own, a.Unmap())
	}
	out.trunkNetworks = trunkNetworks(c.Trunks)
	for _, t := range c.Trunks {
		out.fromConnection[astconf.TrunkEndpoint(t.ID)] = t.Mode == astconf.TrunkPeer && !t.NATOff
		out.trunkHosts = append(out.trunkHosts, t.Servers()...)
		out.trunkHosts = append(out.trunkHosts, t.Match...)
	}
	return out
}

// trunkNetworks are the literal addresses and networks of the trunks'
// servers and match entries.
func trunkNetworks(trunks []astconf.Trunk) []netip.Prefix {
	var out []netip.Prefix
	add := func(v string) {
		if a, err := netip.ParseAddr(v); err == nil && a.Zone() == "" {
			a = a.Unmap()
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
		} else if p, err := netip.ParsePrefix(v); err == nil {
			out = append(out, p.Masked())
		}
	}
	for _, t := range trunks {
		for _, h := range t.Servers() {
			add(h)
		}
		for _, m := range t.Match {
			add(m)
		}
	}
	return out
}

// acl returns the networks to deny and to permit in Asterisk, at most max
// together: the entries' blocks first, then the feeds' until the list is
// full (left counts those left out). Networks that hold a loopback
// address or one of own are never denied; the allowed networks and extra
// are permitted.
func (m *Matcher) acl(max int, own []netip.Addr, extra []netip.Prefix) (deny, permit []string, left int) {
	seen := map[netip.Prefix]bool{}
	var allow []netip.Prefix
	rules := m.all()
	for _, r := range rules {
		if r.Action == ActionAllow && !seen[r.Prefix] {
			seen[r.Prefix] = true
			allow = append(allow, r.Prefix)
		}
	}
	for _, p := range extra {
		if !seen[p] {
			seen[p] = true
			allow = append(allow, p)
		}
	}
	for _, p := range allow {
		permit = append(permit, p.String())
	}
	blocked := map[netip.Prefix]bool{}
	take := func(fromFeed bool) {
		for _, r := range rules {
			if r.Action != ActionBlock || (r.FeedID != "") != fromFeed || blocked[r.Prefix] {
				continue
			}
			if Protected(r.Prefix) || holdsAny(r.Prefix, own) {
				continue
			}
			if len(deny)+len(permit) >= max {
				left++
				continue
			}
			blocked[r.Prefix] = true
			deny = append(deny, r.Prefix.String())
		}
	}
	take(false)
	take(true)
	if len(deny) == 0 {
		// Without a network to deny the ACL would only permit, which
		// changes nothing; leave it out.
		permit = nil
	}
	return deny, permit, left
}

func holdsAny(p netip.Prefix, addrs []netip.Addr) bool {
	for _, a := range addrs {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
