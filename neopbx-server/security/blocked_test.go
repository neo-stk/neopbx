package security

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// TestTheModulesListSparesWhatAsterisksListPermits: the list for NeoPBX's
// module blocks what Asterisk's own does and leaves out the same addresses:
// allowed networks, lines, phones of the last day and the server's own. It
// takes more networks, as many as the firewall set.
func TestTheModulesListSparesWhatAsterisksListPermits(t *testing.T) {
	s := New(Options{})
	rules := []Rule{rule(t, ActionBlock, "203.0.113.0/24"), rule(t, ActionAllow, "203.0.113.32/28")}
	for i := range 25000 {
		r := rule(t, ActionBlock, fmt.Sprintf("20.%d.%d.0/24", i/256, i%256))
		r.FeedID = "1"
		rules = append(rules, r)
	}
	s.matcher.Store(NewMatcher(rules))
	s.sawPhones([]netip.Addr{netip.MustParseAddr("203.0.113.77")}, time.Now())
	m := &pbx.Model{}
	m.Asterisk.System.UDP = astconf.Listener{Enabled: true, Port: 5060}
	m.Asterisk.System.ExternalAddress = "203.0.113.250"
	m.Asterisk.Trunks = []astconf.Trunk{{ID: "a", Host: "203.0.113.20"}}
	if err := (Part{S: s}).Fill(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lastSIP.Store(nil) })
	acl, module := m.Asterisk.ACL, m.Asterisk.Blocked
	if !slices.Equal(acl.Permit, module.Except) {
		t.Errorf("the module spares %v, Asterisk's list permits %v", module.Except, acl.Permit)
	}
	if len(module.Networks) != 25001 || len(acl.Deny) >= 20000 {
		t.Errorf("%d networks for the module, %d for Asterisk's list", len(module.Networks), len(acl.Deny))
	}

	holds := false
	s.SetSIPBlocker(&SIPBlocker{S: s, Reason: FirewallOff, InModule: func() bool { return holds }})
	if got, blocked := s.FromBlocked("1", false, "203.0.113.9:5060"); blocked {
		t.Errorf("while the module does not hold the list a call came from the blocked %q", got)
	}
	if _, _, left := s.ACLStatus(); left == 0 {
		t.Error("Asterisk's list left nothing out")
	}
	holds = true
	for source, want := range map[string]string{
		"203.0.113.9:5060": "203.0.113.9", "[::ffff:203.0.113.9]:40000": "203.0.113.9", "20.1.2.3": "20.1.2.3",
		"203.0.113.33:5060": "", "203.0.113.20:5060": "", "203.0.113.77:5060": "", "203.0.113.250:5060": "", "198.51.100.1:5060": "", "": "",
	} {
		if got, blocked := s.FromBlocked("1", false, source); got != want || blocked != (want != "") {
			t.Errorf("a call from %q came from the blocked address %q, want %q", source, got, want)
		}
	}
	// The web caller and the apps reach Asterisk from the server: what counts
	// is where they called from, and one that nobody knows is no other call's
	// way out
	now := time.Now()
	s.now = func() time.Time { return now }
	s.SetWebPhones(func(deviceID string) string {
		return map[string]string{"7": "203.0.113.9", "8": "192.0.2.5", "9": "198.51.100.1"}[deviceID]
	})
	// A call that the server before this one passed on
	if got, blocked := s.FromBlocked("10", true, "127.0.0.1:5060"); blocked {
		t.Errorf("right after the start a call nobody knows the address of came from the blocked %q", got)
	}
	if _, blocked := s.FromBlocked("7", true, "127.0.0.1:5060"); !blocked {
		t.Error("right after the start a call from a blocked address goes on")
	}
	now = now.Add(webPhonesBack)
	sip := rule(t, ActionBlock, "192.0.2.5/32")
	sip.Reach = ReachSIP
	s.matcher.Store(s.matcher.Load().With(sip))
	for device, want := range map[string]struct {
		address string
		blocked bool
	}{"7": {"203.0.113.9", true}, "8": {}, "9": {}, "10": {"", true}} {
		if got, blocked := s.FromBlocked(device, true, "127.0.0.1:5060"); got != want.address || blocked != want.blocked {
			t.Errorf("a call of web device %s: %q %t, want %+v", device, got, blocked, want)
		}
	}
	if deny, _, left := s.ACLStatus(); deny != 25001 || left != 0 {
		t.Errorf("the status names %d networks and %d left out", deny, left)
	}
}

// TestTheFirewallDropsNothingWhileTheModuleHoldsTheList: the set would drop
// the emergency calls too. It is full again as soon as the module doesn't hold
// the list any more.
func TestTheFirewallDropsNothingWhileTheModuleHoldsTheList(t *testing.T) {
	s := New(Options{})
	s.matcher.Store(NewMatcher([]Rule{rule(t, ActionBlock, "203.0.113.0/24")}))
	m := &pbx.Model{}
	m.Asterisk.System.UDP = astconf.Listener{Enabled: true, Port: 5060}
	if err := (Part{S: s}).Fill(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lastSIP.Store(nil) })
	fw := &recordingFirewall{}
	holds := false
	b := &SIPBlocker{S: s, Firewall: fw, InModule: func() bool { return holds }}
	for _, step := range []bool{false, true, false} {
		holds = step
		if err := b.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
		mode := SIPBlockFirewall
		if step {
			mode = SIPBlockModule
		}
		if got := fw.holds(netip.MustParseAddr("203.0.113.9")); got == step || b.Status().Mode != mode {
			t.Errorf("the module holds the list %v: the firewall drops the address %v, status %+v", step, got, b.Status())
		}
	}
	// A helper that goes before it emptied its table keeps dropping
	b.fail(errHelperGone)
	b.answered.Store(true)
	holds = true
	b.fail(errHelperGone)
	if st := b.Status(); st.Mode != SIPBlockACL {
		t.Errorf("status with a helper that went: %+v", st)
	}
}

// TestAnEmergencyCallFromABlockedAddressIsAnEvent: with the address, the
// extension and the number.
func TestAnEmergencyCallFromABlockedAddressIsAnEvent(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		s := New(Options{DB: db})
		s.EmergencyCall(t.Context(), EmergencyCall{Address: "203.0.113.9", Extension: "201", Number: "112"})
		deadline := time.Now().Add(10 * time.Second)
		for {
			list, total, err := ListEvents(context.Background(), db, EventFilter{Kind: EventKindEmergencyCall}, 10, 0)
			if err != nil {
				t.Fatal(err)
			}
			if total == 1 {
				if e := list[0]; e.Address != "203.0.113.9" || e.Username != "201" || e.Detail != "112" || e.Service != "sip" {
					t.Errorf("event %+v", e)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("no event")
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
}
