package security

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// How blocked SIP addresses are kept out (SIPBlockStatus.Mode).
const (
	// SIPBlockFirewall: the firewall set drops their packets (P154).
	SIPBlockFirewall = "firewall"
	// SIPBlockACL: Asterisk's ACL rejects them, and the Asterisk launcher
	// keeps the two lines per rejected packet out of the log.
	SIPBlockACL = "acl"
)

// seenFor is how long an address a phone or trunk registered from stays
// protected after it was last seen: a phone that drops its registration
// for a while must not be cut off by a block in the meantime.
const seenFor = 24 * time.Hour

// syncEvery is how often the set is rebuilt without a change of the list,
// for the addresses phones register from.
const syncEvery = 30 * time.Second

// sipModel is what the last configuration says about SIP: the ports the
// set covers, the trunks' hosts and the server's own addresses (Part.Fill).
type sipModel struct {
	ports      []SIPPort
	trunkHosts []string
	own        []netip.Addr
}

var lastSIP atomic.Pointer[sipModel]

// SIPBlockStatus is what the security page shows of the firewall set.
type SIPBlockStatus struct {
	// Mode is SIPBlockFirewall or SIPBlockACL.
	Mode string `json:"mode"`
	// Reason says why the server does not manage the firewall
	// (FirewallOff, FirewallNoNFT, FirewallNoPermission, FirewallFailed),
	// "" in firewall mode.
	Reason string `json:"reason"`
	// Entries is how many networks the set holds; Protected how many
	// addresses were kept out of it.
	Entries   int         `json:"entries"`
	Protected int         `json:"protected"`
	AppliedAt *httpx.Time `json:"applied_at"`
	// Error is the last failure to apply the set, "" when it applied.
	Error string `json:"error"`
}

// SIPBlocker keeps the firewall set in step with the block list.
type SIPBlocker struct {
	S *Service
	// Firewall is nil where the server may not manage one; Reason then
	// says why.
	Firewall Firewall
	Reason   string
	// Contacts are the addresses phones and trunks are registered from
	// now (Asterisk's contacts).
	Contacts func(ctx context.Context) ([]netip.Addr, error)
	// Resolve looks a trunk's host name up; nil uses the system resolver.
	Resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	Now     func() time.Time

	mu     sync.Mutex
	seen   map[netip.Addr]time.Time
	status atomic.Pointer[SIPBlockStatus]
	// applied are the networks of the set as the firewall holds it now
	applied atomic.Pointer[[]netip.Prefix]
	wake    chan struct{}
}

// Covers reports whether the firewall drops every SIP packet from the
// network now: the set as applied holds it whole. Asterisk's reload for a
// new block may then wait for a moment without calls (decision P154a).
func (b *SIPBlocker) Covers(p netip.Prefix) bool {
	if b == nil || b.Firewall == nil {
		return false
	}
	entries := b.applied.Load()
	if entries == nil {
		return false
	}
	if a := p.Addr(); a.Is4In6() && p.Bits() >= 96 {
		p = netip.PrefixFrom(a.Unmap(), p.Bits()-96)
	}
	p = p.Masked()
	for _, e := range *entries {
		if e.Bits() <= p.Bits() && e.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

func (b *SIPBlocker) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

// Status is the set's state now.
func (b *SIPBlocker) Status() SIPBlockStatus {
	if b == nil {
		return SIPBlockStatus{Mode: SIPBlockACL, Reason: FirewallOff}
	}
	if s := b.status.Load(); s != nil {
		return *s
	}
	if b.Firewall == nil {
		return SIPBlockStatus{Mode: SIPBlockACL, Reason: b.Reason}
	}
	return SIPBlockStatus{Mode: SIPBlockFirewall}
}

// protected are the addresses the set never holds: the allowed networks,
// the trunks' addresses (host names looked up), every address a phone or
// trunk was registered from in the last day, and the server's own.
func (b *SIPBlocker) protected(ctx context.Context, m *sipModel, rules []Rule) []netip.Prefix {
	var out []netip.Prefix
	for _, r := range rules {
		if r.Action == ActionAllow {
			out = append(out, r.Prefix)
		}
	}
	now := b.now()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.seen == nil {
		b.seen = map[netip.Addr]time.Time{}
	}
	keep := func(a netip.Addr) {
		if a.IsValid() {
			b.seen[a.Unmap().WithZone("")] = now
		}
	}
	for _, h := range m.trunkHosts {
		if a, err := netip.ParseAddr(h); err == nil {
			keep(a)
			continue
		}
		if p, err := netip.ParsePrefix(h); err == nil {
			out = append(out, p.Masked())
			continue
		}
		addrs, err := b.resolve(ctx, h)
		if err != nil {
			continue
		}
		for _, a := range addrs {
			keep(a)
		}
	}
	if b.Contacts != nil {
		if addrs, err := b.Contacts(ctx); err == nil {
			for _, a := range addrs {
				keep(a)
			}
		}
	}
	for _, a := range m.own {
		keep(a)
	}
	for a, at := range b.seen {
		if now.Sub(at) > seenFor {
			delete(b.seen, a)
			continue
		}
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out
}

func (b *SIPBlocker) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if b.Resolve != nil {
		return b.Resolve(ctx, host)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// Sync rebuilds the set from the block list. Before the first
// configuration names the SIP ports it changes nothing.
func (b *SIPBlocker) Sync(ctx context.Context) error {
	if b.Firewall == nil || b.S == nil {
		return nil
	}
	m := lastSIP.Load()
	if m == nil || len(m.ports) == 0 {
		return nil
	}
	rules := b.S.Matcher().all()
	var blocked []netip.Prefix
	for _, r := range rules {
		if r.Action == ActionBlock {
			blocked = append(blocked, r.Prefix)
		}
	}
	protected := b.protected(ctx, m, rules)
	entries := FirewallEntries(blocked, protected)
	err := b.Firewall.Apply(ctx, entries, slices.Clone(m.ports))
	st := SIPBlockStatus{Mode: SIPBlockFirewall, Entries: len(entries), Protected: len(protected)}
	if err != nil {
		st.Error = err.Error()
		if old := b.status.Load(); old != nil {
			st.Entries, st.AppliedAt = old.Entries, old.AppliedAt
		}
	} else {
		at := httpx.TimeOf(b.now())
		st.AppliedAt = &at
		b.applied.Store(&entries)
	}
	b.status.Store(&st)
	return err
}

// Run keeps the set in step until ctx ends: at once, after every change
// of the list, and every syncEvery for the phones' addresses. At the end
// it empties the set, so a server that stops for good leaves no block in
// the firewall.
func (b *SIPBlocker) Run(ctx context.Context) {
	if b.Firewall == nil {
		return
	}
	b.wake = make(chan struct{}, 1)
	b.S.OnChange(func() {
		select {
		case b.wake <- struct{}{}:
		default:
		}
	})
	t := time.NewTicker(syncEvery)
	defer t.Stop()
	for {
		if err := b.Sync(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("security", "WARN: the firewall set of blocked SIP addresses: %v", err)
		}
		select {
		case <-ctx.Done():
			b.applied.Store(nil)
			clear, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := b.Firewall.Clear(clear); err != nil {
				logging.Logf("security", "WARN: empty the firewall set of blocked SIP addresses: %v", err)
			}
			cancel()
			return
		case <-b.wake:
		case <-t.C:
		}
	}
}
