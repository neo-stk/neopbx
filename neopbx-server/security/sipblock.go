package security

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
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
	// SIPBlockModule: NeoPBX's module in Asterisk rejects them and lets
	// their calls to emergency numbers through.
	SIPBlockModule = "module"
)

// seenFor is how long an address a phone or trunk registered from stays
// protected after it was last seen: a phone that drops its registration
// for a while must not be cut off by a block in the meantime.
const seenFor = 24 * time.Hour

// syncEvery is how often the set is rebuilt without a change of the list,
// for the addresses phones register from.
const syncEvery = 30 * time.Second

// heldLook is how often the server asks for the table while a reload of
// Asterisk's list is held for it (SIPBlocker.Held): a reload of the host's
// firewall rules that removes the table then leaves a held block out of
// both walls for no longer than this (decision P154d).
const heldLook = 2 * time.Second

// sipModel is what the last configuration says about SIP: the ports the
// set covers, the trunks' hosts and the server's own addresses (Part.Fill).
type sipModel struct {
	ports      []SIPPort
	trunkHosts []string
	// trunkNetworks are the literal ones among them
	trunkNetworks []netip.Prefix
	own           []netip.Addr
	// fromConnection are the endpoints that register and whose contact has
	// the address Asterisk took from the connection. Any other contact only
	// keeps its address out of the two walls.
	fromConnection map[string]bool
}

var lastSIP atomic.Pointer[sipModel]

// SIPBlockStatus is what the security page shows of the firewall set.
type SIPBlockStatus struct {
	// Mode is SIPBlockFirewall, SIPBlockACL or SIPBlockModule.
	Mode string `json:"mode"`
	// Reason says why Asterisk's list is in effect and not the firewall
	// (FirewallOff, FirewallNoHelper, FirewallHelperGone, FirewallNoNFT,
	// FirewallNoPermission, FirewallFailed), "" in firewall mode. It holds
	// at every moment: when the helper goes, the mode turns to SIPBlockACL
	// at once.
	Reason string `json:"reason"`
	// Entries is how many networks the set holds; Protected how many
	// addresses were kept out of it.
	Entries   int         `json:"entries"`
	Protected int         `json:"protected"`
	AppliedAt *httpx.Time `json:"applied_at"`
	// Left are the blocked networks the firewall left out because they
	// hold one of the host's own addresses; Asterisk's list still rejects
	// them.
	Left []string `json:"left"`
	// ReloadHeld says why a reload of Asterisk's list is held, "" when
	// none is (pbx.Service.ACLHeldReason): "calls" while a call is up,
	// "no_answer" when Asterisk has not answered the look for calls in its
	// failsafe for 10 minutes (P154e), "no_engine" when the call engine
	// has not answered for its calls for 10 minutes (P154f).
	ReloadHeld string `json:"reload_held"`
}

// SIPBlocker keeps the firewall set in step with the block list.
type SIPBlocker struct {
	S *Service
	// Firewall is nil where the server may not manage one; Reason then
	// says why.
	Firewall Firewall
	Reason   string
	// Contacts are the addresses phones and trunks are registered from
	// now (Asterisk's contacts), by endpoint.
	Contacts func(ctx context.Context) (map[string][]netip.Addr, error)
	// Resolve gives every address a trunk's host name leads to, those of
	// its SRV records included; nil asks the system resolver, which knows
	// the host's alone.
	Resolve func(ctx context.Context, host string) ([]netip.Addr, error)
	Now     func() time.Time
	// Held reports whether a reload of Asterisk's list waits for the
	// firewall (pbx.Service.ACLHeld); nil for never. HeldReason says why
	// (pbx.Service.ACLHeldReason); nil for never.
	Held       func() bool
	HeldReason func() string
	// InModule reports whether NeoPBX's module in Asterisk holds the list
	// (pbx.Service.ModuleHoldsBlocks); nil for never. The firewall then
	// drops nothing: it would drop the emergency calls too.
	InModule func() bool

	mu   sync.Mutex
	seen map[netip.Addr]time.Time
	// exceptions are seen's addresses and the phones' (Service.phones) as
	// of the last look, sorted
	exceptions []netip.Prefix
	// trunkSeen and trunks are the same for the trunks' looked-up names
	trunkSeen map[netip.Addr]time.Time
	trunks    []netip.Prefix
	status    atomic.Pointer[SIPBlockStatus]
	// applied are the networks of the set as the firewall holds it now
	applied atomic.Pointer[[]netip.Prefix]
	// lastFingerprint is fingerprint of what the applied set was made of
	lastFingerprint atomic.Pointer[string]
	// lastError is the text of the last failure, logged once
	lastError atomic.Pointer[string]
	// answered says the helper answered once since the server started, so
	// a helper that does not answer now went away (FirewallHelperGone)
	answered atomic.Bool
	// emptied says the last set the helper took was an empty one
	emptied atomic.Bool
	wake    chan struct{}
}

// errHelperGone is the end of the connection the server watches.
var errHelperGone = errors.New("the firewall helper went away")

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

func (b *SIPBlocker) inModule() bool { return b != nil && b.InModule != nil && b.InModule() }

// Status is the set's state now.
func (b *SIPBlocker) Status() SIPBlockStatus {
	st := b.status0()
	if b.inModule() && (st.Reason != FirewallHelperGone || b.emptied.Load()) {
		// A helper that went before it took the set away keeps dropping
		return SIPBlockStatus{Mode: SIPBlockModule, Left: []string{}}
	}
	if st.Left == nil {
		st.Left = []string{}
	}
	if b != nil && b.HeldReason != nil {
		st.ReloadHeld = b.HeldReason()
	}
	return st
}

func (b *SIPBlocker) status0() SIPBlockStatus {
	if b == nil {
		return SIPBlockStatus{Mode: SIPBlockACL, Reason: FirewallOff}
	}
	if s := b.status.Load(); s != nil {
		return *s
	}
	if b.Firewall == nil || b.Reason != "" {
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
		b.seen, b.trunkSeen = map[netip.Addr]time.Time{}, map[netip.Addr]time.Time{}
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
			if a.IsValid() {
				b.trunkSeen[a.Unmap().WithZone("")] = now
			}
		}
	}
	if b.Contacts != nil {
		if contacts, err := b.Contacts(ctx); err == nil {
			var phones []netip.Addr
			proven := map[string][]netip.Addr{}
			for endpoint, addrs := range contacts {
				if m.fromConnection[endpoint] {
					phones = append(phones, addrs...)
					proven[endpoint] = addrs
					continue
				}
				for _, a := range addrs {
					keep(a)
				}
			}
			b.S.sawPhones(phones, now)
			b.S.sawDevices(proven, now)
		}
	}
	for _, a := range m.own {
		keep(a)
	}
	var seen []netip.Prefix
	for a, at := range b.seen {
		if now.Sub(at) > seenFor {
			delete(b.seen, a)
			continue
		}
		seen = append(seen, netip.PrefixFrom(a, a.BitLen()))
	}
	seen = append(seen, b.S.phonePrefixes(now)...)
	slices.SortFunc(seen, func(x, y netip.Prefix) int { return x.Addr().Compare(y.Addr()) })
	seen = slices.Compact(seen)
	b.exceptions = seen
	b.trunks = b.trunks[:0:0]
	for a, at := range b.trunkSeen {
		if now.Sub(at) > seenFor {
			delete(b.trunkSeen, a)
			continue
		}
		b.trunks = append(b.trunks, netip.PrefixFrom(a, a.BitLen()))
	}
	slices.SortFunc(b.trunks, func(x, y netip.Prefix) int { return x.Addr().Compare(y.Addr()) })
	return append(out, seen...)
}

// Exceptions are the addresses a phone or a trunk was registered from or
// looked up to in the last day, and the server's own: Asterisk's list
// permits them too, so they are never blocked, with or without the
// firewall (decision P154a).
func (b *SIPBlocker) Exceptions() []netip.Prefix {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.exceptions)
}

// TrunkAddresses are the addresses the host names of the trunks were
// looked up to in the last day. The limit of SIP requests leaves them out.
func (b *SIPBlocker) TrunkAddresses() []netip.Prefix {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.trunks)
}

// refresh looks the exceptions up again and reports whether they changed.
func (b *SIPBlocker) refresh(ctx context.Context) bool {
	m := lastSIP.Load()
	if m == nil || b.S == nil {
		return false
	}
	before, trunks := b.Exceptions(), b.TrunkAddresses()
	b.protected(ctx, m, b.S.Matcher().all())
	return !slices.Equal(before, b.Exceptions()) || !slices.Equal(trunks, b.TrunkAddresses())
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
	if !b.inModule() {
		for _, r := range rules {
			if r.Action == ActionBlock {
				blocked = append(blocked, r.Prefix)
			}
		}
	}
	protected := b.protected(ctx, m, rules)
	// The cut costs seconds with a large list: only when the list, an
	// exception or a port changed, or the table went; otherwise a look
	// at the table's name is all (decision P154a)
	fp := fingerprint(blocked, protected, m.ports)
	if last := b.lastFingerprint.Load(); last != nil && *last == fp {
		present, err := b.Firewall.Present(ctx)
		if err != nil {
			b.fail(err)
			return err
		}
		if present {
			return nil
		}
		// The table went (a reload of the host's firewall rules): nothing
		// is dropped until it is in again
		b.forget()
	}
	entries := FirewallEntries(blocked, protected)
	left, err := b.Firewall.Apply(ctx, entries, slices.Clone(m.ports))
	if err != nil {
		b.fail(err)
		return err
	}
	b.lastFingerprint.Store(&fp)
	b.emptied.Store(len(entries) == 0)
	held := entries
	st := SIPBlockStatus{Mode: SIPBlockFirewall, Protected: len(protected), Left: []string{}}
	if len(left) > 0 {
		held = slices.DeleteFunc(slices.Clone(entries), func(e netip.Prefix) bool { return slices.Contains(left, e) })
		for _, l := range left {
			st.Left = append(st.Left, l.String())
		}
	}
	st.Entries = len(held)
	at := httpx.TimeOf(b.now())
	st.AppliedAt = &at
	b.applied.Store(&held)
	b.status.Store(&st)
	b.lastError.Store(nil)
	return nil
}

// fail is what a request to the firewall that did not work leaves: the set
// counts as gone, Asterisk's list is in effect, and the status says why.
// Each new failure is logged once.
func (b *SIPBlocker) fail(err error) {
	b.lastFingerprint.Store(nil)
	b.forget()
	reason := reasonOf(err)
	if reason == FirewallNoHelper && b.answered.Load() {
		// The table stays when the helper goes: it keeps dropping what
		// was blocked, and an unblock waits for the helper (P154c)
		reason = FirewallHelperGone
	}
	b.status.Store(&SIPBlockStatus{Mode: SIPBlockACL, Reason: reason, Left: []string{}})
	text := err.Error()
	if last := b.lastError.Swap(&text); last == nil || *last != text {
		logging.Logf("security", "WARN: the firewall set of blocked SIP addresses (%s): %v; Asterisk's list rejects them", reason, err)
	}
}

// forget drops the record of the applied set: the firewall no longer holds
// it, so no block counts as covered (Covers). A change wakes the listeners,
// so a reload of Asterisk's list held back for the firewall goes out now.
func (b *SIPBlocker) forget() {
	if b.applied.Swap(nil) != nil && b.S != nil {
		b.S.fire()
	}
}

// lookAgain is how soon the server looks for a helper that went: it is
// back within seconds when it starts again, as at an update. The wait
// doubles up to syncEvery while it stays away.
const lookAgain = time.Second

// Run keeps the set in step until ctx ends: at once, after every change
// of the list, and every syncEvery for the phones' addresses. It holds a
// connection to the helper (Watch): the moment the helper goes, no block
// counts as dropped by the firewall any more, and it looks for the helper
// again by itself, so a helper that starts later is taken up without a
// restart of the server. The table stays when the server stops, so a
// restart of the server leaves no gap (decision P154c).
func (b *SIPBlocker) Run(ctx context.Context) {
	b.wake = make(chan struct{}, 1)
	b.S.OnChange(func() {
		select {
		case b.wake <- struct{}{}:
		default:
		}
	})
	t := time.NewTicker(syncEvery)
	defer t.Stop()
	fast := time.NewTicker(heldLook)
	defer fast.Stop()
	var gone <-chan struct{}
	var retry <-chan time.Time
	wait := lookAgain
	for {
		before, trunks := b.Exceptions(), b.TrunkAddresses()
		if b.Firewall == nil {
			// Without the firewall only Asterisk's list keeps them out:
			// its exceptions are kept up to date all the same
			b.refresh(ctx)
		} else {
			if gone == nil {
				g, err := b.Firewall.Watch(ctx)
				if err != nil {
					// Logged once; the status says Asterisk's list is in effect
					b.fail(err)
					b.refresh(ctx)
					retry = time.After(wait)
					wait = min(2*wait, syncEvery)
				} else {
					gone, retry, wait = g, nil, lookAgain
					b.answered.Store(true)
				}
			}
			if gone != nil {
				// A failure is logged once and turns the status to Asterisk's list
				_ = b.Sync(ctx)
			}
		}
		if !slices.Equal(before, b.Exceptions()) || !slices.Equal(trunks, b.TrunkAddresses()) {
			// Asterisk's list permits them: write it again
			b.S.fire()
		}
		b.S.savePhones(ctx)
		b.S.saveDevices(ctx)
		if !b.wait(ctx, t.C, fast.C, &retry, &gone) {
			return
		}
	}
}

// wait waits for the next reason to look at the set: a change, the regular
// look, the retry, the helper gone, or, only while a reload of Asterisk's
// list is held for the table, the short look (heldLook). It reports false
// when ctx ended.
func (b *SIPBlocker) wait(ctx context.Context, tick, fast <-chan time.Time, retry *<-chan time.Time, gone *<-chan struct{}) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-b.wake:
			return true
		case <-tick:
			return true
		case <-fast:
			// A look whether the table is still there (Sync's cheap path)
			if *gone != nil && b.Held != nil && b.Held() {
				return true
			}
		case <-*retry:
			*retry = nil
			return true
		case <-*gone:
			*gone = nil
			if ctx.Err() == nil {
				b.fail(errHelperGone)
			}
			return true
		}
	}
}

// fingerprint stands for what a set is made of: the blocked and the
// protected networks and the ports, in any order.
func fingerprint(blocked, protected []netip.Prefix, ports []SIPPort) string {
	h := sha256.New()
	for _, list := range [][]netip.Prefix{blocked, protected} {
		ps := make([]string, 0, len(list))
		for _, p := range list {
			ps = append(ps, p.String())
		}
		slices.Sort(ps)
		fmt.Fprintf(h, "%d\n%s\n", len(ps), strings.Join(ps, "\n"))
	}
	pp := make([]string, 0, len(ports))
	for _, p := range ports {
		pp = append(pp, p.Proto+"/"+strconv.Itoa(p.Port))
	}
	slices.Sort(pp)
	fmt.Fprintf(h, "%s\n", strings.Join(pp, ","))
	return hex.EncodeToString(h.Sum(nil))
}
