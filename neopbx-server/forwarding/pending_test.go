package forwarding_test

import (
	"context"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
	"github.com/neo-stk/neopbx/neopbx-server/forwarding"
)

// Bob forwards on no answer to Dave after 30 s. Bob's phone app sleeps;
// the push wakes it, and Bob presses Answer 2 s before the 30 s end. The
// forward waits while the app connects: Dave does not ring, Bob's app
// talks to Alice. When the app never answers, Dave rings once the app's
// own ring time is over (#1075).
func TestAWokenPhoneThatPressedAnswerHoldsTheNoAnswerForward(t *testing.T) {
	for _, answers := range []bool{true, false} {
		name := "answers"
		if !answers {
			name = "does not answer"
		}
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			bApp := h.device(h.bob, "b-app", fake.Behaviour{})
			bApp.SetOnline(false)
			h.wakeable["b-app"] = true
			h.state("bob", func(st *forwarding.State) {
				profile(st, forwarding.Available, func(p *forwarding.Profile) {
					p.Push = true
					p.NoAnswerSeconds = 30
					p.Forward.NoAnswer.Internal = to("extension", "dave")
				})
			})

			h.a1.Dial("202")
			h.settle()
			live, err := h.eng.Calls(context.Background())
			if err != nil || len(live) != 1 || len(live[0].WakeDevices) != 1 || !h.b1.Ringing() {
				t.Fatalf("bob's desk phone rings %v, wake %+v (%v)", h.b1.Ringing(), live, err)
			}
			h.advance(28 * time.Second)
			bApp.SetOnline(true)
			if _, err := h.eng.AnswerPending(context.Background(), engine.AnswerPendingRequest{CallID: "c1", ExtensionID: "bob", DeviceID: "b-app"}); err != nil {
				t.Fatalf("AnswerPending: %v", err)
			}
			h.settle()
			h.advance(5 * time.Second)
			if h.d1.Ringing() || !bApp.Ringing() {
				t.Fatalf("33 s: dave rings %v, bob's app rings %v", h.d1.Ringing(), bApp.Ringing())
			}
			if live, _ := h.eng.Calls(context.Background()); len(live) != 1 || live[0].State != engine.CallRinging {
				t.Fatalf("33 s: live calls %+v", live)
			}

			if answers {
				if !bApp.Answer() {
					t.Fatal("bob's app could not answer")
				}
				h.settle()
				if !h.a1.TalksTo(bApp) || h.d1.Ringing() || h.b1.Ringing() {
					t.Fatalf("alice talks to bob's app %v, dave rings %v, b1 rings %v", h.a1.TalksTo(bApp), h.d1.Ringing(), h.b1.Ringing())
				}
				h.a1.HangUp()
				h.settle()
				rec := h.call("c1")
				if got := segments(rec); got != "ring:bob:picked_up talk:bob:answered" {
					t.Errorf("segments %s", got)
				}
				if rec.Outcome != engine.OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "bob" {
					t.Errorf("record %+v", rec)
				}
				h.assertClean()
				return
			}

			// The app's own 30 s end 58 s into the call: then the forward.
			h.advance(24 * time.Second)
			if h.d1.Ringing() || !bApp.Ringing() {
				t.Fatalf("57 s: dave rings %v, bob's app rings %v", h.d1.Ringing(), bApp.Ringing())
			}
			h.advance(time.Second)
			if !h.d1.Ringing() || bApp.Ringing() {
				t.Fatalf("58 s: dave rings %v, bob's app rings %v", h.d1.Ringing(), bApp.Ringing())
			}
			h.a1.HangUp()
			h.settle()
			if got := segments(h.call("c1")); got != "ring:bob:no_answer forward:bob:no_answer ring:dave:cancelled" {
				t.Errorf("segments %s", got)
			}
			h.assertClean()
		})
	}
}
