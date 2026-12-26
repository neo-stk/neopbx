package security

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/sipfirewall"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// recordingFirewall is a Firewall that keeps what it was asked to do.
type recordingFirewall struct {
	mu      sync.Mutex
	entries []netip.Prefix
	ports   []SIPPort
	applies int
	cleared int
	fail    error
	// gone says the table was removed behind the server's back
	gone bool
	// leaves are left out of every apply, as the helper leaves out a
	// network that holds one of the host's own addresses
	leaves []netip.Prefix
	// away says no helper answers a watch; watches counts them, and
	// closing watching ends the one held now, as a helper that stops
	away     bool
	watches  int
	watching chan struct{}
}

func (f *recordingFirewall) Watch(context.Context) (<-chan struct{}, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.away {
		return nil, errors.New("dial unix /run/neopbx-sip-firewall/sock: connect: no such file or directory")
	}
	f.watches++
	f.watching = make(chan struct{})
	return f.watching, nil
}

// stop is the helper stopping: its connection closes, its table stays,
// and it answers no more until start.
func (f *recordingFirewall) stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.away = true
	f.fail = errors.New("dial unix /run/neopbx-sip-firewall/sock: connect: no such file or directory")
	if f.watching != nil {
		close(f.watching)
		f.watching = nil
	}
}

func (f *recordingFirewall) start() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.away, f.fail = false, nil
}

func (f *recordingFirewall) Apply(_ context.Context, entries []netip.Prefix, ports []SIPPort) ([]netip.Prefix, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	var left []netip.Prefix
	f.entries = nil
	for _, e := range entries {
		if slices.Contains(f.leaves, e) {
			left = append(left, e)
			continue
		}
		f.entries = append(f.entries, e)
	}
	f.ports = ports
	f.applies++
	f.gone = false
	return left, nil
}

func (f *recordingFirewall) Present(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return false, f.fail
	}
	return !f.gone, nil
}

func (f *recordingFirewall) Clear(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleared++
	f.entries = nil
	return nil
}

func (f *recordingFirewall) holds(a netip.Addr) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.entries {
		if e.Contains(a) {
			return true
		}
	}
	return false
}

func rule(t *testing.T, action, network string) Rule {
	t.Helper()
	return Rule{Action: action, Prefix: prefixes(t, network)[0], EntryID: "1"}
}

// The set drops the block list's networks on the SIP ports only, and
// never an allowed network, a trunk's address (also one behind a host
// name), an address a phone registered from in the last day, or the
// server's own address (decision P154).
func TestTheSIPBlockerKeepsTrunksPhonesAndAllowedAddressesOut(t *testing.T) {
	s := New(Options{})
	s.matcher.Store(NewMatcher([]Rule{
		rule(t, ActionBlock, "198.51.100.0/24"),
		rule(t, ActionBlock, "203.0.113.0/24"),
		rule(t, ActionBlock, "192.0.2.66"),
		rule(t, ActionAllow, "198.51.100.200/30"),
	}))
	cfg := astconf.Config{
		System: astconf.System{UDP: astconf.Listener{Enabled: true, Port: 5060}, TCP: astconf.Listener{Enabled: true, Port: 5060},
			TLS: astconf.Listener{Enabled: true, Port: 5061}, ExternalAddress: "203.0.113.250"},
		Trunks: []astconf.Trunk{{Host: "198.51.100.10"}, {Host: "sip.provider.example", Match: []string{"203.0.113.64/29"}},
			{Host: "domain.provider.example", OutboundProxy: "198.51.100.20",
				Second: &astconf.TrunkServer{Host: "198.51.100.21", OutboundProxy: "198.51.100.22"}}},
	}
	lastSIP.Store(sipModelOf(cfg, nil))
	t.Cleanup(func() { lastSIP.Store(nil) })
	fw := &recordingFirewall{}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	contacts := []netip.Addr{netip.MustParseAddr("198.51.100.77"), netip.MustParseAddr("192.0.2.66")}
	b := &SIPBlocker{S: s, Firewall: fw, Now: func() time.Time { return now },
		Contacts: func(context.Context) (map[string][]netip.Addr, error) {
			return map[string][]netip.Addr{"dev-1": contacts}, nil
		},
		Resolve: func(_ context.Context, host string) ([]netip.Addr, error) {
			if host != "sip.provider.example" {
				return nil, errors.New("unknown host")
			}
			return []netip.Addr{netip.MustParseAddr("203.0.113.20")}, nil
		}}
	if err := b.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []SIPPort{{Proto: "udp", Port: 5060}, {Proto: "tcp", Port: 5060}, {Proto: "tcp", Port: 5061}}; !slices.Equal(fw.ports, want) {
		t.Errorf("ports %v, want each listener's port with its protocol %v", fw.ports, want)
	}
	for _, kept := range []string{
		"198.51.100.200", "198.51.100.203", // allowed network
		"198.51.100.10",                                   // trunk by address
		"198.51.100.20", "198.51.100.21", "198.51.100.22", // outbound proxy, second server and its proxy
		"203.0.113.20",                 // trunk by host name
		"203.0.113.64", "203.0.113.71", // trunk match network
		"198.51.100.77", "192.0.2.66", // registered phones
		"203.0.113.250", // the server's own address
	} {
		if fw.holds(netip.MustParseAddr(kept)) {
			t.Errorf("the set holds %s", kept)
		}
	}
	for _, dropped := range []string{"198.51.100.1", "198.51.100.199", "203.0.113.1", "203.0.113.249"} {
		if !fw.holds(netip.MustParseAddr(dropped)) {
			t.Errorf("the set does not hold blocked %s", dropped)
		}
	}
	if st := b.Status(); st.Mode != SIPBlockFirewall || st.Entries == 0 || st.AppliedAt == nil || len(st.Left) != 0 {
		t.Errorf("status %+v", st)
	}

	// The phone stops registering: its address stays protected for a day
	contacts = nil
	now = now.Add(23 * time.Hour)
	if err := b.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fw.holds(netip.MustParseAddr("198.51.100.77")) {
		t.Error("a phone gone for 23 hours lost its protection")
	}
	now = now.Add(2 * time.Hour)
	if err := b.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !fw.holds(netip.MustParseAddr("198.51.100.77")) {
		t.Error("an address no phone used for a day stays out of the block")
	}

	// A failure turns the status to Asterisk's list with the reason: the
	// table went and the rebuild fails
	fw.gone = true
	fw.fail = &sipfirewall.Error{Code: sipfirewall.CodeFailed, Message: "nft: busy"}
	if err := b.Sync(t.Context()); err == nil {
		t.Fatal("no error")
	}
	if st := b.Status(); st.Mode != SIPBlockACL || st.Reason != FirewallFailed || st.Entries != 0 {
		t.Errorf("status after a failure %+v", st)
	}
}

// Once the helper is gone, its table with it, no block counts as covered
// by the firewall any more, and the listeners hear of it at once, so a
// reload of Asterisk's list held back for the firewall goes out now. The
// page says Asterisk's list is in effect, and why.
func TestABlockIsNoLongerCoveredOnceTheHelperIsGone(t *testing.T) {
	s := New(Options{})
	lastSIP.Store(&sipModel{ports: []SIPPort{{Proto: "udp", Port: 5060}}})
	t.Cleanup(func() { lastSIP.Store(nil) })
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "192.0.2.9")}))
	fw := &recordingFirewall{}
	b := &SIPBlocker{S: s, Firewall: fw}
	if err := b.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	p := netip.MustParsePrefix("192.0.2.9/32")
	if !b.Covers(p) {
		t.Fatal("a block the firewall holds is not covered")
	}
	fired := 0
	s.OnChange(func() { fired++ })
	for name, gone := range map[string]error{
		"the socket is gone":   errors.New("dial unix /run/neopbx-sip-firewall/sock: connect: no such file or directory"),
		"nft refuses the rule": &sipfirewall.Error{Code: sipfirewall.CodeFailed, Message: "nft: busy"},
	} {
		if err := b.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
		fired = 0
		fw.mu.Lock()
		fw.gone, fw.fail = true, gone
		fw.mu.Unlock()
		if err := b.Sync(t.Context()); err == nil {
			t.Fatalf("%s: no error", name)
		}
		if b.Covers(p) {
			t.Errorf("%s: the firewall still counts as dropping %s", name, p)
		}
		if fired == 0 {
			t.Errorf("%s: nobody heard that the firewall no longer covers the block", name)
		}
		want := map[string]string{"the socket is gone": FirewallNoHelper, "nft refuses the rule": FirewallFailed}[name]
		if st := b.Status(); st.Mode != SIPBlockACL || st.Reason != want {
			t.Errorf("%s: status %+v, want Asterisk's list with %s", name, st, want)
		}
		fw.mu.Lock()
		fw.gone, fw.fail = false, nil
		fw.mu.Unlock()
	}
	// Back: the firewall drops it again
	if err := b.Sync(t.Context()); err != nil || !b.Covers(p) || b.Status().Mode != SIPBlockFirewall {
		t.Errorf("after the helper came back: %v, covers %v, status %+v", err, b.Covers(p), b.Status())
	}
}

// A blocked network the helper leaves out (it holds one of the host's own
// addresses) is no reason to stop: the others go in, the page names the
// one left out, and only the others count as covered.
func TestANetworkTheHelperLeavesOutIsNamedAndTheOthersApply(t *testing.T) {
	s := New(Options{})
	lastSIP.Store(&sipModel{ports: []SIPPort{{Proto: "udp", Port: 5060}}})
	t.Cleanup(func() { lastSIP.Store(nil) })
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "10.0.0.0/8"), rule(t, ActionBlock, "192.0.2.9")}))
	fw := &recordingFirewall{leaves: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}
	b := &SIPBlocker{S: s, Firewall: fw}
	if err := b.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	st := b.Status()
	if st.Mode != SIPBlockFirewall || len(st.Left) != 1 || st.Left[0] != "10.0.0.0/8" || st.Entries != 1 {
		t.Errorf("status %+v", st)
	}
	if !b.Covers(netip.MustParsePrefix("192.0.2.9/32")) || b.Covers(netip.MustParsePrefix("10.1.2.3/32")) {
		t.Error("the networks covered are not the ones the firewall took")
	}
}

// Without the SIP ports of a configuration the set is left alone, and the
// status names the reason the server does not manage a firewall.
func TestTheSIPBlockerWaitsForTheConfigurationAndSaysWhyItIsOff(t *testing.T) {
	lastSIP.Store(nil)
	s := New(Options{})
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "198.51.100.0/24")}))
	fw := &recordingFirewall{}
	b := &SIPBlocker{S: s, Firewall: fw}
	if err := b.Sync(t.Context()); err != nil || fw.applies != 0 {
		t.Errorf("applied %d times before the configuration named the ports (%v)", fw.applies, err)
	}
	off := &SIPBlocker{S: s, Reason: FirewallNoPermission}
	if st := off.Status(); st.Mode != SIPBlockACL || st.Reason != FirewallNoPermission {
		t.Errorf("status without a firewall %+v", st)
	}
}

// The set follows the list at once and stays when the server stops, so a
// restart of the server leaves no gap (decision P154c).
func TestTheSIPBlockerFollowsTheListAndKeepsTheSetWhenTheServerStops(t *testing.T) {
	s := New(Options{})
	lastSIP.Store(&sipModel{ports: []SIPPort{{Proto: "udp", Port: 5060}}})
	t.Cleanup(func() { lastSIP.Store(nil) })
	fw := &recordingFirewall{}
	b := &SIPBlocker{S: s, Firewall: fw}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { b.Run(ctx); close(done) }()
	wait := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("waiting for %s", what)
			}
		}
	}
	wait("the first sync", func() bool { fw.mu.Lock(); defer fw.mu.Unlock(); return fw.applies == 1 })
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "192.0.2.9")}))
	s.fire()
	wait("the new block in the set", func() bool { return fw.holds(netip.MustParseAddr("192.0.2.9")) })
	cancel()
	<-done
	if fw.cleared != 0 || !fw.holds(netip.MustParseAddr("192.0.2.9")) {
		t.Errorf("the server's stop emptied the set: cleared %d", fw.cleared)
	}
}

// runBlocker runs b until the test ends.
func runBlocker(t *testing.T, b *SIPBlocker) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { b.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func waitFor(t *testing.T, within time.Duration, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(within); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waiting %v for %s", within, what)
		}
	}
}

// When the helper stops, as at every update, its table stays and keeps
// dropping the block, and the server hears it at once, not at its next
// look: no block counts as dropped by the firewall, so a reload of
// Asterisk's list that waited for the firewall goes out now, and the page
// says the helper went. When the helper is back, the server takes it up
// again by itself within seconds (decision P154c).
func TestTheServerHearsAtOnceThatTheHelperWentAndTakesItUpAgain(t *testing.T) {
	s := New(Options{})
	lastSIP.Store(&sipModel{ports: []SIPPort{{Proto: "udp", Port: 5060}}})
	t.Cleanup(func() { lastSIP.Store(nil) })
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "192.0.2.9")}))
	fw := &recordingFirewall{}
	b := &SIPBlocker{S: s, Firewall: fw}
	var fired atomic.Int32
	s.OnChange(func() { fired.Add(1) })
	runBlocker(t, b)
	p := netip.MustParsePrefix("192.0.2.9/32")
	waitFor(t, 5*time.Second, "the firewall to drop the block", func() bool { return b.Covers(p) })

	before := fired.Load()
	fw.stop()
	// Far below the 30 seconds of the regular look. The set is dropped
	// first, then the listeners hear it, then the status changes: each is
	// waited for, as a listener running on another goroutine would see them.
	waitFor(t, time.Second, "the server to hear the helper went", func() bool { return !b.Covers(p) })
	waitFor(t, time.Second, "a listener to hear that the firewall no longer drops the block", func() bool { return fired.Load() != before })
	waitFor(t, time.Second, "the status to say the helper went", func() bool {
		st := b.Status()
		return st.Mode == SIPBlockACL && st.Reason == FirewallHelperGone
	})
	if !fw.holds(p.Addr()) {
		t.Error("the table went with the helper")
	}

	fw.start()
	waitFor(t, 5*time.Second, "the server to take the helper up again", func() bool { return b.Covers(p) })
	if st := b.Status(); st.Mode != SIPBlockFirewall {
		t.Errorf("with the helper back: %+v", st)
	}
}

// A helper that starts after the server is taken up without a restart of
// the server; until then the page says none answers.
func TestAHelperThatStartsAfterTheServerIsTakenUp(t *testing.T) {
	s := New(Options{})
	lastSIP.Store(&sipModel{ports: []SIPPort{{Proto: "udp", Port: 5060}}})
	t.Cleanup(func() { lastSIP.Store(nil) })
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "192.0.2.9")}))
	fw := &recordingFirewall{}
	fw.stop()
	b := &SIPBlocker{S: s, Firewall: fw, Reason: FirewallNoHelper}
	runBlocker(t, b)
	time.Sleep(100 * time.Millisecond)
	if st := b.Status(); st.Mode != SIPBlockACL || st.Reason != FirewallNoHelper {
		t.Errorf("before the helper answers: %+v", st)
	}
	fw.start()
	p := netip.MustParsePrefix("192.0.2.9/32")
	waitFor(t, 5*time.Second, "the late helper to be taken up", func() bool { return b.Covers(p) })
	if st := b.Status(); st.Mode != SIPBlockFirewall {
		t.Errorf("with the helper: %+v", st)
	}
}

// Covers answers for the set as applied: a network inside one of its
// entries, written as IPv4 or mapped, and nothing without a firewall or
// before the first apply (decision P154a).
func TestTheBlockerSaysWhichNetworksItsSetDrops(t *testing.T) {
	var none *SIPBlocker
	if none.Covers(netip.MustParsePrefix("192.0.2.1/32")) {
		t.Error("no blocker covers a network")
	}
	b := &SIPBlocker{Firewall: &recordingFirewall{}}
	if b.Covers(netip.MustParsePrefix("192.0.2.1/32")) {
		t.Error("a set never applied covers a network")
	}
	entries := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("2001:db8::/48")}
	b.applied.Store(&entries)
	for p, want := range map[string]bool{
		"192.0.2.66/32":        true,
		"192.0.2.0/25":         true,
		"192.0.2.0/24":         true,
		"192.0.0.0/16":         false,
		"198.51.100.7/32":      false,
		"::ffff:192.0.2.9/128": true,
		"2001:db8:0:1::/64":    true,
		"2001:db9::/48":        false,
	} {
		if got := b.Covers(netip.MustParsePrefix(p)); got != want {
			t.Errorf("Covers(%s) = %v, want %v", p, got, want)
		}
	}
	b.Firewall = nil
	if b.Covers(netip.MustParsePrefix("192.0.2.66/32")) {
		t.Error("without the firewall nothing is covered")
	}
}

// A trunk's host name that cannot be looked up keeps the addresses its
// last lookup gave: the set never takes the trunk in because the
// resolver failed once (decision P154a).
func TestAFailedLookupKeepsTheTrunksLastAddressesOut(t *testing.T) {
	s := New(Options{})
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "203.0.113.0/24")}))
	cfg := astconf.Config{
		System: astconf.System{UDP: astconf.Listener{Enabled: true, Port: 5060}},
		Trunks: []astconf.Trunk{{Host: "sip.provider.example"}},
	}
	lastSIP.Store(sipModelOf(cfg, nil))
	t.Cleanup(func() { lastSIP.Store(nil) })
	fw := &recordingFirewall{}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	fail := false
	b := &SIPBlocker{S: s, Firewall: fw, Now: func() time.Time { return now },
		Contacts: func(context.Context) (map[string][]netip.Addr, error) { return nil, nil },
		Resolve: func(context.Context, string) ([]netip.Addr, error) {
			if fail {
				return nil, errors.New("no answer")
			}
			return []netip.Addr{netip.MustParseAddr("203.0.113.20")}, nil
		}}
	trunk := netip.MustParseAddr("203.0.113.20")
	held := func() bool {
		for _, e := range fw.entries {
			if e.Contains(trunk) {
				return true
			}
		}
		return false
	}
	if err := b.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if held() {
		t.Fatalf("the trunk's address is in the set: %v", fw.entries)
	}
	fail = true
	now = now.Add(time.Hour)
	if err := b.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if held() {
		t.Errorf("after a failed lookup the trunk's last address is in the set: %v", fw.entries)
	}
}

// The set is rebuilt when the list, an exception or a port changes, or
// when the table went; otherwise the blocker only looks that it is there
// (decision P154a).
func TestTheSetIsRebuiltOnlyWhenWhatItIsMadeOfChanges(t *testing.T) {
	s := New(Options{})
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "203.0.113.0/24")}))
	cfg := astconf.Config{System: astconf.System{UDP: astconf.Listener{Enabled: true, Port: 5060}}}
	lastSIP.Store(sipModelOf(cfg, nil))
	t.Cleanup(func() { lastSIP.Store(nil) })
	fw := &recordingFirewall{}
	var contacts []netip.Addr
	b := &SIPBlocker{S: s, Firewall: fw, Contacts: func(context.Context) (map[string][]netip.Addr, error) {
		return map[string][]netip.Addr{"dev-1": contacts}, nil
	}}
	sync := func(what string, want int) {
		t.Helper()
		if err := b.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
		if fw.applies != want {
			t.Fatalf("%s: %d rebuilds, want %d", what, fw.applies, want)
		}
	}
	sync("the first sync", 1)
	sync("nothing changed", 1)
	sync("nothing changed again", 1)
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "203.0.113.0/24"), rule(t, ActionBlock, "198.51.100.0/24")}))
	sync("a new block", 2)
	contacts = []netip.Addr{netip.MustParseAddr("203.0.113.9")}
	sync("a new phone address", 3)
	cfg.System.TLS = astconf.Listener{Enabled: true, Port: 5061}
	lastSIP.Store(sipModelOf(cfg, nil))
	sync("a new port", 4)
	fw.gone = true
	sync("the table went", 5)
	fw.gone = false
	sync("back to nothing changed", 5)
}

// Without the firewall Asterisk's list permits what the firewall would
// never drop: a phone's registered address and a trunk's looked-up one,
// inside a blocked network too. A new such address makes the list's
// listeners run, so Asterisk's file follows (decision P154a).
func TestAsteriskListNeverBlocksPhonesAndTrunksWithoutTheFirewall(t *testing.T) {
	s := New(Options{})
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "203.0.113.0/24")}))
	m := &pbx.Model{}
	m.Asterisk.System.UDP = astconf.Listener{Enabled: true, Port: 5060}
	m.Asterisk.Trunks = []astconf.Trunk{{ID: "a", Host: "sip.provider.example"}}
	part := Part{S: s}
	if err := part.Fill(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lastSIP.Store(nil) })
	var contacts []netip.Addr
	b := &SIPBlocker{S: s, Reason: FirewallNoPermission,
		Contacts: func(context.Context) (map[string][]netip.Addr, error) {
			return map[string][]netip.Addr{"dev-1": contacts}, nil
		},
		Resolve: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("203.0.113.20")}, nil
		}}
	s.SetSIPBlocker(b)
	fired := make(chan struct{}, 8)
	s.OnChange(func() { fired <- struct{}{} })
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); b.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-fired:
	case <-time.After(5 * time.Second):
		t.Fatal("the trunk's looked-up address did not make Asterisk's list follow")
	}
	if err := part.Fill(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(m.Asterisk.ACL.Permit, "203.0.113.20/32") {
		t.Errorf("Asterisk's list does not permit the trunk's looked-up address: %v", m.Asterisk.ACL.Permit)
	}
	// A phone registers from inside the blocked network
	contacts = []netip.Addr{netip.MustParseAddr("203.0.113.77")}
	b.S.fire()
	select {
	case <-fired:
	case <-time.After(5 * time.Second):
		t.Fatal("the phone's address did not make Asterisk's list follow")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := part.Fill(t.Context(), m); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(m.Asterisk.ACL.Permit, "203.0.113.77/32") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Asterisk's list does not permit the phone's address: %v", m.Asterisk.ACL.Permit)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !slices.Contains(m.Asterisk.ACL.Deny, "203.0.113.0/24") {
		t.Errorf("the block is gone from Asterisk's list: %v", m.Asterisk.ACL.Deny)
	}
}

// The host's interface addresses and its external address are cut out of a
// blocked network in both walls: a private address behind NAT inside a
// blocked 10.0.0.0/8 is never dropped by the firewall and permitted after
// the deny in Asterisk's list, and the rest of the network is blocked in
// both (decisions P154a, P154c).
func TestTheHostsOwnAddressesAreCutOutOfBothWalls(t *testing.T) {
	was := hostAddrs
	hostAddrs = func() ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.10.10.86"), netip.MustParseAddr("fe80::1")}, nil
	}
	t.Cleanup(func() { hostAddrs = was; lastSIP.Store(nil) })
	s := New(Options{})
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "10.0.0.0/8"), rule(t, ActionBlock, "fe80::/10"),
		rule(t, ActionBlock, "203.0.113.0/24")}))
	m := &pbx.Model{}
	m.Asterisk.System.UDP = astconf.Listener{Enabled: true, Port: 5060}
	m.Asterisk.System.ExternalAddress = "203.0.113.50"
	if err := (Part{S: s}).Fill(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	acl := m.Asterisk.ACL
	for _, d := range []string{"10.0.0.0/8", "fe80::/10", "203.0.113.0/24"} {
		if !slices.Contains(acl.Deny, d) {
			t.Errorf("Asterisk's list does not deny %s: %v", d, acl.Deny)
		}
	}
	for _, p := range []string{"10.10.10.86/32", "fe80::1/128", "203.0.113.50/32"} {
		if !slices.Contains(acl.Permit, p) {
			t.Errorf("Asterisk's list does not permit the server's own %s after the denies: %v", p, acl.Permit)
		}
	}
	fw := &recordingFirewall{}
	b := &SIPBlocker{S: s, Firewall: fw}
	if err := b.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{"10.10.10.86", "fe80::1", "203.0.113.50"} {
		if fw.holds(netip.MustParseAddr(kept)) {
			t.Errorf("the set holds the host's address %s", kept)
		}
	}
	for _, dropped := range []string{"10.10.10.85", "10.200.0.1", "fe80::2", "203.0.113.51"} {
		if !fw.holds(netip.MustParseAddr(dropped)) {
			t.Errorf("the set does not hold blocked %s", dropped)
		}
	}
}

// While a reload of Asterisk's list is held for the firewall, the server
// asks for the table every two seconds: a reload of the host's firewall
// rules that removes it is seen at once, the listeners hear it (so the held
// reload goes out) and the table goes in again (decision P154d).
func TestATableRemovedWhileAReloadIsHeldIsSeenWithinSeconds(t *testing.T) {
	s := New(Options{})
	lastSIP.Store(&sipModel{ports: []SIPPort{{Proto: "udp", Port: 5060}}})
	t.Cleanup(func() { lastSIP.Store(nil) })
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "192.0.2.9")}))
	fw := &recordingFirewall{}
	var held atomic.Bool
	b := &SIPBlocker{S: s, Firewall: fw, Held: held.Load}
	var fired atomic.Int32
	s.OnChange(func() { fired.Add(1) })
	runBlocker(t, b)
	waitFor(t, 5*time.Second, "the first apply", func() bool { return b.Covers(netip.MustParsePrefix("192.0.2.9/32")) })
	applies := func() int { fw.mu.Lock(); defer fw.mu.Unlock(); return fw.applies }

	// The loop settles: its first passes are over before the table goes
	time.Sleep(500 * time.Millisecond)
	held.Store(true)
	before, heard := applies(), fired.Load()
	fw.mu.Lock()
	fw.gone = true
	fw.mu.Unlock()
	waitFor(t, 4*time.Second, "the removed table to be seen and put in again", func() bool { return applies() > before })
	if fired.Load() == heard {
		t.Error("nobody heard that the table was gone")
	}
}

// The status says why a reload of Asterisk's list is held, as the link to
// Asterisk reports it, so the Security page can name an Asterisk that does
// not answer (P154e).
func TestTheStatusSaysWhyAReloadIsHeld(t *testing.T) {
	for _, reason := range []string{"", "calls", "no_answer"} {
		b := &SIPBlocker{Reason: FirewallOff, HeldReason: func() string { return reason }}
		if got := b.Status().ReloadHeld; got != reason {
			t.Errorf("held for %q, the status says %q", reason, got)
		}
	}
	if got := (&SIPBlocker{Reason: FirewallOff}).Status().ReloadHeld; got != "" {
		t.Errorf("without a link to Asterisk the status says %q", got)
	}
}
