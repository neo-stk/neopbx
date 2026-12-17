package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// newSecondHarness is the routing harness with a second server on line 1
// (#213): the fake answers its endpoint trk-1-2 as a phone of its own.
func newSecondHarness(t *testing.T, down func(string) bool, change ...func(*Routing)) (*routingHarness, *fake.Phone) {
	t.Helper()
	h := newRoutingHarness(t, append([]func(*Routing){func(r *Routing) {
		tr := r.Trunks["1"]
		tr.Second = true
		r.Trunks["1"] = tr
	}}, change...)...)
	if down != nil {
		h.stopEngine()
		h.cfg.TrunkDown = down
		h.startEngine()
	}
	second := h.ast.AddPhone("trk-1"+SecondServerSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	return h, second
}

// An outside call the line's first server cannot take (503) goes to the
// line's second server before the next line, with the line's caller ID
// and in the line's record; a busy number does not.
func TestAnOutsideCallTheFirstServerCannotTakeGoesToTheSecond(t *testing.T) {
	h, second := newSecondHarness(t, nil)
	h.carrierA.SetNumber("+494066969503", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("04066969503")
	h.advance(2 * time.Second)
	if len(h.carrierA.Dials()) != 1 || len(second.Dials()) != 1 || len(h.carrierB.Dials()) != 0 || !h.a1.TalksTo(second) {
		t.Fatalf("503 on the first server: first %v, second %v, next line %v", h.carrierA.Dials(), second.Dials(), h.carrierB.Dials())
	}
	if d := second.Dials()[0]; d.Number != "+494066969503" || d.CallerID.Number != "+493023125001" {
		t.Errorf("the second server got %+v, want the number and Alice's caller ID as the line sends them", d)
	}
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.TrunkID != "1" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}

	// Both servers fail: the next line
	h.carrierA.SetNumber("+494066969504", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	second.SetNumber("+494066969504", fake.Behaviour{FailCause: asterisk.CauseCongestion})
	h.a1.Dial("04066969504")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 2 || len(h.carrierB.Dials()) != 1 || !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("both servers failed: second %v, next line %v", second.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.settle()

	// Busy is the person's answer: no other server
	h.carrierA.SetNumber("+494066969486", fake.Behaviour{Busy: true})
	h.a1.Dial("04066969486")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 2 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("a busy number went on: second %v, next line %v", second.Dials(), h.carrierB.Dials())
	}
	if rec := h.call("c3"); rec.Outcome != OutcomeBusy {
		t.Fatalf("busy: %+v", rec)
	}
	h.assertClean()
}

// While the line's first server is down the call goes to its second at
// once; a second server that is down too passes the call to the next
// line.
func TestAnOutsideCallGoesToTheSecondServerWhileTheFirstIsDown(t *testing.T) {
	down := map[string]bool{"1": true}
	h, second := newSecondHarness(t, func(id string) bool { return down[id] })
	h.a1.Dial("04066969123")
	h.advance(2 * time.Second)
	if len(h.carrierA.Dials()) != 0 || len(second.Dials()) != 1 || !h.a1.TalksTo(second) {
		t.Fatalf("first down: first %v, second %v", h.carrierA.Dials(), second.Dials())
	}
	h.a1.HangUp()
	h.settle()

	down["1"+SecondServerSuffix] = true
	h.a1.Dial("04066969124")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 1 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("both down: second %v, next line %v", second.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// The line's call limit counts the second server's calls, and a full line
// does not go to its second server; an emergency call keeps its own
// route (the second server in it is another step).
func TestTheSecondServerIsTheLinesForLimitsAndNotForEmergencyCallsYet(t *testing.T) {
	h, second := newSecondHarness(t, func(id string) bool { return id == "1" }, func(r *Routing) {
		tr := r.Trunks["1"]
		tr.CallLimit = 1
		r.Trunks["1"] = tr
	})
	h.a1.Dial("04066969123")
	h.advance(2 * time.Second)
	h.b1.Dial("04066969124")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 1 || len(h.carrierB.Dials()) != 1 {
		t.Fatalf("limit 1: second %v, next line %v", second.Dials(), h.carrierB.Dials())
	}
	h.a1.HangUp()
	h.b1.HangUp()
	h.settle()

	h.carrierA.SetNumber("112", fake.Behaviour{Busy: true})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if len(second.Dials()) != 1 {
		t.Fatalf("an emergency call went to the second server: %v", second.Dials())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A call at the line's second server survives a restart of the engine as
// the line's call: it keeps talking, counts on the line and ends in its
// record (#213).
func TestACallAtTheSecondServerIsAdoptedAsTheLinesAcrossARestart(t *testing.T) {
	h, second := newSecondHarness(t, func(id string) bool { return id == "1" })
	h.a1.Dial("04066969123")
	h.advance(2 * time.Second)
	if !h.a1.TalksTo(second) {
		t.Fatalf("no call at the second server: %v", h.ast.Leftovers())
	}
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(5 * time.Second)
	if !h.a1.TalksTo(second) {
		t.Fatalf("the call did not survive the restart: %v", h.ast.Leftovers())
	}
	states, _ := h.eng.TrunkStates(context.Background())
	if states["1"].Calls != 1 || states["1"+SecondServerSuffix].Calls != 0 {
		t.Errorf("trunk states after the restart %+v, want the call on line 1", states)
	}
	live := h.liveCalls()
	if len(live) != 1 {
		t.Fatalf("live calls %+v", live)
	}
	h.a1.HangUp()
	h.settle()
	if rec, ok := h.journal.Get(live[0].ID); !ok || rec.TrunkID != "1" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}
