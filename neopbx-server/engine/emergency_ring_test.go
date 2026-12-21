package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// legOn returns the record's callee leg on a trunk (the first one).
func legOn(rec CallRecord, trunk string) (LegRecord, bool) {
	for _, l := range rec.Legs {
		if l.Role == RoleCallee && l.TrunkID == trunk {
			return l, true
		}
	}
	return LegRecord{}, false
}

// An emergency call leaves a line that rings without an answer after the
// emergency ring time and tries the next line of its route (#2264): it is
// never ended by the outbound ring time while a line is left. The left
// line's leg shows that it only rang.
func TestAnEmergencyCallLeavesALineThatOnlyRings(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{})
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing - time.Second)
	if len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("before the ring time: line A %v, line B %v", h.carrierA.Dials(), h.carrierB.Dials())
	}
	h.advance(3 * time.Second)
	if len(h.carrierB.Dials()) != 1 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("after the ring time: line B %v, a1 talks to B %v", h.carrierB.Dials(), h.a1.TalksTo(h.carrierB))
	}
	if d := h.carrierB.Dials()[0]; d.Number != "112" {
		t.Errorf("line B got %+v, want 112", d)
	}
	h.a1.HangUp()
	h.settle()
	rec := h.call("c1")
	if !rec.Emergency || rec.TrunkID != "2" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}
	if l, ok := legOn(rec, "1"); !ok || l.Result != LegNoAnswer || l.Cause != asterisk.CauseNoAnswer {
		t.Errorf("line A's leg %+v, want no_answer with cause 19", l)
	}
	h.assertClean()
}

// The ring time is the routing's (NEOPBX_EMERGENCY_RING_SECONDS), and a
// line that answers before it is kept: the timer never cuts an answer.
func TestAnEmergencyCallKeepsALineThatAnswersJustBeforeTheRingTime(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) { r.EmergencyRing = 45 * time.Second })
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 44 * time.Second})
	h.a1.Dial("112")
	h.advance(2 * time.Minute)
	if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("answered at 44 s of 45: a1 talks to A %v, line B %v", h.a1.TalksTo(h.carrierA), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.TrunkID != "1" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// A line that sends neither ringing nor an answer (early media, or a 183
// without 180) counts as ringing and is left after the ring time too.
func TestAnEmergencyCallLeavesALineWithEarlyMediaOnly(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{RespondAfter: time.Hour})
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing + 2*time.Second)
	if len(h.carrierB.Dials()) != 1 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("line A never rang: line B %v", h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// The last line of the route is not cut by the emergency ring time: it
// rings as long as before (the outbound ring time), then the call ends
// as it did, so no ring time can leave every line unanswered.
func TestTheLastLineOfAnEmergencyCallRingsAsBefore(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{})
	h.carrierB.SetNumber("112", fake.Behaviour{})
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing + 2*time.Second)
	if len(h.carrierB.Dials()) != 1 {
		t.Fatalf("line B %v", h.carrierB.Dials())
	}
	h.advance(h.eng.cfg.OutboundRingTimeout - 10*time.Second)
	if rec := h.call("c1"); rec.Outcome != "" {
		t.Fatalf("the last line was cut before the outbound ring time: %v", h.ast.Leftovers())
	}
	h.advance(20 * time.Second)
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// A line with a second server (#213, #2320, #2347): the ring time counts
// for each server, the first server, then the second, then the next line.
func TestAnEmergencyCallLeavesBothServersOfALineThatOnlyRing(t *testing.T) {
	h, second := newSecondHarness(t, nil)
	h.carrierA.SetNumber("112", fake.Behaviour{})
	second.SetNumber("112", fake.Behaviour{})
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing + 2*time.Second)
	if len(second.Dials()) != 1 || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("after the first server's ring time: second %v, line B %v", second.Dials(), h.carrierB.Dials())
	}
	h.advance(DefaultEmergencyRing)
	if len(h.carrierB.Dials()) != 1 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("after the second server's ring time: line B %v", h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A restart of the engine while a line rings keeps the line's ring time:
// the fresh engine leaves the line when the time the old one set is up.
func TestAnEmergencyCallLeavesARingingLineAfterARestart(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{})
	h.a1.Dial("112")
	h.advance(10 * time.Second)
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(DefaultEmergencyRing - 10*time.Second - 2*time.Second)
	if len(h.carrierB.Dials()) != 0 {
		t.Fatalf("line B dialled before the ring time: %v", h.carrierB.Dials())
	}
	h.advance(5 * time.Second)
	if len(h.carrierB.Dials()) != 1 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("after the restart: line B %v, leftovers %v", h.carrierB.Dials(), h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.assertClean()
}
