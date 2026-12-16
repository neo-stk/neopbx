package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The net under #1933: a channel that sits in the application without
// ever having been reported to the engine is ended by the orphan scan,
// within one scan interval and the grace.
func TestTheOrphanScanEndsAChannelThatWasNeverReported(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.OrphanScan = 10 * time.Second })
	ghost := h.ast.GhostChannel("ghost-1")
	h.advance(9 * time.Second)
	if h.ast.Did("hangup " + string(ghost)) {
		t.Fatal("ended before the first scan")
	}
	h.advance(4 * time.Second) // the scan at 10 s, the grace of 2 s
	if !h.ast.Did(fmt.Sprintf("hangup %s %s", ghost, asterisk.CauseNormal)) {
		t.Fatalf("the ghost channel was not ended: %v", h.ast.Actions())
	}
	h.assertClean()
}

// A channel the engine knows is never touched by the scan, however long
// the call lasts.
func TestTheOrphanScanLeavesReportedChannelsAlone(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.OrphanScan = 10 * time.Second })
	alice := h.user("alice", "201", "Alice Example")
	bob := h.user("bob", "202", "Bob Example")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(time.Second)
	if !a1.TalksTo(b1) {
		t.Fatal("the call does not talk")
	}
	h.advance(65 * time.Second) // six scans
	if !a1.TalksTo(b1) {
		t.Fatalf("the scan broke a call the engine knows: %v", h.ast.Actions())
	}
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "hangup ") {
			t.Errorf("the scan hung up a known channel: %s", a)
		}
	}
	a1.HangUp()
	h.settle()
	h.assertClean()
}

// A channel that is in the application when the scan lists it, and that
// the engine hears of a moment later (its StasisStart was on the way), is
// not ended: the scan looks again after the grace.
func TestTheOrphanScanDoesNotEndANewChannelEarly(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.OrphanScan = 10 * time.Second
		c.OrphanGrace = 2 * time.Second
	})
	alice := h.user("alice", "201", "Alice Example")
	bob := h.user("bob", "202", "Bob Example")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	h.ast.SetPhoneStartDelay(time.Second)
	h.advance(9500 * time.Millisecond)
	a1.Dial("202") // in the application at 9.5 s, reported at 10.5 s; the scan lists at 10 s
	h.advance(5 * time.Second)
	if !a1.TalksTo(b1) {
		t.Fatalf("the new call was ended by the scan: %v", h.ast.Actions())
	}
	a1.HangUp()
	h.settle()
	h.assertClean()
}

// While the engine is not connected, the scan does not run: it neither
// lists nor ends anything.
func TestTheOrphanScanWaitsWhileDisconnected(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.OrphanScan = 10 * time.Second })
	h.advance(time.Second)
	h.ast.Disconnect()
	h.settle()
	before := h.ast.ApplicationLists()
	h.advance(35 * time.Second) // three scan ticks
	if n := h.ast.ApplicationLists() - before; n != 0 {
		t.Errorf("the scan asked Asterisk %d times while disconnected", n)
	}
	h.ast.Reconnect()
	h.settle()
}
