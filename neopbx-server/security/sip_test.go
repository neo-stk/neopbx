package security

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"testing"
	"time"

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
