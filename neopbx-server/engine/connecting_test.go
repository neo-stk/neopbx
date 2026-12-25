package engine

import (
	"context"
	"errors"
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
	if _, err := h.ast.Bridge(context.Background(), id); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("the late bridge %s stays: %v", id, h.ast.Leftovers())
	}
}

// The same for the bridges of a caller who waits, a conference, its recording and
// a Discord channel (#3026).
func TestALateBridgeOfAnotherKindDoesNotStay(t *testing.T) {
	// asked makes the engine ask for the bridge; Asterisk does not answer
	quick := func(h *harness, asked func()) {
		h.stopEngine()
		h.cfg.CommandTimeout = 50 * time.Millisecond
		h.startEngine()
		h.ast.Stall("create bridge", 1)
		asked()
		h.advance(5 * time.Second)
		if !h.ast.Did("stalled create bridge") {
			t.Fatal("no bridge was asked for")
		}
	}
	over := func(t *testing.T, h *harness) {
		h.advance(2 * lateBridgeFor)
		h.assertClean()
	}
	t.Run("waiting", func(t *testing.T) {
		h, carrier := waitingCall(t, 0)
		carrier.HangUp()
		h.advance(5 * time.Second)
		quick(h, func() { carrier.CallIn("+493023125005", asterisk.Party{Number: "+493023125100"}, nil) })
		lateBridgeComes(t, h, "c2-hold")
		over(t, h)
	})
	t.Run("conference", func(t *testing.T) {
		w := newConfWorld(t, openRoom(), [2]string{}, false)
		quick(w.harness, func() { w.a1.Dial("800") })
		w.a1.HangUp()
		w.settle()
		lateBridgeComes(t, w.harness, asterisk.BridgeID(fmt.Sprintf("conf-r1-%d", start.Unix()+1)))
		over(t, w.harness)
	})
	t.Run("recording of a conference", func(t *testing.T) {
		w := newConfWorld(t, openRoom(), [2]string{}, false)
		w.a1.Dial("800")
		w.settle()
		w.a1.HangUp()
		w.settle()
		w.stopEngine()
		w.cfg.CommandTimeout = 50 * time.Millisecond
		w.startEngine()
		w.a1.Dial("800")
		w.settle()
		w.ast.Stall("create bridge", 1)
		if err := w.eng.WithConference(t.Context(), "r1", func(l *LiveRoom, _ ConferenceCompanion) error { return l.RecordPeople("rec1", l.Calls()) }); err == nil {
			t.Fatal("the recording began without a bridge")
		}
		w.settle()
		lateBridgeComes(t, w.harness, "mix-rec1")
		w.a1.HangUp()
		over(t, w.harness)
	})
	t.Run("discord", func(t *testing.T) {
		ch := supportChannel()
		w := newDiscordWorld(t, ch)
		quick(w.harness, func() {
			w.a1.Dial("850")
			w.until("the room's bridge", func() bool { return w.ast.Did("stalled create bridge") })
		})
		w.until("the call to end", w.ended("c1"))
		lateBridgeComes(t, w.harness, asterisk.BridgeID("discord-"+ch.ID+"-1"))
		over(t, w.harness)
	})
}

// A call asks for its bridge again after Asterisk made the first one without
// saying so: "it exists" is the bridge it wanted.
func TestABridgeAsteriskMadeUnheardIsTheCalls(t *testing.T) {
	h := newRoutingHarnessWith(t, quickCommands)
	h.a1.Dial("202")
	h.settle()
	h.ast.LoseAnswers("create bridge", 1)
	var first, second error
	done := make(chan struct{})
	h.eng.post(func() {
		c := h.eng.calls["c1"]
		first, second = c.ensureBridge(), c.ensureBridge()
		close(done)
	})
	<-done
	if first == nil || second != nil {
		t.Errorf("the first request: %v, the second: %v", first, second)
	}
	h.b1.Answer()
	h.settle()
	if !h.a1.TalksTo(h.b1) {
		t.Errorf("they do not talk: %v", h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// While Asterisk connects the two, nobody sends the call elsewhere or answers it
// a second time.
func TestACallThatIsBeingConnectedIsNobodyElses(t *testing.T) {
	h := newRoutingHarnessWith(t, quickCommands)
	h.a1.Dial("202")
	h.settle()
	h.ast.Stall("add channel to bridge", 1000)
	h.b1.Answer()
	h.advance(2 * time.Second)
	if err := h.eng.Divert(t.Context(), "c1", "201", ""); !errors.Is(err, ErrNotWaiting) {
		t.Errorf("a divert: %v", err)
	}
	if _, err := h.eng.AnswerPending(t.Context(), AnswerPendingRequest{CallID: "c1", ExtensionID: "bob", DeviceID: "b1"}); !errors.Is(err, ErrCallNotRinging) {
		t.Errorf("a second answer: %v", err)
	}
	h.ast.Stall("add channel to bridge", -1000)
	h.advance(3 * time.Second)
	if !h.a1.TalksTo(h.b1) {
		t.Errorf("they do not talk: %v", h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// A caller on a number that listens for faxes turns out to be a fax machine while
// Asterisk connects them: whoever answered is let go.
func TestAFaxTakesACallThatIsBeingConnected(t *testing.T) {
	h := newFaxHarness(t, listenDID)
	h.restart(quickCommands)
	ch := h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	h.settle()
	h.ast.Stall("add channel to bridge", 1000)
	h.a1.Answer()
	h.advance(2 * time.Second)
	if h.a1.Calls() != 1 {
		t.Fatal("Alice's phone was hung up while Asterisk did not answer")
	}
	h.ast.FaxTone(ch)
	h.settle()
	if h.a1.Calls() != 0 {
		t.Errorf("Alice's phone stays in the fax's call: %v", h.ast.Leftovers())
	}
	h.ast.Stall("add channel to bridge", -1000)
	h.carrierA.HangUp()
	h.advance(2 * lateBridgeFor)
	h.assertClean()
}

// Both lines of an emergency call ring after a restart, one answers, and Asterisk
// does not say that the caller is in the bridge: the other line goes on ringing
// until they talk, for it may be the only one that works.
func TestTheOtherLineRingsUntilTheEmergencyCallIsConnected(t *testing.T) {
	h := newRoutingHarnessWith(t, quickCommands)
	behindTheDial(t, h, func() { strayLeg(t, h) })
	h.advance(time.Second)
	if h.carrierA.Calls() != 1 || h.carrierB.Calls() != 1 {
		t.Fatalf("line 1 has %d calls, line 2 %d", h.carrierA.Calls(), h.carrierB.Calls())
	}
	h.ast.Stall("add channel to bridge", 1000)
	h.carrierB.Answer()
	h.advance(5 * time.Second)
	if !h.carrierA.Ringing() || h.a1.Calls() != 1 {
		t.Errorf("line 1 rings: %v, the caller has %d calls, while nobody is connected", h.carrierA.Ringing(), h.a1.Calls())
	}
	h.ast.Stall("add channel to bridge", -1000)
	h.advance(3 * time.Second)
	if !h.a1.TalksTo(h.carrierB) || h.carrierA.Calls() != 0 {
		t.Errorf("the caller talks: %v, line 1 has %d calls", h.a1.TalksTo(h.carrierB), h.carrierA.Calls())
	}
	h.a1.HangUp()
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

// The only line's dial gets no answer, Asterisk answers a question, and the next
// dial gets none either: the call gives up. A dial holds up every other call for
// as long as it waits.
func TestASilentLineIsDialledOnceMore(t *testing.T) {
	for _, number := range []string{"04066969123", "112"} {
		h := newRoutingHarnessWith(t, quickCommands, func(r *Routing) {
			delete(r.Trunks, "2")
			r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}
		})
		h.ast.Stall("originate", 1000)
		h.a1.Dial(number)
		h.advance(2 * dialAgainFor)
		if n := h.ast.Count("stalled originate"); n != 2 {
			t.Errorf("%s: the line was dialled %d times, want 2", number, n)
		}
		if rec := h.call("c1"); !rec.Ended() || rec.Outcome != OutcomeTrunksFailed {
			t.Errorf("%s: record %+v", number, rec)
		}
		h.assertClean()
	}
}
