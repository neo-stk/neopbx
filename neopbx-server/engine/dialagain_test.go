package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// quickCommands: a request to an Asterisk that stands still ends soon.
func quickCommands(c *Config) { c.CommandTimeout = 50 * time.Millisecond }

// Asterisk does not answer the dial as a parked call comes back, for longer than
// the server waits. The caller keeps the music, the parker rings once Asterisk
// answers again, and when it does not for half a minute the call is back on its
// slot, where anybody takes it, and comes back again (#2995).
func TestAParkedCallerIsNotHungUpWhileAsteriskDoesNotAnswer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stalls int
		api    bool // carol takes the call through the API, not its time that is up
	}{{"for a moment", 1, false}, {"for long", 100, false}, {"for long, taken through the API", 100, true}} {
		t.Run(tc.name, func(t *testing.T) {
			w := newParkWorldWith(t, twoSlots(), quickCommands)
			w.talking()
			w.b1.Transfer("701")
			w.settle()
			w.b1.SetBehaviour(fake.Behaviour{})
			rings := w.b1
			w.ast.Stall("originate", tc.stalls)
			if tc.api {
				rings = w.c1
				if err := w.eng.RetrieveParked(t.Context(), "carol", "c1"); err != nil {
					t.Fatal(err)
				}
			} else {
				w.advance(61 * time.Second)
			}
			if tc.stalls > 1 && rings.Ringing() || w.a1.Hears() != "moh" {
				t.Fatalf("the phone rings %v, the caller hears %q", rings.Ringing(), w.a1.Hears())
			}
			if tc.stalls > 1 {
				w.advance(35 * time.Second)
				if len(w.parked("s1")) != 1 {
					t.Fatalf("the call is not back on its slot: %v", w.changes)
				}
				if w.a1.Hears() != "moh" {
					t.Fatalf("the caller hears %q on the slot", w.a1.Hears())
				}
				w.ast.Stall("originate", -1000)
				w.advance(parkAgain + time.Second)
				rings = w.b1 // whoever parked it
			}
			w.advance(3 * time.Second)
			if !rings.Ringing() {
				t.Fatalf("nobody rings: %v", segmentKinds(w.call("c1")))
			}
			rings.Answer()
			w.settle()
			if !w.a1.TalksTo(rings) {
				t.Fatal("whoever answered and the parked caller do not talk")
			}
			w.a1.HangUp()
			w.settle()
			w.assertClean()
		})
	}
}

// The same for the target of a blind transfer, for the second phone of a call the
// API placed, and for a ringing phone nobody waits for any more.
func TestADialAsteriskDidNotAnswerIsTriedAgain(t *testing.T) {
	t.Run("a transfer", func(t *testing.T) {
		w := newParkWorldWith(t, twoSlots(), quickCommands)
		w.talking()
		w.ast.Stall("originate", 3)
		w.b1.Transfer("203")
		w.advance(8 * time.Second)
		if !w.c1.Ringing() || w.a1.Hears() != "moh" {
			t.Fatalf("carol rings %v, alice hears %q", w.c1.Ringing(), w.a1.Hears())
		}
		w.c1.Answer()
		w.settle()
		if !w.a1.TalksTo(w.c1) {
			t.Fatal("alice and carol do not talk")
		}
		w.a1.HangUp()
		w.settle()
		w.assertClean()
	})
	// Asterisk makes the first channel after all, and it ends: that is not the end
	// of the leg, whose next try rings
	t.Run("the first channel comes late", func(t *testing.T) {
		w := newParkWorldWith(t, twoSlots(), quickCommands)
		w.talking()
		w.ast.LoseAnswers("originate", 3)
		w.b1.Transfer("203")
		w.settle()
		for range 5 {
			w.advance(time.Second)
		}
		if !w.c1.Ringing() || w.a1.Hears() != "moh" {
			t.Fatalf("carol rings %v, alice hears %q", w.c1.Ringing(), w.a1.Hears())
		}
		w.c1.Answer()
		w.settle()
		if !w.a1.TalksTo(w.c1) {
			t.Fatal("alice and carol do not talk")
		}
		w.a1.HangUp()
		w.advance(time.Minute)
		w.assertClean()
	})
	// The same for a dial that waited for its phone's move to another SIP keeper
	t.Run("after a move", func(t *testing.T) {
		w := newParkWorldWith(t, twoSlots(), quickCommands)
		w.talking()
		startMove(t, w.harness, "c1")
		w.b1.Transfer("203")
		w.settle()
		w.ast.Stall("originate", 2)
		if err := w.eng.DeviceMoved(t.Context(), "c1"); err != nil {
			t.Fatal(err)
		}
		w.advance(5 * time.Second)
		if !w.c1.Ringing() || w.a1.Hears() != "moh" {
			t.Fatalf("carol rings %v, alice hears %q", w.c1.Ringing(), w.a1.Hears())
		}
		w.c1.Answer()
		w.settle()
		if !w.a1.TalksTo(w.c1) {
			t.Fatal("alice and carol do not talk")
		}
		w.a1.HangUp()
		w.settle()
		w.assertClean()
	})
	t.Run("the caller hangs up meanwhile", func(t *testing.T) {
		w := newParkWorldWith(t, twoSlots(), quickCommands)
		w.ast.Stall("originate", 2)
		w.a1.Dial("203")
		w.advance(time.Second)
		w.a1.HangUp()
		w.advance(5 * time.Second)
		if w.c1.Ringing() || w.c1.Calls() != 0 {
			t.Error("the phone rings for nobody")
		}
		w.assertClean()
	})
}
