package security

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Every field Asterisk writes into each of its security events has to be
// there for an event to count.
func TestASecurityEventHasEveryFieldAsteriskWrites(t *testing.T) {
	whole := map[string]string{"Event": "InvalidAccountID", "Privilege": "security,all", "EventTV": "2026-12-25T19:00:00.000+0000",
		"Severity": "Error", "Service": "PJSIP", "EventVersion": "1", "AccountID": "", "SessionID": "a84b4c76e66710",
		"LocalAddress": "IPV4/TCP/192.0.2.1/5060", "RemoteAddress": "IPV4/TCP/203.0.113.7/41000"}
	ev, ok := EventOf(whole)
	if !ok || ev != (SecurityEvent{Name: "InvalidAccountID", Service: "PJSIP", RemoteAddress: "IPV4/TCP/203.0.113.7/41000"}) {
		t.Fatalf("a whole event reads as %+v, %v", ev, ok)
	}
	for name := range whole {
		if name == "Event" || name == "Privilege" {
			continue
		}
		part := maps.Clone(whole)
		delete(part, name)
		if ev, ok := EventOf(part); ok {
			t.Errorf("an event without %s was taken: %+v", name, ev)
		}
	}
}

// An incomplete event of a kind that counts is left out and logged, at most
// once a minute; one of another kind or service is none of the protection's.
func TestIncompleteSecurityEventsAreLogged(t *testing.T) {
	var logged bytes.Buffer
	clk := newClock()
	s := New(Options{Now: clk.Now, Logger: slog.New(slog.NewTextHandler(&logged, nil))})
	send := func(name, service string) {
		s.HandleManagerEvent(context.Background(), map[string]string{"Event": name, "Service": service, "AccountID": "100", "RemoteAddress": "IPV4/TCP/203.0.113.7/41000"})
	}
	send("ChallengeSent", "PJSIP")
	send("InvalidAccountID", "AMI")
	if logged.Len() != 0 {
		t.Fatalf("logged %s", logged.String())
	}
	for range 5 {
		send("ChallengeResponseFailed", "PJSIP")
	}
	clk.Add(time.Minute)
	send("SuccessfulAuth", "PJSIP")
	lines := strings.Split(strings.TrimSpace(logged.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "SessionID") || !strings.Contains(lines[0], "events=1") || !strings.Contains(lines[1], "events=5") {
		t.Errorf("the log has %d lines, want one a minute with what is missing:\n%s", len(lines), logged.String())
	}
}

// Failed requests over a connection block their address. Over UDP they
// block nobody and add nothing to those over a connection; the event log
// has them once per window, and at most 50 addresses of them in ten
// minutes.
func TestFailedRequestsOverUDPAreLoggedAndBlockNobody(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	clk := newClock()
	s := newService(t, db, clk, func(set *Settings) { set.SIPUnknownUsers, set.SIPPasswordFailures, set.SIPBadRequests = 3, 3, 3 })
	ev := func(name, transport, ip string) bool {
		return s.HandleSecurityEvent(ctx, SecurityEvent{Name: name, Service: "PJSIP", AccountID: "100", RemoteAddress: "IPV4/" + transport + "/" + ip + "/5060"})
	}
	unproven := func() []Event {
		t.Helper()
		list, _, err := ListEvents(ctx, db, EventFilter{Kind: EventKindUnproven}, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	for i, name := range []string{"InvalidAccountID", "ChallengeResponseFailed", "InvalidPassword", "RequestBadFormat"} {
		udp, tcp := fmt.Sprintf("203.0.113.%d", 10+i), fmt.Sprintf("203.0.113.%d", 20+i)
		for range 9 {
			if ev(name, "UDP", udp) {
				t.Fatalf("%s over UDP blocked an address", name)
			}
		}
		if s.Check(udp).Blocked() || len(unproven()) != i+1 {
			t.Fatalf("%s over UDP: blocked %v, events %+v", name, s.Check(udp).Blocked(), unproven())
		}
		if ev(name, "TCP", udp) || ev(name, "TCP", udp) || !ev(name, "TCP", udp) {
			t.Errorf("%s over TCP after those over UDP does not block with the third", name)
		}
		if ev(name, "TLS", tcp) || ev(name, "TLS", tcp) || !ev(name, "TLS", tcp) {
			t.Errorf("%s over TLS does not block with the third", name)
		}
	}
	if e := unproven()[0]; e.Address != "203.0.113.13" || e.Service != "sip" || e.Username != "100" || e.Attempts != 3 || e.Detail != SourceSIPBadRequest {
		t.Errorf("event %+v", e)
	}
	for i := range 200 {
		for range 3 {
			ev("InvalidAccountID", "UDP", fmt.Sprintf("198.51.100.%d", i))
		}
	}
	if n := len(unproven()); n != maxUnprovenEvents {
		t.Errorf("%d events, want %d", n, maxUnprovenEvents)
	}
	clk.Add(unprovenOver + time.Second)
	for range 3 {
		ev("InvalidAccountID", "UDP", "192.0.2.77")
	}
	if n := len(unproven()); n != maxUnprovenEvents+1 {
		t.Errorf("%d events after a while, want one more than %d", n, maxUnprovenEvents)
	}
}

// A block after failed SIP requests holds for SIP, also in the lists of
// Asterisk and the firewall and after a restart, and leaves the console
// open. Failed sign-ins from there then block the console as well, until
// the later of the two ends.
func TestABlockAfterFailedSIPRequestsHoldsForSIPAlone(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		s := newService(t, db, clk, func(set *Settings) {
			set.SIPUnknownUsers, set.SIPBlockSeconds, set.WebFailures, set.WebBlockSeconds = 2, 86400, 2, 3600
		})
		const addr = "203.0.113.70"
		check := func(when string, s *Service, sip, console bool) {
			t.Helper()
			if got := s.Check(addr).Blocked(); got != sip {
				t.Errorf("%s: SIP blocked %v, want %v", when, got, sip)
			}
			if got := s.CheckConsole(addr).Blocked(); got != console {
				t.Errorf("%s: console blocked %v, want %v", when, got, console)
			}
		}
		fail(s, SourceSIPUnknownUser, addr, 2)
		check("after failed SIP requests", s, true, false)
		if deny, _, _ := s.Matcher().acl(100, nil, nil); !slices.Contains(deny, addr+"/32") {
			t.Errorf("Asterisk's list denies %v", deny)
		}
		again := New(Options{DB: db, Now: clk.Now})
		if err := again.Load(ctx); err != nil {
			t.Fatal(err)
		}
		check("after a restart", again, true, false)
		if !fail(s, SourceWebSignIn, addr, 2) {
			t.Error("failed sign-ins did not block an address blocked for SIP")
		}
		check("after failed sign-ins", s, true, true)
		if err := again.Load(ctx); err != nil {
			t.Fatal(err)
		}
		check("after failed sign-ins and a restart", again, true, true)
		list, _, err := ListEntries(ctx, db, clk.Now(), Filter{Action: ActionBlock}, 10, 0)
		if err != nil || len(list) != 1 || list[0].Source != SourceWebSignIn || list[0].ExpiresAt == nil || !list[0].ExpiresAt.Equal(clk.Now().Add(24*time.Hour)) {
			t.Errorf("entries %+v %v, want one of failed sign-ins for a day", list, err)
		}
		// An admin's block holds for both, whatever else holds the address
		both := NewMatcher([]Rule{{Action: ActionBlock, Prefix: netip.MustParsePrefix("203.0.113.0/24")},
			{Action: ActionBlock, Prefix: netip.MustParsePrefix(addr + "/32"), Reach: ReachSIP}})
		if !both.CheckConsole(netip.MustParseAddr(addr)).Blocked() {
			t.Error("a block after failed SIP requests opened the console inside a blocked network")
		}
	})
}

// The addresses the phone system works with are never blocked, whatever
// fails from there over TCP or TLS: those of a line by address, by network
// and by every address its name leads to, a registered phone's and a remote
// site's gateway's. It holds with TrustKnownAddresses off, where a phone's
// address is blocked after failed sign-ins alone.
func TestAddressesInUseAreNeverBlockedAutomatically(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	clk := newClock()
	s := newService(t, db, clk, func(set *Settings) {
		set.SIPPasswordFailures, set.SIPUnknownUsers, set.SIPBadRequests, set.WebFailures, set.TrustKnownAddresses = 2, 2, 2, 2, false
	})
	ip := netip.MustParseAddr
	names := map[string][]netip.Addr{"sip.provider.example": {ip("198.51.100.31"), ip("198.51.100.32")}, "proxy.provider.example": {ip("2001:db8:31::5")}}
	b := &SIPBlocker{S: s, Reason: FirewallOff, Now: clk.Now,
		Contacts: func(context.Context) (map[string][]netip.Addr, error) {
			return map[string][]netip.Addr{"dev-a1": {ip("203.0.113.90")}, "dev-b1": {ip("203.0.113.94")}, "dev-c1": {ip("203.0.113.95")}}, nil
		},
		Resolve: func(_ context.Context, name string) ([]netip.Addr, error) { return names[name], nil }}
	s.SetSIPBlocker(b)
	gateways := []netip.Addr{ip("203.0.113.91")}
	var gatewaysErr error
	s.SetGateways(func(context.Context) ([]netip.Addr, error) { return gateways, gatewaysErr })
	m := &pbx.Model{}
	m.Asterisk.Trunks = []astconf.Trunk{{Host: "198.51.100.10", Second: &astconf.TrunkServer{Host: "198.51.100.11"}},
		{Host: "sip.provider.example", OutboundProxy: "proxy.provider.example", Match: []string{"198.51.100.64/29"}}}
	m.Asterisk.Devices = []astconf.Device{{ID: "a1"}, {ID: "b1", NATOff: true, Transport: astconf.TransportUDP}, {ID: "c1", WebRTC: true}}
	t.Cleanup(func() { lastSIP.Store(nil) })
	if err := (Part{S: s}).Fill(ctx, m); err != nil {
		t.Fatal(err)
	}
	b.refresh(ctx)
	blocked := func(kind, addr string) bool { return fail(s, kind, addr, 2) }
	for what, addr := range map[string]string{"a line's address": "198.51.100.10", "its second server": "198.51.100.11", "a network of a line": "198.51.100.70",
		"an address of its name": "198.51.100.31", "another one": "198.51.100.32", "its proxy's /64": "2001:db8:31::77", "a gateway": "203.0.113.91"} {
		for _, kind := range []string{SourceSIPPassword, SourceSIPUnknownUser, SourceSIPBadRequest, SourceWebSignIn} {
			if blocked(kind, addr) {
				t.Errorf("%s was blocked after %s", what, kind)
			}
		}
	}
	if blocked(SourceSIPPassword, "203.0.113.90") {
		t.Error("the address of a registered phone was blocked")
	}
	if list, _, err := ListEvents(ctx, db, EventFilter{Kind: EventKindSpared, Address: "203.0.113.90"}, 10, 0); err != nil || len(list) != 1 {
		t.Errorf("events of the spared phone's address: %+v %v", list, err)
	}
	if !blocked(SourceWebSignIn, "203.0.113.90") {
		t.Error("with TrustKnownAddresses off failed sign-ins from a phone's address did not block it")
	}
	if !blocked(SourceSIPPassword, "203.0.113.92") {
		t.Error("another address was not blocked")
	}
	// An address a device wrote into its contact itself is permitted in
	// Asterisk's list alone
	for _, addr := range []string{"203.0.113.94", "203.0.113.95"} {
		if !blocked(SourceSIPPassword, addr) {
			t.Errorf("%s, which a device named itself, was not blocked", addr)
		}
		if err := (Part{S: s}).Fill(ctx, m); err != nil || !slices.Contains(m.Asterisk.ACL.Permit, addr+"/32") {
			t.Errorf("Asterisk's list permits %v (%v), want %s among them", m.Asterisk.ACL.Permit, err, addr)
		}
	}
	// While the gateways cannot be read nobody is blocked; the count starts again
	gatewaysErr = fmt.Errorf("no answer")
	if blocked(SourceSIPPassword, "203.0.113.93") {
		t.Error("blocked without knowing the gateways")
	}
	gatewaysErr = nil
	if !blocked(SourceSIPPassword, "203.0.113.93") {
		t.Error("not blocked once the gateways could be read")
	}
}

// What the server knew before a restart holds after it: the addresses
// phones registered from within a day, in Asterisk's list from the first
// configuration on, and those people signed in from.
func TestPhonesAndSignInsOfTheLastDayAreRememberedOverARestart(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		s := newService(t, db, clk, func(set *Settings) { set.SIPPasswordFailures, set.WebFailures = 2, 2 })
		ip := netip.MustParseAddr
		phones := []netip.Addr{ip("203.0.113.90"), ip("2001:db8:90::1")}
		b := &SIPBlocker{S: s, Reason: FirewallOff, Now: clk.Now, Contacts: func(context.Context) (map[string][]netip.Addr, error) {
			return map[string][]netip.Addr{"dev-a1": phones}, nil
		}}
		lastSIP.Store(&sipModel{fromConnection: map[string]bool{"dev-a1": true}})
		t.Cleanup(func() { lastSIP.Store(nil) })
		b.refresh(ctx)
		s.savePhones(ctx)
		// One phone goes, the other stays
		clk.Add(20 * time.Hour)
		phones = phones[:1]
		b.refresh(ctx)
		s.savePhones(ctx)
		for address, at := range map[string]time.Time{"198.51.100.5": clk.Now(), "2001:db8:5::/64": clk.Now(), "198.51.100.6": clk.Now().Add(-25 * time.Hour)} {
			if _, err := db.Exec(ctx, `INSERT INTO sign_in_attempts (username, ip, success, at) VALUES ('mia', ?, 1, ?)`, address, store.TimeValue(at)); err != nil {
				t.Fatal(err)
			}
		}
		clk.Add(5 * time.Hour)

		again := New(Options{DB: db, Now: clk.Now})
		if err := again.Load(ctx); err != nil {
			t.Fatal(err)
		}
		again.matcher.Store(NewMatcher([]Rule{{Action: ActionBlock, Prefix: netip.MustParsePrefix("203.0.113.0/24")}}))
		m := &pbx.Model{}
		if err := (Part{S: again}).Fill(ctx, m); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(m.Asterisk.ACL.Permit, "203.0.113.90/32") || slices.Contains(m.Asterisk.ACL.Permit, "2001:db8:90::1/128") {
			t.Errorf("Asterisk's first list permits %v, want the phone of the last day alone", m.Asterisk.ACL.Permit)
		}
		again.matcher.Store(NewMatcher(nil))
		for address, want := range map[string]bool{"203.0.113.90": false, "2001:db8:90::1": true, "198.51.100.5": false, "2001:db8:5::9": false, "198.51.100.6": true} {
			if got := fail(again, SourceSIPPassword, address, 2); got != want {
				t.Errorf("%s blocked %v, want %v", address, got, want)
			}
		}
	})
}

// A store that cannot say what was known before the start keeps the list of
// blocks from nobody: it holds at once, and the next Load asks again.
func TestTheListHoldsWhileTheRememberedAddressesCannotBeRead(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		s := newService(t, db, clk, func(set *Settings) { set.SIPUnknownUsers = 2 })
		fail(s, SourceSIPUnknownUser, "203.0.113.50", 2)
		if _, err := db.Exec(ctx, `INSERT INTO sign_in_attempts (username, ip, success, at) VALUES ('mia', '198.51.100.5', 1, ?)`, store.TimeValue(clk.Now())); err != nil {
			t.Fatal(err)
		}
		rename := func(from, to string) {
			t.Helper()
			if _, err := db.Exec(ctx, `ALTER TABLE `+from+` RENAME TO `+to); err != nil {
				t.Fatal(err)
			}
		}
		clk.Add(time.Minute)
		rename("sign_in_attempts", "sign_in_attempts_away")
		again := New(Options{DB: db, Now: clk.Now})
		if err := again.Load(ctx); err != nil {
			t.Fatalf("the list did not load: %v", err)
		}
		if !again.Check("203.0.113.50").Blocked() || again.Known("198.51.100.5") {
			t.Errorf("blocked %v, known %v, want the block alone", again.Check("203.0.113.50").Blocked(), again.Known("198.51.100.5"))
		}
		rename("sign_in_attempts_away", "sign_in_attempts")
		if err := again.Load(ctx); err != nil || !again.Known("198.51.100.5") {
			t.Errorf("the next load: %v, known %v", err, again.Known("198.51.100.5"))
		}
	})
}
