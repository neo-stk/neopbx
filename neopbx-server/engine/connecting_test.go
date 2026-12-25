package engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// Asterisk does not answer one of the requests that connect two people, whether
// it carries it out or not. Nobody is hung up, and they talk once it answers
// (#3015). An emergency call too.
func TestAnAnswerIsConnectedOnceAsteriskAnswers(t *testing.T) {
	for _, op := range []string{"create bridge", "add channel to bridge", "answer channel"} {
		for name, silent := range map[string]func(*fake.Fake){
			"once":           func(f *fake.Fake) { f.Stall(op, 1) },
			"for a while":    func(f *fake.Fake) { f.Stall(op, 4) },
			"but did it":     func(f *fake.Fake) { f.LoseAnswers(op, 1) },
			"but did it all": func(f *fake.Fake) { f.LoseAnswers(op, 4) },
		} {
			for _, number := range []string{"202", "112"} {
				t.Run(op+" "+name+" "+number, func(t *testing.T) {
					t.Parallel()
					h := newRoutingHarnessWith(t, quickCommands)
					other := h.b1
					if number == "112" {
						other = h.carrierA
						other.SetNumber("112", fake.Behaviour{})
					}
					h.a1.Dial(number)
					h.settle()
					silent(h.ast)
					other.Answer()
					h.advance(10 * time.Second)
					if !h.a1.TalksTo(other) || !other.TalksTo(h.a1) {
						t.Fatalf("they do not talk: %v", h.ast.Leftovers())
					}
					if rec := h.call("c1"); rec.AnsweredAt.IsZero() || rec.Ended() {
						t.Errorf("record %+v", rec)
					}
					h.a1.HangUp()
					h.advance(lateBridgeFor + time.Minute)
					h.assertClean()
				})
			}
		}
	}
}

// Whoever hangs up meanwhile ends the call, and a bridge that comes only then
// does not stay (#3026).
func TestAHangUpWhileAsteriskConnectsNobody(t *testing.T) {
	for _, caller := range []bool{true, false} {
		h := newRoutingHarnessWith(t, quickCommands)
		h.a1.Dial("202")
		h.settle()
		h.ast.Stall("create bridge", 1000)
		h.b1.Answer()
		h.advance(3 * time.Second)
		if h.a1.Calls() != 1 || h.b1.Calls() != 1 {
			t.Fatalf("somebody was hung up: %v", h.ast.Leftovers())
		}
		by := EndedByCallee
		if caller {
			by = EndedByCaller
			h.a1.HangUp()
		} else {
			h.b1.HangUp()
		}
		h.advance(10 * time.Second)
		h.ast.Stall("create bridge", -1000)
		lateBridgeComes(t, h.harness, "c1")
		if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.EndedBy != by {
			t.Errorf("record %+v", rec)
		}
		h.advance(2 * lateBridgeFor)
		h.assertClean()
	}
}

// lateBridgeComes has Asterisk make a bridge the engine asked for long ago.
func lateBridgeComes(t *testing.T, h *harness, id asterisk.BridgeID) {
	t.Helper()
	if _, err := h.ast.CreateBridge(context.Background(), asterisk.BridgeRequest{ID: id}); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * giveUpLast)
	if left := h.ast.Leftovers(); len(left) != 0 {
		t.Errorf("the late bridge stays: %v", left)
	}
}

// The same for the bridge of a conference (#3026).
func TestALateConferenceBridgeDoesNotStay(t *testing.T) {
	h := newConfWorld(t, openRoom(), [2]string{}, false)
	h.cfg.CommandTimeout = 50 * time.Millisecond
	h.stopEngine()
	h.startEngine()
	h.ast.Stall("create bridge", 1)
	h.a1.Dial("800")
	h.advance(5 * time.Second)
	h.a1.HangUp()
	h.settle()
	lateBridgeComes(t, h.harness, asterisk.BridgeID(fmt.Sprintf("conf-r1-%d", start.Unix()+1)))
	h.advance(2 * lateBridgeFor)
	h.assertClean()
}

// A server that starts while the two wait connects them.
func TestARestartWhileAsteriskConnectsNobody(t *testing.T) {
	for _, number := range []string{"202", "112"} {
		t.Run(number, func(t *testing.T) {
			h := newRoutingHarnessWith(t, quickCommands)
			other := h.b1
			if number == "112" {
				other = h.carrierA
				other.SetNumber("112", fake.Behaviour{})
			}
			h.a1.Dial(number)
			h.settle()
			h.ast.Stall("add channel to bridge", 1000)
			other.Answer()
			h.advance(3 * time.Second)
			h.restart(func() { h.ast.Stall("add channel to bridge", -1000) })
			h.advance(5 * time.Second)
			if !h.a1.TalksTo(other) {
				t.Fatalf("they do not talk after the restart: %v", h.ast.Leftovers())
			}
			h.a1.HangUp()
			h.advance(2 * lateBridgeFor)
			h.assertClean()
		})
	}
}

// Asterisk does not answer the dial to the only line: the call waits and goes out
// once it answers, and a number outside is told apart from a line that failed
// (#3015).
func TestACallOverTheOnlyLineWaitsForAsterisk(t *testing.T) {
	for _, number := range []string{"04066969123", "112"} {
		t.Run(number, func(t *testing.T) {
			h := newRoutingHarnessWith(t, quickCommands, func(r *Routing) {
				delete(r.Trunks, "2")
				r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}
			})
			h.ast.Stall("originate", 1)
			h.ast.Stall("get application", 2)
			h.a1.Dial(number)
			h.advance(5 * time.Second)
			if !h.a1.TalksTo(h.carrierA) {
				t.Fatalf("the call did not go out: %v", h.ast.Leftovers())
			}
			if n := len(h.carrierA.Dials()); n != 1 {
				t.Errorf("the line was dialled %d times", n)
			}
			h.a1.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}
