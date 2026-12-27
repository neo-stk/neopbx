package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// answeredAsItIsLeft is an emergency call whose first line said nothing for four
// seconds. Asterisk did not answer its hang-up, and the provider answers then; as
// runs before the server hears that.
func answeredAsItIsLeft(t *testing.T, as func(h *routingHarness, port *lineHooks)) (*routingHarness, *fake.Phone, *lineHooks) {
	t.Helper()
	h, loc, port := hookedLocationHarness(t)
	h.stopEngine()
	h.cfg.CommandTimeout = 2 * readsOn
	h.startEngine()
	port.silent = true
	loc.SetNumber("112", fake.Behaviour{RespondAfter: locationSilence - 100*time.Millisecond, AnswerAfter: time.Hour})
	port.set(&port.hangup, func(context.Context) error { port.set(&port.hangup, nil); return errNoAnswer })
	h.a1.Dial("112")
	h.settle()
	h.ast.HoldEvents("c1-1")
	h.clk.Advance(locationSilence)
	h.settle()
	loc.Answer()
	if as != nil {
		as(h, port)
	}
	h.ast.ReleaseEvents("c1-1")
	h.settle()
	return h, loc, port
}

// carriedOut is the hang-up Asterisk carries out when it goes on.
func carriedOut(t *testing.T, h *routingHarness) {
	t.Helper()
	if err := h.ast.Hangup(context.Background(), "c1-1", asterisk.CauseNormal); err != nil {
		t.Fatal(err)
	}
}

// A line whose hang-up got no answer answers the emergency call, and Asterisk
// carries the hang-up out after all: the caller talked to it at once, and the call
// goes on with the next try instead of ending (#3246).
func TestAnEmergencyCallGoesOnWhenItsLineIsHungUpAfterTheAnswer(t *testing.T) {
	goesOn := func(t *testing.T, h *routingHarness) {
		t.Helper()
		h.advance(5 * time.Second)
		if wantDials(t, h, "1-loc 1"); !h.a1.TalksTo(h.carrierA) || len(h.liveCalls()) != 1 {
			t.Fatalf("the caller does not talk to the line: %+v %v", h.call("c1"), h.ast.Leftovers())
		}
		h.overAndClean()
		if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCaller {
			t.Errorf("record %+v", rec)
		}
	}
	t.Run("while they talk", func(t *testing.T) {
		h, loc, _ := answeredAsItIsLeft(t, nil)
		if !h.a1.TalksTo(loc) {
			t.Fatalf("the caller waits for the line that answered: %v", h.ast.Leftovers())
		}
		carriedOut(t, h)
		goesOn(t, h)
	})
	t.Run("before they are connected", func(t *testing.T) {
		h, _, _ := answeredAsItIsLeft(t, func(h *routingHarness, _ *lineHooks) { carriedOut(t, h) })
		goesOn(t, h)
	})
	// Its channel has left the application by then and is gone in a moment
	for name, slow := range map[string]bool{"as they are connected": false, "as they are connected, Asterisk slow": true} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := answeredAsItIsLeft(t, func(h *routingHarness, port *lineHooks) {
				if slow {
					h.ast.Stall("create bridge", 2)
				}
				port.set(&port.enter, func(context.Context) error {
					port.set(&port.enter, nil)
					return &asterisk.Error{Op: "add channel to bridge", Kind: asterisk.ErrNotInApplication, Status: 422}
				})
			})
			goesOn(t, h)
		})
	}
	t.Run("while Asterisk is slow to connect them", func(t *testing.T) {
		h, _, _ := answeredAsItIsLeft(t, func(h *routingHarness, _ *lineHooks) {
			h.ast.Stall("create bridge", 2)
		})
		carriedOut(t, h)
		goesOn(t, h)
	})
	t.Run("and its end is not told", func(t *testing.T) {
		h, _, _ := answeredAsItIsLeft(t, nil)
		h.ast.HoldEvents("c1-1")
		carriedOut(t, h)
		goesOn(t, h)
	})
	t.Run("later, Asterisk still silent about it", func(t *testing.T) {
		h, loc, port := answeredAsItIsLeft(t, func(_ *routingHarness, port *lineHooks) {
			port.set(&port.up, func(context.Context) error { return errNoAnswer })
		})
		h.advance(20 * time.Second)
		if !h.a1.TalksTo(loc) {
			t.Fatalf("the talk was cut: %v", h.ast.Leftovers())
		}
		port.set(&port.up, nil)
		carriedOut(t, h)
		goesOn(t, h)
	})
}

// So does one that was left at its ring time: the next line has the call.
func TestAnEmergencyCallGoesOnWhenALineLeftIsHungUpAfterItsAnswer(t *testing.T) {
	h, _, port := ringsUntilTheEnd(t, 50*time.Millisecond, 2, false)
	line := lineChannel(h, "1")
	port.holdHangups(1, false)
	h.clk.Advance(time.Second)
	port.waitHangups(t, 1)
	h.carrierA.Answer()
	h.settle()
	if !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("the line that answered is not connected: %v", h.ast.Leftovers())
	}
	if err := h.ast.Hangup(context.Background(), line, asterisk.CauseNoAnswer); err != nil {
		t.Fatal(err)
	}
	h.settle()
	wantDials(t, h, "1 2")
	h.carrierB.Answer()
	h.settle()
	if !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("the next line's answer did not connect: %v", h.ast.Leftovers())
	}
	h.overAndClean()
}

// Any other end of the talk ends the call: the emergency service or the caller
// hangs up, or Asterisk does once it is clear that the line stayed.
func TestATalkOnALineThatWasLeftEndsAsAlways(t *testing.T) {
	for name, c := range map[string]struct {
		end func(h *routingHarness, loc *fake.Phone)
		by  EndedBy
	}{
		"the other side": {func(_ *routingHarness, loc *fake.Phone) { loc.HangUp() }, EndedByCallee},
		"the caller":     {func(h *routingHarness, _ *fake.Phone) { h.a1.HangUp() }, EndedByCaller},
		"later": {func(h *routingHarness, _ *fake.Phone) {
			h.advance(hangupReadFor)
			carriedOut(t, h)
		}, EndedByCallee},
	} {
		t.Run(name, func(t *testing.T) {
			h, loc, _ := answeredAsItIsLeft(t, nil)
			c.end(h, loc)
			h.settle()
			wantDials(t, h, "1-loc")
			if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.EndedBy != c.by {
				t.Errorf("record %+v", rec)
			}
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}
