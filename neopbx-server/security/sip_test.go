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

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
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
