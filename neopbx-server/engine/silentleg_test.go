package engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

const outsideNational, outsideE164 = "03023125099", "+493023125099"

// callsOutside are the calls that dial an outside number with code of their own. ready runs
// before the number is dialled.
var callsOutside = map[string]func(t *testing.T, ready func(h *routingHarness)) *routingHarness{
	"a fax": func(t *testing.T, ready func(h *routingHarness)) *routingHarness {
		h := newFaxHarness(t, thirdLine)
		ready(h.routingHarness)
		if _, err := h.send(outsideNational); err != nil {
			t.Fatal(err)
		}
		return h.routingHarness
	},
	"somebody a room calls": func(t *testing.T, ready func(h *routingHarness)) *routingHarness {
		w := newCallInWorld(t, openRoom())
		thirdLine(w.r)
		ready(w.routingHarness)
		w.b1.Dial("800")
		w.settle()
		if _, err := w.callIn(outsideE164); err != nil {
			t.Fatal(err)
		}
		return w.routingHarness
	},
	"somebody who is added": func(t *testing.T, ready func(h *routingHarness)) *routingHarness {
		h := newRoutingHarness(t, thirdLine)
		ready(h)
		h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
		h.a1.Dial("202")
		h.advance(2 * time.Second)
		if err := h.eng.AddParty(t.Context(), "c1", "bob", outsideNational); err != nil {
			t.Fatal(err)
		}
		return h
	},
	"a call that moves": func(t *testing.T, ready func(h *routingHarness)) *routingHarness {
		h := newRoutingHarness(t, thirdLine)
		ready(h)
		h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
		h.a1.Dial("202")
		h.advance(2 * time.Second)
		if _, err := h.eng.MoveCall(t.Context(), MoveRequest{CallID: "c1", ExtensionID: "alice", Number: outsideE164}); err != nil {
			t.Fatal(err)
		}
		return h
	},
}

// The calls that dial an outside number with code of their own leave a server that says
// nothing after the same time as a dialled call (#3390).
func TestEveryCallToAnOutsideNumberLeavesAServerThatSaysNothing(t *testing.T) {
	for name, start := range callsOutside {
		t.Run(name, func(t *testing.T) {
			h := start(t, func(h *routingHarness) { h.carrierA.SetBehaviour(saysNothing) })
			third := h.ast.AddPhone("trk-3", asterisk.Party{}, fake.Behaviour{})
			h.carrierB.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
			h.settle()
			if a, b := len(h.carrierA.Dials()), len(h.carrierB.Dials()); a != 1 || b != 0 {
				t.Fatalf("line 1 has %d dials, line 2 %d", a, b)
			}
			h.advance(serverSilence - 100*time.Millisecond)
			if n := len(h.carrierB.Dials()); n != 0 {
				t.Fatal("line 2 was dialled before the time was over")
			}
			h.advance(200 * time.Millisecond)
			if a, b := h.carrierA.Calls(), len(h.carrierB.Dials()); a != 0 || b != 1 {
				t.Errorf("line 1 has %d calls, line 2 was dialled %d times", a, b)
			}
			h.advance(time.Second)
			if n := len(third.Dials()); n != 0 {
				t.Errorf("line 3 was dialled %d times while line 2 rings", n)
			}
		})
	}
}

// The person answers as their leg is left, and Asterisk tells so only after it hung the leg
// up: that answer is dropped, whatever kind of call it is. The next line rings on alone.
func TestAnAnswerAfterALegWasLeftIsDropped(t *testing.T) {
	for name, start := range callsOutside {
		t.Run(name, func(t *testing.T) {
			h := start(t, func(h *routingHarness) {
				port := &lineHooks{Port: h.ast, silent: true}
				h.stopEngine()
				h.cfg.Asterisk = port
				h.startEngine()
				h.settle()
				port.set(&port.hangup, func(context.Context) error {
					port.set(&port.hangup, nil)
					if !h.carrierA.Answer() {
						t.Error("line 1 has no call to answer")
					}
					return nil
				})
				h.carrierA.SetBehaviour(fake.Behaviour{RespondAfter: serverSilence - 100*time.Millisecond, AnswerAfter: time.Hour})
			})
			third := h.ast.AddPhone("trk-3", asterisk.Party{}, fake.Behaviour{})
			h.carrierB.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
			h.settle()
			var leg *Leg
			for _, l := range h.eng.legs {
				if l.Trunk == "1" {
					leg = l
				}
			}
			h.ast.HoldEvents(leg.Channel)
			h.advance(serverSilence + 100*time.Millisecond)
			if !h.carrierB.Ringing() {
				t.Fatal("line 2 does not ring")
			}
			h.ast.ReleaseEvents(leg.Channel)
			h.advance(time.Second)
			if !h.carrierB.Ringing() || h.carrierA.Calls() != 0 || len(h.carrierB.Dials()) != 1 || len(third.Dials()) != 0 {
				t.Errorf("line 2 rings: %v, line 1 has %d calls, dialled line 2 %d times, line 3 %d times",
					h.carrierB.Ringing(), h.carrierA.Calls(), len(h.carrierB.Dials()), len(third.Dials()))
			}
			if l := h.call(leg.call.ID).Legs[leg.index]; l.Result != LegUnavailable || !l.AnsweredAt.IsZero() {
				t.Errorf("the leg that was left is %s, answered at %s", l.Result, l.AnsweredAt)
			}
		})
	}
}

// addsOutside is a call of two to which bob adds an outside number over line 1. The line
// down is not signed in.
func addsOutside(t *testing.T, first fake.Behaviour, down string, change func(h *routingHarness, port *lineHooks), routing ...func(*Routing)) *routingHarness {
	t.Helper()
	h := newRoutingHarness(t, routing...)
	port := &lineHooks{Port: h.ast}
	h.stopEngine()
	h.cfg.Asterisk = port
	h.cfg.TrunkDown = func(id string) bool { return down == id }
	h.startEngine()
	h.settle()
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
	h.carrierA.SetNumber("+493023125099", first)
	h.carrierB.SetNumber("03023125099", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("202")
	h.advance(2 * time.Second)
	if change != nil {
		change(h, port)
	}
	if err := h.eng.AddParty(t.Context(), "c1", "bob", "03023125099"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	return h
}

// Such a leg stays with a server that said anything, and with a silent one when no other
// line can take it. Asterisk is asked again as long as it cannot say.
func TestALegToAnOutsideNumberStaysWithItsLine(t *testing.T) {
	for name, tc := range map[string]struct {
		first   fake.Behaviour
		routing func(*Routing)
		unsure  bool
		down    string
		then    int // dials of line 2 once Asterisk says it
	}{
		"100 Trying":             {first: fake.Behaviour{RespondAfter: 20 * time.Second}},
		"the other line is down": {first: saysNothing, down: "2"},
		"no other line":          {first: saysNothing, routing: func(r *Routing) { delete(r.Trunks, "2") }},
		"Asterisk is silent":     {first: saysNothing, unsure: true, then: 1},
	} {
		t.Run(name, func(t *testing.T) {
			var port *lineHooks
			var routing []func(*Routing)
			if tc.routing != nil {
				routing = append(routing, tc.routing)
			}
			h := addsOutside(t, tc.first, tc.down, func(_ *routingHarness, p *lineHooks) {
				if port = p; tc.unsure {
					p.set(&p.heard, func(context.Context) error { return errNoAnswer })
				}
			}, routing...)
			h.advance(serverSilence + 5*time.Second)
			if h.carrierA.Calls() != 1 || len(h.carrierB.Dials()) != 0 {
				t.Fatalf("line 1 has %d calls, line 2 was dialled %d times", h.carrierA.Calls(), len(h.carrierB.Dials()))
			}
			port.set(&port.heard, nil)
			h.advance(3 * time.Second)
			if n := len(h.carrierB.Dials()); n != tc.then {
				t.Errorf("line 2 was dialled %d times, want %d", n, tc.then)
			}
			h.a1.HangUp()
			h.b1.HangUp()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

func thirdLine(r *Routing) {
	line := r.Trunks["2"]
	line.ID, line.Name = "3", "Carrier C"
	r.Trunks["3"] = line
	r.Outbound[0].TrunkIDs = []string{"1", "2", "3"}
}

// Whoever is added is called over one line at a time: when a line refuses the call or says
// nothing, the next one has it, and nothing that comes later from the first line dials a
// third one beside it.
func TestWhoeverIsAddedIsCalledOverOneLineAtATime(t *testing.T) {
	for name, first := range map[string]fake.Behaviour{
		"the first line refuses":      {FailCause: asterisk.CauseCongestion, FailSIP: 503, RespondAfter: time.Second},
		"the first line says nothing": saysNothing,
	} {
		for _, late := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, its end is late: %v", name, late), func(t *testing.T) {
				h := addsOutside(t, first, "", nil, thirdLine)
				third := h.ast.AddPhone("trk-3", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
				h.carrierB.SetNumber("03023125099", fake.Behaviour{FailCause: asterisk.CauseCongestion, FailSIP: 503, RespondAfter: 5 * time.Second})
				leg := lineChannel(h, "1")
				if late {
					h.ast.HoldEvents(leg)
				}
				h.advance(serverSilence + 100*time.Millisecond)
				h.ast.ReleaseEvents(leg)
				h.advance(time.Second)
				if b, c := len(h.carrierB.Dials()), len(third.Dials()); b != 1 || c != 0 {
					t.Fatalf("line 2 was dialled %d times, line 3 %d times", b, c)
				}
				// Once line 2 refuses too, it is line 3's turn
				h.advance(7 * time.Second)
				if !h.a1.TalksTo(third) || len(third.Dials()) != 1 {
					t.Errorf("line 3 was dialled %d times and has the call: %v", len(third.Dials()), h.a1.TalksTo(third))
				}
				h.a1.HangUp()
				h.b1.HangUp()
				h.advance(time.Minute)
				h.assertClean()
			})
		}
	}
}

// The person answers as the leg is left. Once Asterisk hung it up they are gone and the next
// line is dialled; when it could not, they join the call and nobody else is dialled.
func TestALegThatAnswersAsItIsLeft(t *testing.T) {
	for name, hungUp := range map[string]bool{"Asterisk hung it up": true, "Asterisk did not": false} {
		t.Run(name, func(t *testing.T) {
			var port *lineHooks
			rings := fake.Behaviour{RespondAfter: serverSilence - 100*time.Millisecond, AnswerAfter: time.Hour}
			h := addsOutside(t, rings, "", func(_ *routingHarness, p *lineHooks) { port, p.silent = p, true }, thirdLine)
			third := h.ast.AddPhone("trk-3", asterisk.Party{}, fake.Behaviour{})
			leg := lineChannel(h, "1")
			h.ast.HoldEvents(leg)
			port.set(&port.hangup, func(context.Context) error {
				port.set(&port.hangup, nil)
				if !h.carrierA.Answer() {
					t.Error("line 1 has no call to answer")
				}
				h.ast.ReleaseEvents(leg)
				if hungUp {
					return nil
				}
				return errNoAnswer
			})
			h.advance(serverSilence + 3*time.Second)
			if left := h.call("c1").Legs[2]; hungUp && (left.Result != LegUnavailable || left.Cause != asterisk.CauseNoUserResponse) {
				t.Errorf("the leg that was left ended as %s, cause %d", left.Result, left.Cause)
			}
			line, dials := h.carrierA, 0
			if hungUp {
				line, dials = h.carrierB, 1
			}
			if !h.a1.TalksTo(line) || !h.b1.TalksTo(line) || len(h.carrierB.Dials()) != dials {
				t.Errorf("the call has the person: %v, line 2 was dialled %d times, want %d: %v", h.a1.TalksTo(line), len(h.carrierB.Dials()), dials, h.ast.Leftovers())
			}
			if n := len(third.Dials()); n != 0 {
				t.Errorf("line 3 was dialled %d times for the late answer", n)
			}
			h.a1.HangUp()
			h.b1.HangUp()
			h.carrierA.HangUp()
			h.carrierB.HangUp()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// The call ends while a leg still waits for its line's first word: nothing stays behind.
func TestACallThatEndsBeforeItsLineSaidAnything(t *testing.T) {
	h := addsOutside(t, saysNothing, "", nil)
	h.advance(time.Second)
	h.a1.HangUp()
	h.b1.HangUp()
	h.settle()
	h.assertClean()
}

// Asterisk hangs the silent leg up. Its end comes before the answer to the hang-up or after
// it: the call shows why the leg was left, not the hang-up.
func TestTheEndOfALegThatWasLeft(t *testing.T) {
	for name, late := range map[string]bool{"before the answer": false, "after the answer": true} {
		t.Run(name, func(t *testing.T) {
			h := addsOutside(t, saysNothing, "", nil)
			h.carrierB.SetNumber("03023125099", fake.Behaviour{AnswerAfter: time.Hour})
			leg := lineChannel(h, "1")
			if late {
				h.ast.HoldEvents(leg)
			}
			h.advance(serverSilence + 100*time.Millisecond)
			h.ast.ReleaseEvents(leg)
			h.advance(time.Second)
			if left := h.call("c1").Legs[2]; left.Result != LegUnavailable || left.Cause != asterisk.CauseNoUserResponse {
				t.Errorf("the leg that was left ended as %s, cause %d", left.Result, left.Cause)
			}
			h.a1.HangUp()
			h.b1.HangUp()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// Asterisk gives no answer to the hang-up, and the server says nothing still: it is asked
// again, and the leg goes on to the next line once it is hung up.
func TestALegIsLeftOnceAsteriskTakesTheHangup(t *testing.T) {
	h := addsOutside(t, saysNothing, "", func(_ *routingHarness, p *lineHooks) {
		tries := 0
		p.set(&p.hangup, func(context.Context) error {
			if tries++; tries > 2 {
				return nil
			}
			return errNoAnswer
		})
	})
	h.advance(serverSilence + 1500*time.Millisecond)
	if a, b := h.carrierA.Calls(), len(h.carrierB.Dials()); a != 1 || b != 0 {
		t.Fatalf("line 1 has %d calls, line 2 was dialled %d times while line 1 is not hung up", a, b)
	}
	h.advance(3 * time.Second)
	if !h.a1.TalksTo(h.carrierB) || h.carrierA.Calls() != 0 {
		t.Errorf("line 2 was dialled %d times, line 1 has %d calls", len(h.carrierB.Dials()), h.carrierA.Calls())
	}
	h.a1.HangUp()
	h.b1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// An emergency call is never left this way, whoever asks for it.
func TestALegOfAnEmergencyCallIsNotLeftLikeOthers(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1")
	h.carrierA.SetNumber("112", saysNothing)
	h.a1.Dial("112")
	h.settle()
	leg := h.eng.legs[lineChannel(h, "1")]
	if err := h.eng.Exec(t.Context(), func() { leg.call.LeaveSilent(leg, []TrunkChoice{{TrunkID: "1"}}) }); err != nil {
		t.Fatal(err)
	}
	h.advance(connectSilence + time.Second)
	if h.carrierA.Calls() != 1 {
		t.Error("the only line of the emergency call was left")
	}
	h.overAndClean()
}
