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

// Lines that only ring, all of them: the call goes back to the lines it
// left, in their order, and the last of them rings without the emergency
// ring time, as long as the last line did before (#2264): A, B, A again
// for the ring time, then B for the outbound ring time.
func TestAnEmergencyCallGoesBackToLinesThatOnlyRang(t *testing.T) {
	h := newRoutingHarness(t)
	endsAtTwoMinutes(h)
	h.carrierA.SetNumber("112", fake.Behaviour{})
	h.carrierB.SetNumber("112", fake.Behaviour{})
	h.a1.Dial("112")
	h.advance(2*DefaultEmergencyRing + time.Second)
	if len(h.carrierA.Dials()) != 2 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("after B's ring time: A %d dials, B %d, want A again", len(h.carrierA.Dials()), len(h.carrierB.Dials()))
	}
	h.advance(DefaultEmergencyRing)
	if len(h.carrierA.Dials()) != 2 || len(h.carrierB.Dials()) != 2 {
		t.Fatalf("after A's second ring time: A %d dials, B %d, want B again", len(h.carrierA.Dials()), len(h.carrierB.Dials()))
	}
	h.advance(h.eng.cfg.OutboundRingTimeout - 10*time.Second)
	if rec := h.call("c1"); rec.Outcome != "" || len(h.carrierA.Dials()) != 2 {
		t.Fatalf("the last line was cut before the outbound ring time: %+v, A %d dials", rec, len(h.carrierA.Dials()))
	}
	h.advance(20 * time.Second)
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// The case of the review: line A's control room answers after 40 s, line
// B refuses the call at once. The call leaves A at the ring time, B
// fails, and the call goes back to A, which now rings without the
// emergency ring time and is answered (#2264).
func TestAnEmergencyCallGoesBackToALineThatOnlyRangWhenTheNextRefuses(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 40 * time.Second})
	h.carrierB.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing + time.Second)
	if len(h.carrierA.Dials()) != 2 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("after A's ring time and B's refusal: A %d dials, B %d; record %+v",
			len(h.carrierA.Dials()), len(h.carrierB.Dials()), h.call("c1"))
	}
	h.advance(35 * time.Second)
	if h.a1.TalksTo(h.carrierA) || len(h.carrierA.Dials()) != 2 || h.call("c1").Outcome != "" {
		t.Fatalf("A again: cut or answered early, %d dials", len(h.carrierA.Dials()))
	}
	h.advance(10 * time.Second)
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("A answered at 40 s of its second dial, a1 does not talk to it: %v", h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.TrunkID != "1" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// Three lines with a refusal in the middle: A rings, B refuses, C rings.
// A and C are left at the ring time, B is never dialled again; then A
// for the ring time and C without it.
func TestAnEmergencyCallGoesBackOnlyToTheLinesThatRang(t *testing.T) {
	h, third := withLine3(t)
	h.carrierA.SetNumber("112", fake.Behaviour{})
	h.carrierB.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	third.SetNumber("112", fake.Behaviour{AnswerAfter: 50 * time.Second})
	h.a1.Dial("112")
	h.advance(2*DefaultEmergencyRing + time.Second)
	if len(h.carrierA.Dials()) != 2 || len(h.carrierB.Dials()) != 1 || len(third.Dials()) != 1 {
		t.Fatalf("after C's ring time: A %d, B %d, C %d dials", len(h.carrierA.Dials()), len(h.carrierB.Dials()), len(third.Dials()))
	}
	h.advance(DefaultEmergencyRing)
	if len(h.carrierA.Dials()) != 2 || len(h.carrierB.Dials()) != 1 || len(third.Dials()) != 2 {
		t.Fatalf("after A's second ring time: A %d, B %d, C %d dials", len(h.carrierA.Dials()), len(h.carrierB.Dials()), len(third.Dials()))
	}
	h.advance(50 * time.Second)
	if !h.a1.TalksTo(third) {
		t.Fatalf("C rang without a limit and answered at 50 s: %v", h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A second server is a hop of its own: line A's first server only rings,
// its second refuses, line B refuses, and the call goes back to the first
// server of line A.
func TestAnEmergencyCallGoesBackToTheServerThatOnlyRang(t *testing.T) {
	h, second := newSecondHarness(t, nil)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 40 * time.Second})
	second.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.carrierB.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing + time.Second)
	if len(h.carrierA.Dials()) != 2 || len(second.Dials()) != 1 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("first server %d, second %d, line B %d dials", len(h.carrierA.Dials()), len(second.Dials()), len(h.carrierB.Dials()))
	}
	h.advance(45 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || len(second.Dials()) != 1 {
		t.Fatalf("the first server again: talks %v, second %d dials", h.a1.TalksTo(h.carrierA), len(second.Dials()))
	}
	h.a1.HangUp()
	h.assertClean()
}

// The caller hangs up while the call rings a line again: the line's leg
// ends and nothing more is dialled.
func TestAnEmergencyCallerHangsUpWhileALineRingsAgain(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{})
	h.carrierB.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("112")
	h.advance(DefaultEmergencyRing + 5*time.Second)
	if len(h.carrierA.Dials()) != 2 || !h.carrierA.Ringing() {
		t.Fatalf("A does not ring again: %d dials", len(h.carrierA.Dials()))
	}
	h.a1.HangUp()
	h.settle()
	h.advance(5 * time.Minute)
	if rec := h.call("c1"); rec.Outcome != OutcomeCancelled || len(h.carrierA.Dials()) != 2 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("record %+v, A %d, B %d dials", rec, len(h.carrierA.Dials()), len(h.carrierB.Dials()))
	}
	h.assertClean()
}

// A restart while the call goes back to the lines it left: the fresh
// engine knows which lines were left from the snapshot, leaves A again at
// its ring time and lets B ring without a limit, where B answers.
func TestAnEmergencyCallGoesBackToLeftLinesAfterARestart(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{})
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: 45 * time.Second})
	h.a1.Dial("112")
	h.advance(2*DefaultEmergencyRing + 10*time.Second)
	if len(h.carrierA.Dials()) != 2 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("before the restart: A %d, B %d dials", len(h.carrierA.Dials()), len(h.carrierB.Dials()))
	}
	h.restart(nil)
	h.advance(DefaultEmergencyRing - 10*time.Second + time.Second)
	if len(h.carrierB.Dials()) != 2 {
		t.Fatalf("A was not left at its ring time after the restart: A %d, B %d dials; %v",
			len(h.carrierA.Dials()), len(h.carrierB.Dials()), h.ast.Leftovers())
	}
	h.advance(46 * time.Second)
	if !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("B rang without a limit and answered at 45 s: %v", h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A snapshot from before the lines left were kept in it is still read: a
// restart while the first line rings goes on as before.
func TestAnEmergencyCallReadsASnapshotWithoutLeftLines(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("112", fake.Behaviour{})
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(10 * time.Second)
	h.restart(func() {
		editSnapshots(t, h, func(m map[string]any) {
			if d, ok := m["dial"].(map[string]any); ok {
				delete(d, "left")
				delete(d, "again")
				delete(d, "pass")
			}
		})
	})
	h.advance(DefaultEmergencyRing)
	if !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("line B: %v", h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A line that answered in Asterisk as its ring time ran out is kept,
// whichever the engine handles first: the answer, or the timer while
// Asterisk has the line up and its event is still on the way.
func TestAnEmergencyCallKeepsALineThatAnswersAtItsRingTime(t *testing.T) {
	for _, tc := range []struct {
		name      string
		answer    time.Duration
		holdEvent bool
	}{
		{"the answer handled first", DefaultEmergencyRing - time.Nanosecond, false},
		{"the timer handled first", DefaultEmergencyRing, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRoutingHarness(t)
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: tc.answer})
			h.a1.Dial("112")
			h.settle()
			if tc.holdEvent {
				h.ast.HoldEvents(lineChannel(h, "1"))
			}
			h.advance(DefaultEmergencyRing + time.Second)
			if tc.holdEvent {
				h.ast.ReleaseEvents(lineChannel(h, "1"))
				h.settle()
			}
			if !h.a1.TalksTo(h.carrierA) || len(h.carrierB.Dials()) != 0 {
				t.Fatalf("a1 talks to A %v, line B %d dials; %v", h.a1.TalksTo(h.carrierA), len(h.carrierB.Dials()), h.ast.Leftovers())
			}
			h.a1.HangUp()
			h.assertClean()
		})
	}
	t.Run("the last line, the timer handled first", func(t *testing.T) {
		h := newRoutingHarness(t)
		h.carrierA.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseCongestion})
		h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: h.eng.cfg.OutboundRingTimeout})
		h.a1.Dial("112")
		h.settle()
		h.ast.HoldEvents(lineChannel(h, "2"))
		h.advance(h.eng.cfg.OutboundRingTimeout + time.Second)
		h.ast.ReleaseEvents(lineChannel(h, "2"))
		h.settle()
		if !h.a1.TalksTo(h.carrierB) {
			t.Fatalf("the last line's answer was cut: %v", h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	})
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

// endsAtTwoMinutes has the last line of an emergency call ring for the outbound ring time and no
// longer (Config.EmergencyStays), for a test about what happens at its end.
func endsAtTwoMinutes(h *routingHarness) {
	h.t.Helper()
	h.cfg.EmergencyStays = time.Second // for a server that starts later
	if err := h.eng.Exec(h.t.Context(), func() { h.eng.cfg.EmergencyStays = time.Second }); err != nil {
		h.t.Fatal(err)
	}
}

// hungUp waits until a line has no call any more: Asterisk is asked beside the loop.
func hungUp(t *testing.T, line *fake.Phone) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); line.Calls() != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the line still has the call")
		}
	}
}
