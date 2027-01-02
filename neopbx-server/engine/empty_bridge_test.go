package engine

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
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

// Only an empty bridge goes: one that somebody is in stays, whoever put them there.
func TestABridgeSomebodyIsInStays(t *testing.T) {
	h := newRoutingHarness(t)
	h.a1.Dial("202")
	h.settle()
	h.b1.Answer()
	h.settle()
	ctx := t.Context()
	for _, id := range []asterisk.BridgeID{"empty", "taken"} {
		if _, err := h.ast.CreateBridge(ctx, asterisk.BridgeRequest{ID: id, Type: "mixing"}); err != nil {
			t.Fatal(err)
		}
	}
	// b1 is in a bridge the engine knows nothing of
	_ = h.eng.Exec(ctx, func() {
		if err := h.ast.AddToBridge(ctx, "taken", h.eng.calls["c1"].legs[1].Channel, asterisk.BridgeOptions{}); err != nil {
			t.Error(err)
		}
		h.eng.endEmpty(map[asterisk.BridgeID]string{"empty": "gone1", "taken": "gone2", "c1": "c1"})
	})
	h.besides()
	for id, stays := range map[asterisk.BridgeID]bool{"empty": false, "taken": true, "c1": true} {
		if _, err := h.ast.Bridge(ctx, id); (err == nil) != stays {
			t.Errorf("bridge %s stays: %v, want %v", id, err == nil, stays)
		}
	}
}

// deafForBridges never answers what is asked about a bridge.
type deafForBridges struct {
	asterisk.Port
	asked atomic.Int32
	out   chan struct{}
}

func (p *deafForBridges) Bridge(ctx context.Context, _ asterisk.BridgeID) (asterisk.Bridge, error) {
	p.asked.Add(1)
	select {
	case p.out <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return asterisk.Bridge{}, ctx.Err()
}

// Many calls ended without a server, and Asterisk says nothing: no call waits
// for it, and it is asked once.
func TestNoCallWaitsForTheLookAtEmptyBridges(t *testing.T) {
	h := newRoutingHarness(t)
	h.stopEngine()
	port := &deafForBridges{Port: h.ast, out: make(chan struct{}, 1)}
	h.cfg.Asterisk, h.cfg.CommandTimeout = port, time.Second
	h.startEngine()
	h.settle()
	calls := map[asterisk.BridgeID]string{}
	for i := range 20 {
		calls[asterisk.BridgeID(fmt.Sprint("gone", i))] = fmt.Sprint("gone", i)
	}
	_ = h.eng.Exec(t.Context(), func() { h.eng.endEmpty(calls) })
	<-port.out
	// The question is out: a call goes its way meanwhile
	h.a1.Dial("202")
	for !h.b1.Ringing() {
		if h.eng.stopsOut.Load() == 0 {
			t.Fatal("the call waited until the question was given up")
		}
		time.Sleep(time.Millisecond)
	}
	h.besides()
	if n := port.asked.Load(); n != 1 {
		t.Errorf("Asterisk was asked %d times, want once", n)
	}
	h.a1.HangUp()
	h.settle()
}

// besides waits for what the engine asks beside its loop.
func (h *routingHarness) besides() {
	h.t.Helper()
	for end := time.Now().Add(20 * time.Second); h.eng.stopsOut.Load() > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			h.t.Fatal("a question beside the loop does not end")
		}
	}
}
