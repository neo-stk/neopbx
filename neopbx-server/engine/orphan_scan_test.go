package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

func (h *harness) ended(id asterisk.ChannelID) bool {
	return h.ast.Did(fmt.Sprintf("hangup %s %s", id, asterisk.CauseNormal))
}

// A channel in the application that the engine never hears of is ended at
// the second scan that does not know it, when the first was more than 30 s
// before. Asterisk gives such a channel no creation time; the scan does
// not need one.
func TestTheOrphanScanEndsAChannelThatWasNeverReported(t *testing.T) {
	h := newHarness(t)
	h.advance(time.Second)
	ghost := h.ast.GhostChannel("ghost-1")
	if ch, err := h.ast.Channel(t.Context(), ghost); err != nil || !ch.CreatedAt.IsZero() {
		t.Fatalf("the ghost reads as %+v, %v; want no creation time", ch, err)
	}
	h.advance(118 * time.Second) // the first scan, at 60 s, sees it
	if h.ended(ghost) {
		t.Fatal("ended before the second scan")
	}
	h.advance(2 * time.Second)
	if !h.ended(ghost) {
		t.Fatalf("the ghost channel was not ended at the second scan: %v", h.ast.Actions())
	}
	h.assertClean()
}

// Two scans in a row are not enough when the first was 30 s ago or less:
// with scans every 10 s, a channel made at 1 s is first found at 10 s,
// still unknown at 20 s, 30 s and 40 s, and ended at 50 s.
func TestTheOrphanScanWaitsUntilAChannelIs30SecondsOld(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.OrphanScan = 10 * time.Second })
	h.advance(time.Second)
	ghost := h.ast.GhostChannel("ghost-1")
	h.advance(48 * time.Second)
	if h.ended(ghost) {
		t.Fatalf("ended at %v, 30 s or less after the first scan found it", h.clk.Now().Sub(start))
	}
	h.advance(2 * time.Second)
	if !h.ended(ghost) {
		t.Fatalf("the ghost channel was not ended at the scan at 50 s: %v", h.ast.Actions())
	}
	h.assertClean()
}

// A channel that was in the application when the engine connected is
// left alone: it may be another client's.
func TestTheOrphanScanLeavesChannelsFromBeforeTheConnection(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.OrphanScan = 10 * time.Second })
	h.advance(time.Second)
	h.ast.Replace()
	h.settle()
	before := h.ast.GhostChannel("before-1")
	h.ast.Reconnect()
	h.settle()
	h.advance(5 * time.Second)
	after := h.ast.GhostChannel("after-1")
	h.advance(100 * time.Second)
	if h.ended(before) {
		t.Errorf("the scan ended a channel that was there when the engine connected: %v", h.ast.Actions())
	}
	if !h.ended(after) {
		t.Errorf("a channel that entered after the connection was not ended: %v", h.ast.Actions())
	}
}

// A call whose start message comes late is not ended: the scan lists its
// channel before the engine knows it, and the engine knows it before the
// channel has been unknown in two scans and is 30 s old.
func TestTheOrphanScanKeepsACallWhoseStartComesLate(t *testing.T) {
	for _, tc := range []struct {
		name        string
		scan, delay time.Duration
	}{
		{"5 s late", 0, 5 * time.Second},
		{"25 s late", 0, 25 * time.Second},
		// Scans at 10 s and 20 s both miss it; it is younger than 30 s at
		// the second
		{"25 s late, scans every 10 s", 10 * time.Second, 25 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, func(c *Config) { c.OrphanScan = tc.scan })
			alice := h.user("alice", "201", "Alice Example")
			bob := h.user("bob", "202", "Bob Example")
			a1 := h.device(alice, "a1", fake.Behaviour{})
			b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
			h.ast.SetPhoneStartDelay(tc.delay)
			scan := tc.scan
			if scan == 0 {
				scan = 60 * time.Second
			}
			h.advance(scan - 500*time.Millisecond)
			a1.Dial("202") // in the application just before the first scan
			h.advance(tc.delay + 5*time.Second)
			if !a1.TalksTo(b1) {
				t.Fatalf("the call does not talk: %v", h.ast.Actions())
			}
			h.advance(3 * scan)
			if !a1.TalksTo(b1) {
				t.Fatalf("the scan ended the call: %v", h.ast.Actions())
			}
			a1.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// A call whose start message never comes is ended by the scan.
func TestTheOrphanScanEndsACallWhoseStartNeverComes(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice Example")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	h.ast.SetPhoneStartDelay(24 * time.Hour)
	h.advance(time.Second)
	a1.Dial("202")
	h.advance(130 * time.Second)
	n := 0
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "hangup ") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d hang-ups, want the call's channel ended once: %v", n, h.ast.Actions())
	}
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

// The scan schedules its next run each time: every interval it lists the
// application's channels once.
func TestTheOrphanScanRunsAgainEachInterval(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.OrphanScan = 10 * time.Second })
	h.settle()
	before := h.ast.ApplicationLists()
	for i := 1; i <= 5; i++ {
		h.advance(10 * time.Second)
		if n := h.ast.ApplicationLists() - before; n != i {
			t.Fatalf("after %d intervals the scan ran %d times", i, n)
		}
	}
}

// While the engine is reconnecting, the scan neither lists nor ends
// anything, however long a channel it does not know sits there.
func TestTheOrphanScanEndsNothingWhileReconnecting(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.OrphanScan = 10 * time.Second })
	h.advance(time.Second)
	ghost := h.ast.GhostChannel("ghost-1")
	h.advance(10 * time.Second) // the first scan sees it
	h.ast.Disconnect()
	h.settle()
	before := h.ast.ApplicationLists()
	h.advance(100 * time.Second)
	if n := h.ast.ApplicationLists() - before; n != 0 {
		t.Errorf("the scan asked Asterisk %d times while disconnected", n)
	}
	if h.ended(ghost) {
		t.Error("the scan ended a channel while disconnected")
	}
}

// A process another client took the application from ends nothing: not
// while it is cut off, and after it is back not the channels that entered
// before it connected again, which may be that client's. A channel that
// enters after it is back is ended as usual.
func TestASupersededEngineEndsNothingOfTheOtherClient(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.OrphanScan = 10 * time.Second })
	h.advance(time.Second)
	before := h.ast.GhostChannel("before-1")
	h.advance(10 * time.Second) // the first scan sees it
	h.ast.Replace()
	h.settle()
	h.advance(5 * time.Second)
	other := h.ast.GhostChannel("other-1") // made while the other client has it
	h.advance(60 * time.Second)
	h.ast.Reconnect()
	h.settle()
	h.advance(time.Second)
	after := h.ast.GhostChannel("after-1")
	h.advance(100 * time.Second)
	if h.ended(before) || h.ended(other) {
		t.Errorf("the superseded engine ended a channel from before it connected again: %v", h.ast.Actions())
	}
	if !h.ended(after) {
		t.Errorf("a channel that entered after the reconnect was not ended: %v", h.ast.Actions())
	}
}
