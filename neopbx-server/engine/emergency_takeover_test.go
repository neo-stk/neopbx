package engine

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// restart stops the engine and starts a fresh one over the same Asterisk;
// between lets the test change things while no engine runs.
func (h *routingHarness) restart(between func()) {
	h.t.Helper()
	h.stopEngine()
	if between != nil {
		between()
	}
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
}

// ringingAt dials 112 from a1 while line 1 (carrier A) rings for an hour
// and line 2 (carrier B) answers after a second.
func ringingAt(t *testing.T, h *routingHarness, first fake.Behaviour) {
	t.Helper()
	h.carrierA.SetNumber("112", first)
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.settle()
	h.advance(2 * time.Second)
	if h.carrierA.Calls() != 1 || h.carrierB.Calls() != 0 {
		t.Fatalf("line 1 does not ring alone: %v", h.ast.Leftovers())
	}
}

// reachedLine2 checks that the emergency call went on to line 2, which
// answered, and that line 1 was dialled once.
func reachedLine2(t *testing.T, h *routingHarness, what string) {
	t.Helper()
	if !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("%s: the call did not go on to line 2: line 1 %d dials, line 2 %d; %v", what,
			len(h.carrierA.Dials()), len(h.carrierB.Dials()), h.ast.Leftovers())
	}
	if n := len(h.carrierA.Dials()); n != 1 {
		t.Errorf("%s: line 1 was dialled %d times, want once", what, n)
	}
	live := h.liveCalls()
	if len(live) != 1 || !live[0].Emergency {
		t.Fatalf("%s: live calls %+v", what, live)
	}
	h.a1.HangUp()
	h.settle()
	rec, ok := h.journal.Get(live[0].ID)
	if !ok || !rec.Emergency || rec.TrunkID != "2" || rec.Outcome != OutcomeAnswered {
		t.Fatalf("%s: record %+v", what, rec)
	}
	h.assertClean()
}

// An emergency call whose line rang when the engine restarted goes on to
// the next line when that line then fails, refused or busy, or when it
// never answers at all, as it would have without the restart (#2358).
func TestAnEmergencyCallTakenOverWhileRingingGoesOnWhenItsLineFails(t *testing.T) {
	for _, c := range []struct {
		name  string
		first fake.Behaviour
		after func(h *routingHarness)
	}{
		{"declined", fake.Behaviour{AnswerAfter: time.Hour}, func(h *routingHarness) { h.carrierA.HangUp() }},
		{"no answer from the provider", fake.Behaviour{Unreachable: true, UnreachableAfter: 40 * time.Second},
			func(h *routingHarness) { h.advance(40 * time.Second) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newRoutingHarness(t)
			ringingAt(t, h, c.first)
			h.restart(nil)
			h.advance(time.Second)
			if h.carrierA.Calls() != 1 {
				t.Fatalf("the takeover ended the ringing line: %v", h.ast.Leftovers())
			}
			c.after(h)
			h.settle()
			h.advance(2 * time.Second)
			reachedLine2(t, h, c.name)
		})
	}
}

// The line's second server comes after a line that fails after the
// takeover; a restart while the second server rings goes on to the next
// line, never back to the first server.
func TestAnEmergencyCallTakenOverGoesOnToTheLinesSecondServerAndThenTheNextLine(t *testing.T) {
	h, second := newSecondHarness(t, nil)
	second.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(nil)
	h.carrierA.HangUp()
	h.settle()
	h.advance(time.Second)
	if second.Calls() != 1 || h.carrierB.Calls() != 0 {
		t.Fatalf("after line 1 failed: second server %d calls, line 2 %d", second.Calls(), h.carrierB.Calls())
	}
	h.restart(nil)
	h.advance(time.Second)
	second.HangUp()
	h.settle()
	h.advance(2 * time.Second)
	if len(second.Dials()) != 1 {
		t.Errorf("the second server was dialled %d times", len(second.Dials()))
	}
	reachedLine2(t, h, "second server")
}

// A line removed while the engine was down is not tried again, and the
// call goes on with the lines its place had not reached yet.
func TestAnEmergencyCallTakenOverAfterItsLineWasRemovedGoesOnWithTheOthers(t *testing.T) {
	h := newRoutingHarness(t)
	ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(func() {
		delete(h.r.Trunks, "1")
		h.r.Outbound[0].TrunkIDs = []string{"2"}
		h.r.Emergency.TrunkID = "2"
	})
	h.carrierA.HangUp()
	h.settle()
	h.advance(2 * time.Second)
	reachedLine2(t, h, "line removed")
}

// A snapshot without the dial's place (written before #2358), emergency
// channels with no snapshot at all, and a ringing line that left while
// the engine was down: each goes on with the next line instead of ending.
func TestAnEmergencyCallTakenOverWithoutItsPlaceStillGoesOn(t *testing.T) {
	ctx := context.Background()
	forEach := func(h *routingHarness, f func(id asterisk.ChannelID, v string) string) {
		app, err := h.ast.Application(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range app.Channels {
			v, _ := h.ast.GlobalVariable(ctx, SnapshotVar(id))
			if v == "" {
				continue
			}
			if err := h.ast.SetGlobalVariable(ctx, SnapshotVar(id), f(id, v)); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("old snapshot", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() {
			forEach(h, func(_ asterisk.ChannelID, v string) string {
				var m map[string]any
				if err := json.Unmarshal([]byte(v), &m); err != nil {
					t.Fatal(err)
				}
				if _, ok := m["dial"]; !ok {
					t.Fatal("the snapshot has no dial to take away")
				}
				delete(m, "dial")
				b, _ := json.Marshal(m)
				return string(b)
			})
		})
		h.carrierA.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		reachedLine2(t, h, "old snapshot")
	})
	t.Run("no snapshot", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() { forEach(h, func(asterisk.ChannelID, string) string { return "" }) })
		h.advance(emergencyPairWait + time.Second)
		if h.carrierA.Calls() != 1 {
			t.Fatalf("the paired call lost its ringing line: %v", h.ast.Leftovers())
		}
		h.carrierA.HangUp()
		h.settle()
		h.advance(2 * time.Second)
		reachedLine2(t, h, "no snapshot")
	})
	t.Run("line left during the restart", func(t *testing.T) {
		h := newRoutingHarness(t)
		ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() { h.carrierA.HangUp() })
		h.advance(2 * time.Second)
		reachedLine2(t, h, "line left")
	})
}

// The ringing hop keeps the rest of its time across the restart: the call
// gives up when it would have without the restart (the engine's ring time
// of an outside call, #2264), not later and not at once.
func TestAnEmergencyCallTakenOverKeepsTheRestOfItsRingTime(t *testing.T) {
	h := newRoutingHarness(t)
	ringingAt(t, h, fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(nil)
	left := h.eng.cfg.OutboundRingTimeout - 2*time.Second
	h.advance(left - time.Second)
	live := h.liveCalls()
	if len(live) != 1 || h.carrierA.Calls() != 1 {
		t.Fatalf("a second before its ring time ran out: live %+v, line 1 %d calls", live, h.carrierA.Calls())
	}
	h.advance(2 * time.Second)
	if h.carrierA.Calls() != 0 || len(h.liveCalls()) != 0 {
		t.Fatalf("after its ring time: line 1 %d calls, live %+v", h.carrierA.Calls(), h.liveCalls())
	}
	h.assertClean()
}
