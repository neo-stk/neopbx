package engine

import (
	"context"
	"testing"
	"time"
)

// When everybody hangs up while no server runs, the next server removes the
// call's bridge, of an emergency call and of any other. A call that goes on
// keeps its own.
func TestTheBridgeOfACallThatEndedWithoutAServerGoes(t *testing.T) {
	for _, number := range []string{"112", "202"} {
		t.Run(number, func(t *testing.T) {
			h := newRoutingHarness(t)
			h.a1.Dial(number)
			h.settle()
			other := h.b1
			if number == "112" {
				other = h.carrierA
			}
			other.Answer()
			h.settle()
			if !h.a1.TalksTo(other) {
				t.Fatal("the call is not up")
			}
			h.restart(func() {})
			h.advance(5 * time.Second)
			if !h.a1.TalksTo(other) {
				t.Fatal("the call did not outlive a restart")
			}
			// What the server saved of the call is in Asterisk: it is killed later
			// than the instant of its last write
			for end := time.Now().Add(20 * time.Second); h.eng.writesOut.Load() > 0 || h.saving(); time.Sleep(time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("the call is not saved")
				}
			}
			h.restart(func() {
				h.a1.HangUp()
				other.HangUp()
			})
			// The server reads beside the loop what the call left
			for end := time.Now().Add(20 * time.Second); len(h.ast.Leftovers()) > 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				h.advance(time.Second)
			}
			h.assertClean()
		})
	}
}

// saving reports whether snapshots still wait to be written.
func (h *routingHarness) saving() (waits bool) {
	_ = h.eng.Exec(context.Background(), func() { waits = len(h.eng.snaps.order) > 0 })
	return waits
}
