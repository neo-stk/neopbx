package security

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"strings"
	"testing"
	"time"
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
