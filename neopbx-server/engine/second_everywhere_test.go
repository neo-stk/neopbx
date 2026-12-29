package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// withSecond gives line 1 a second server and says which servers are down.
func withSecond(h *routingHarness, down map[string]bool) *fake.Phone {
	tr := h.r.Trunks["1"]
	tr.Second = true
	h.r.Trunks["1"] = tr
	h.stopEngine()
	h.cfg.TrunkDown = func(id string) bool { return down[id] }
	h.startEngine()
	h.settle()
	return h.ast.AddPhone("trk-1"+SecondServerSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Hour})
}

// The calls that dial an outside number with code of their own go to a line's
// second server as a dialled call does (#213): at once while the first is
// down, and after it when it cannot take the call. A line that is full is
// full on both.
func TestEveryCallToAnOutsideNumberGoesToTheSecondServer(t *testing.T) {
	for name, start := range callsOutside {
		for _, tc := range []struct {
			name          string
			down          map[string]bool
			change        func(h *routingHarness)
			first, second int
			next          int
		}{
			{name: "the first is down", down: map[string]bool{"1": true}, second: 1},
			{name: "the first fails", first: 1, second: 1, change: func(h *routingHarness) {
				h.carrierA.SetBehaviour(fake.Behaviour{FailCause: asterisk.CauseCongestion})
			}},
			{name: "the first says nothing", first: 1, second: 1, change: func(h *routingHarness) { h.carrierA.SetBehaviour(saysNothing) }},
			{name: "both are up", first: 1},
			{name: "both are down", down: map[string]bool{"1": true, "1" + SecondServerSuffix: true}, next: 1},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				var second *fake.Phone
				h := start(t, func(h *routingHarness) {
					second = withSecond(h, tc.down)
					h.carrierA.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
					h.carrierB.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
					if tc.change != nil {
						tc.change(h)
					}
				})
				h.advance(serverSilence + time.Second)
				if a, s, b := len(h.carrierA.Dials()), len(second.Dials()), len(h.carrierB.Dials()); a != tc.first || s != tc.second || b != tc.next {
					t.Fatalf("dialled the first server %d times, the second %d, the next line %d; want %d, %d, %d", a, s, b, tc.first, tc.second, tc.next)
				}
			})
		}
	}
}

// Alice talks to a caller, calls an outside number and joins the two while it
// rings: the line's second server can take the call that goes on.
func TestATransferWhileItRingsCountsTheSecondServer(t *testing.T) {
	down := map[string]bool{}
	h := newRoutingHarness(t, func(r *Routing) { r.Outbound[0].TrunkIDs = []string{"1"} })
	second := withSecond(h, down)
	h.b1.Dial("201")
	h.settle()
	h.a1.Answer()
	h.settle()
	h.a1.Hold()
	h.carrierA.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
	h.a1.Dial(outsideNational)
	h.settle()
	down["1"] = true
	if err := h.eng.JoinCalls(context.Background(), "c1", "c2", "alice"); err != nil {
		t.Fatalf("the transfer is refused: %v", err)
	}
	h.settle()
	if len(second.Dials()) != 1 {
		t.Fatal("the second server is not dialled")
	}
}

// Somebody who took a call on their mobile is on a call, also after a restart
// of the server. While the mobile only rings, or answered and nobody took the
// call there, they are not. The call log has them as who answered, with the
// line and the number.
func TestACallTakenOnTheMobileIsThePersons(t *testing.T) {
	h := newRoutingHarness(t)
	bob := Extension{ID: "bob", Number: "202", Name: "Bob"}
	h.carrierA.SetBehaviour(fake.Behaviour{})
	h.a1.Dial(outsideNational)
	h.settle()
	probe := func(want bool, when string) {
		t.Helper()
		got := false
		_ = h.eng.Exec(t.Context(), func() {
			other := &Call{e: h.eng, ID: "other"}
			got = other.ExtensionOnCall("bob")
		})
		if got != want {
			t.Errorf("%s: Bob is on a call: %v, want %v", when, got, want)
		}
	}
	leg := func(fn func(l *Leg)) {
		_ = h.eng.Exec(t.Context(), func() {
			for _, l := range h.eng.legs {
				if l.Trunk == "1" {
					fn(l)
				}
			}
		})
	}
	// As the mobile of Bob's a colleague calls
	leg(func(l *Leg) { l.mobileOf = bob })
	probe(false, "ringing")
	leg(func(l *Leg) { l.State = LegUp })
	probe(false, "answered, not taken")
	leg(func(l *Leg) { l.State = LegRinging })
	h.carrierA.Answer()
	h.settle()
	probe(true, "taken")
	if p := h.call("c1").AnsweredBy; p == nil || p.ExtensionID != "bob" || p.TrunkID != "1" || p.Number == "" || p.Name != "Bob" {
		t.Errorf("answered by %+v, want Bob over line 1 with the number", p)
	}
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	probe(true, "after a restart")
	h.a1.HangUp()
	h.settle()
	probe(false, "after the call")
}
