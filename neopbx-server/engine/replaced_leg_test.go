package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The leg of the phone's replaced call: bob's leg in the consultation call.
func replacedLeg(t *testing.T, h *harness) asterisk.ChannelID {
	t.Helper()
	for _, l := range h.call("c2").Legs {
		if l.DeviceID == "b1" {
			return l.Channel
		}
	}
	t.Fatal("no leg of b1 in c2")
	return ""
}

// #1270's case: bob transfers alice by REFER with Replaces to an outside
// number his consultation call still rings. Alice is dialled out and the
// old outside leg ends at once; bob hears how the transfer went before his
// replaced call ends, which it does only after replacedLegGrace.
func TestATransferToARingingOutsideCallIsReportedBeforeTheReplacedCallEnds(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = &testGuard{maxCalls: 1} })
	h.carrierA.SetNumber("+493023125099", fake.Behaviour{})
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("202")
	h.advance(time.Second)
	h.b1.Hold()
	h.b1.Dial("03023125099")
	h.settle()
	y := replacedLeg(t, h.harness)
	if !h.b1.ReferReplacing(fake.Replaces{Destination: "03023125099"}) {
		t.Fatal("no calls to transfer")
	}
	h.settle()
	if dials := h.carrierA.Dials(); len(dials) != 2 {
		t.Errorf("alice was not dialled out at once: %+v", dials)
	}
	if n := h.carrierA.Calls(); n != 1 {
		t.Errorf("the carrier has %d calls, want alice's only (the old ringing leg must be gone)", n)
	}
	if h.b1.Calls() != 1 {
		t.Errorf("bob has %d calls right after the transfer, want the replaced one", h.b1.Calls())
	}
	progress, hangup := -1, -1
	for i, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "transfer progress") && progress < 0 {
			progress = i
		}
		if strings.HasPrefix(a, fmt.Sprintf("hangup %s", y)) && hangup < 0 {
			hangup = i
		}
	}
	if progress < 0 || hangup >= 0 {
		t.Errorf("right after the transfer: progress at %d, the replaced leg's hang-up at %d; want the progress and no hang-up yet", progress, hangup)
	}
	h.advance(replacedLegGrace)
	if h.b1.Calls() != 0 {
		t.Errorf("bob still has %d calls after the grace", h.b1.Calls())
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// The wait is long enough for Asterisk's NOTIFYs and short enough not to
// keep the phone's call: still up a second after the transfer, gone by
// three.
func TestTheReplacedCallEndsAfterAFewSeconds(t *testing.T) {
	if replacedLegGrace < time.Second || replacedLegGrace > 3*time.Second {
		t.Fatalf("replacedLegGrace %s, want between 1 and 3 s", replacedLegGrace)
	}
	s := newThreeUsers(t, defaults(), noAnswer())
	s.consulting()
	s.advance(5 * time.Second)
	if !s.b1.AttendedTransfer() {
		t.Fatal("no calls to transfer")
	}
	s.settle()
	s.advance(time.Second)
	if s.b1.Calls() != 1 {
		t.Errorf("a second after the transfer bob has %d calls, want the replaced one", s.b1.Calls())
	}
	s.advance(2 * time.Second)
	if s.b1.Calls() != 0 {
		t.Errorf("three seconds after the transfer bob still has %d calls", s.b1.Calls())
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// The phone ends the replaced call inside the grace: the wait stops, the
// engine sends no hang-up of its own, and the record keeps the phone's
// moment with the result transferred.
func TestThePhoneEndsTheReplacedCallFirst(t *testing.T) {
	s := newThreeUsers(t, defaults(), noAnswer())
	s.consulting()
	s.advance(5 * time.Second)
	y := replacedLeg(t, s.harness)
	if !s.b1.AttendedTransfer() {
		t.Fatal("no calls to transfer")
	}
	s.settle()
	s.advance(500 * time.Millisecond)
	at := s.clk.Now()
	if !s.b1.HangUp() {
		t.Fatal("bob has no call to hang up")
	}
	s.settle()
	if st, _ := s.eng.Stats(t.Context()); st.Timers != 0 {
		t.Errorf("the wait still runs after the phone ended the replaced call: %+v", st)
	}
	before := s.ast.Count("hangup " + string(y))
	s.advance(replacedLegGrace)
	if n := s.ast.Count("hangup " + string(y)); n != before {
		t.Errorf("the engine hung up %s %d more times after the phone did", y, n-before)
	}
	for _, l := range s.call("c2").Legs {
		if l.Channel == y && (!l.EndedAt.Equal(at) || l.Result != LegTransferred) {
			t.Errorf("bob's leg %+v, want ended at %v as transferred", l, at)
		}
	}
	s.a1.HangUp()
	s.settle()
	s.assertClean()
}

// The delayed hang-up fails once (the command times out): it is tried
// again, as the clean-up of an ended call does, and nothing is left behind
// without a reconnect.
func TestAFailedDelayedHangUpIsTriedAgain(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Features = StaticFeatures{F: defaults()}
		c.CommandTimeout = 20 * time.Millisecond
	})
	s := &threeUsers{harness: h}
	s.alice = h.user("alice", "201", "Alice Example")
	s.bob = h.user("bob", "202", "Bob Example")
	s.carol = h.user("carol", "203", "Carol Example")
	s.a1 = h.device(s.alice, "a1", fake.Behaviour{})
	s.b1 = h.device(s.bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	s.c1 = h.device(s.carol, "c1", noAnswer())
	s.consulting()
	s.advance(5 * time.Second)
	if !s.b1.AttendedTransfer() {
		t.Fatal("no calls to transfer")
	}
	s.settle()
	s.ast.Stall("hang up channel", 1)
	s.advance(replacedLegGrace)
	if !s.ast.Did("stalled hang up channel") {
		t.Fatalf("no stalled hang-up: %v", s.ast.Actions())
	}
	s.advance(30 * time.Second)
	if s.b1.Calls() != 0 {
		t.Errorf("bob's replaced call is still up 30 s later: %v", s.ast.Leftovers())
	}
	if st, _ := s.eng.Stats(t.Context()); st.Calls != 1 {
		t.Errorf("the engine holds %+v, want only the first call", st)
	}
	s.a1.HangUp()
	s.settle()
	s.advance(10 * time.Second)
	s.assertClean()
}
