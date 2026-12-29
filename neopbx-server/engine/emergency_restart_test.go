package engine

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// refusesOnce has Asterisk refuse to put the first channel into a bridge: it has left
// the application, as its old hang-up is carried out.
type refusesOnce struct {
	*heldReads
	refused bool
}

func (p *refusesOnce) AddToBridge(ctx context.Context, bridge asterisk.BridgeID, id asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	if !p.refused {
		p.refused = true
		return &asterisk.Error{Op: "add channel to bridge", Kind: asterisk.ErrNotInApplication, Status: 422}
	}
	return p.heldReads.AddToBridge(ctx, bridge, id, opts)
}

// Two lines answer an emergency call while they are left, and Asterisk hangs the first
// up as the caller is connected to it. The other one takes the caller, and keeps them.
func TestTheLineThatTakesOverFromOneHungUpIsKept(t *testing.T) {
	for name, answersToo := range map[string]bool{"it answered too": true, "it answers later": false} {
		t.Run(name, func(t *testing.T) {
			h, _, port := ringsUntilTheEnd(t, 50*time.Millisecond, 3, true)
			h.stopEngine()
			h.cfg.Asterisk = &refusesOnce{heldReads: port}
			h.startEngine()
			h.ast.Disconnect()
			h.ast.Reconnect()
			h.settle()
			port.holdHangups(2, false)
			h.clk.Advance(time.Second)
			port.waitHangups(t, 2)
			first, other := h.carrierA, h.carrierB
			first.Answer()
			if answersToo {
				other.Answer()
			}
			h.settle()
			if !answersToo {
				if other.Calls() != 1 {
					t.Fatalf("the line that still rings was hung up: %v", h.ast.Leftovers())
				}
				other.Answer()
				h.settle()
			}
			h.advance(time.Second)
			if !h.a1.TalksTo(other) {
				t.Fatalf("the caller does not talk to the other line: %+v %v", h.call("c1"), h.ast.Leftovers())
			}
			h.overAndClean()
		})
	}
}

// Asterisk tells neither the state of an emergency call nor the mark of its line as the
// server starts, and the mark ten seconds later. The line has answered: the caller talks
// to it, although the state still cannot be read. So they do when Asterisk does not even
// tell what is there at that moment.
func TestALineWhoseMarkIsToldLateIsConnectedToAWaitingCaller(t *testing.T) {
	for name, silent := range map[string]bool{"at once": false, "Asterisk is silent then": true} {
		t.Run(name, func(t *testing.T) {
			h := silentHarness(t, time.Hour, onlyLine1)
			line := lineChannel(h, "1")
			port := &silentAtDial{dialsLost: dialsLost{Port: h.ast, lost: map[string]int{}}}
			h.cfg.Asterisk = port
			h.restart(func() {
				h.ast.Stall("get global variable", forGood)
				h.ast.FailVariableReads(line, forGood)
			})
			h.carrierA.Answer()
			h.advance(emergencyPairWait - time.Second)
			h.ast.FailVariableReads(line, 0)
			port.silent.Store(silent)
			h.advance(1500 * time.Millisecond)
			port.silent.Store(false)
			h.advance(stockAgain)
			if !h.a1.TalksTo(h.carrierA) {
				t.Fatalf("the caller waits in silence: %v", h.ast.Leftovers())
			}
			h.ast.Stall("get global variable", -forGood)
			endsWithTheCaller(t, h)
		})
	}
}

// leftAsItAnswers is an emergency call whose line 1 is left at its ring time for line 2,
// at the moment Asterisk has the hang-up of line 1 and does not answer it.
func leftAsItAnswers(t *testing.T) (*routingHarness, asterisk.ChannelID) {
	t.Helper()
	h, _, port := ringsUntilTheEnd(t, 50*time.Millisecond, 2, false)
	line := lineChannel(h, "1")
	port.holdHangups(1, false)
	h.clk.Advance(time.Second)
	port.waitHangups(t, 1)
	return h, line
}

// hangsUpLate is the old hang-up of a line, which Asterisk carries out after all.
func hangsUpLate(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
	t.Helper()
	if err := h.ast.Hangup(context.Background(), line, asterisk.CauseNoAnswer); err != nil {
		t.Fatal(err)
	}
}

// setHangupAt changes the time of a hang-up that is out in the saved state.
func setHangupAt(t *testing.T, h *routingHarness, set func(leg map[string]any)) {
	t.Helper()
	editSnapshots(t, h, func(m map[string]any) {
		for _, l := range m["legs"].([]any) {
			if leg := l.(map[string]any); leg["hangup_at"] != nil {
				set(leg)
			}
		}
	})
}

func wantTalk(t *testing.T, h *routingHarness, line *fake.Phone, when string) {
	t.Helper()
	if !h.a1.TalksTo(line) {
		t.Fatalf("a1 does not talk to %s %s, dialled %q: %v", line.Endpoint(), when, lineDials(h), h.ast.Leftovers())
	}
}

// A line answers after its hang-up went out, and the server restarts. When Asterisk
// carries that hang-up out, the call goes on with the next line as without the restart.
func TestAHangupFromBeforeARestartDoesNotEndTheCall(t *testing.T) {
	for name, restarts := range map[string]func(t *testing.T, h *routingHarness, line asterisk.ChannelID){
		"while they talk": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			wantTalk(t, h, h.carrierA, "before the restart")
			h.restart(nil)
			wantTalk(t, h, h.carrierA, "after the restart")
			hangsUpLate(t, h, line)
		},
		"twice while they talk": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			h.restart(nil)
			h.advance(recheckEvery)
			h.restart(nil)
			wantTalk(t, h, h.carrierA, "after the restarts")
			hangsUpLate(t, h, line)
		},
		"while they talk, and the end is not told": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			h.restart(nil)
			h.ast.HoldEvents(line)
			hangsUpLate(t, h, line)
			h.advance(recheckEvery + whyWaits)
		},
		"while they talk, and it is carried out meanwhile": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			h.restart(func() { hangsUpLate(t, h, line) })
		},
		"while they talk, it is carried out meanwhile, and Asterisk does not tell about their bridge": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			h.restart(func() {
				hangsUpLate(t, h, line)
				h.ast.Stall("get bridge", forGood)
			})
			h.advance(emergencyPairWait + time.Second)
			h.ast.Stall("get bridge", -forGood)
		},
		"while they talk, and Asterisk does not tell about their bridge": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			h.restart(func() { h.ast.Stall("get bridge", forGood) })
			h.advance(emergencyPairWait + time.Second)
			h.ast.Stall("get bridge", -forGood)
			wantTalk(t, h, h.carrierA, "after the wait")
			hangsUpLate(t, h, line)
		},
		"early in the downtime, and Asterisk tells the state late": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			h.restart(func() {
				h.clk.Advance(2 * time.Second)
				hangsUpLate(t, h, line)
				h.ast.Stall("get global variable", forGood)
			})
			h.advance(hangupReadFor + 5*time.Second)
			h.ast.Stall("get global variable", -forGood)
			h.advance(2 * stockAgain)
		},
		"as an Asterisk goes on that stood still over the start": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			h.restart(func() { h.ast.Stall("get application", forGood) })
			h.advance(hangupReadFor + 5*time.Second)
			hangsUpLate(t, h, line)
			h.ast.Stall("get application", -forGood)
			h.advance(2 * stockAgain)
		},
		"soon after a start that came late": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			h.restart(func() { h.clk.Advance(hangupReadFor + time.Second) })
			wantTalk(t, h, h.carrierA, "after the restart")
			h.advance(hangupWatchFor - time.Second)
			hangsUpLate(t, h, line)
		},
		"in the downtime, and the clock steps back": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			h.restart(func() {
				setHangupAt(t, h, func(leg map[string]any) { leg["hangup_at"] = h.clk.Now().Add(2 * time.Second) })
				hangsUpLate(t, h, line)
			})
		},
		"after an Asterisk that stood still": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.carrierA.Answer()
			h.settle()
			h.restart(nil)
			h.ast.Stall("get channel", forGood)
			h.advance(hangupReadFor + 10*time.Second)
			h.ast.Stall("get channel", -forGood)
			h.advance(hangupReadFor / 2)
			hangsUpLate(t, h, line)
		},
		"while they are connected": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.ast.Stall("create bridge", 2)
			h.carrierA.Answer()
			h.settle()
			if h.a1.TalksTo(h.carrierA) {
				t.Fatal("they are connected already")
			}
			h.restart(nil)
			wantTalk(t, h, h.carrierA, "after the restart")
			hangsUpLate(t, h, line)
		},
		"before the answer": func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.settle()
			h.restart(func() { h.carrierA.Answer() })
			wantTalk(t, h, h.carrierA, "after the restart")
			hangsUpLate(t, h, line)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, line := leftAsItAnswers(t)
			restarts(t, h, line)
			h.settle()
			h.advance(time.Second)
			if wantDials(t, h, "1 2"); h.a1.Calls() != 1 {
				t.Fatalf("the caller was cut off: %+v", h.call("c1"))
			}
			h.carrierB.Answer()
			h.settle()
			wantTalk(t, h, h.carrierB, "after the hang-up")
			h.a1.HangUp()
			h.settle()
			if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCaller || rec.TrunkID != "2" {
				t.Errorf("record %+v", rec)
			}
			h.advance(emergencyPairWait + recheckEvery)
			h.assertClean()
		})
	}
}

// So it does for the only line, which took too long over the caller's location: it is
// dialled again without that.
func TestAHangupFromBeforeARestartBringsTheOnlyLineBack(t *testing.T) {
	for name, meanwhile := range map[string]bool{"after the restart": false, "while no server runs": true} {
		t.Run(name, func(t *testing.T) {
			h, loc, _ := answeredAsItIsLeft(t, nil)
			wantTalk(t, h, loc, "before the restart")
			onlyLineOne(h)
			if meanwhile {
				h.restart(func() { carriedOut(t, h) })
			} else {
				h.restart(nil)
				wantTalk(t, h, loc, "after the restart")
				carriedOut(t, h)
			}
			h.advance(5 * time.Second)
			wantDials(t, h, "1-loc 1")
			wantTalk(t, h, h.carrierA, "after the hang-up")
			h.overAndClean()
		})
	}
}

// The only line answers while its hang-up is out, and the server restarts before the two
// are connected: the next one still knows which line it was.
func TestTheLineIsKnownWhenItAnsweredAsItWasLeft(t *testing.T) {
	h, loc, port := hookedLocationHarness(t)
	onlyLineOne(h)
	h.stopEngine()
	h.cfg.CommandTimeout = 2 * readsOn
	h.startEngine()
	port.silent = true
	loc.SetNumber("112", fake.Behaviour{RespondAfter: locationSilence - 100*time.Millisecond, AnswerAfter: time.Hour})
	port.set(&port.hangup, func(ctx context.Context) error {
		port.set(&port.hangup, nil)
		loc.Answer()
		h.ast.ReleaseEvents("c1-1")
		<-ctx.Done()
		return errNoAnswer
	})
	h.a1.Dial("112")
	h.settle()
	h.ast.HoldEvents("c1-1")
	h.ast.Stall("create bridge", 2)
	h.clk.Advance(locationSilence)
	h.settle()
	if h.a1.TalksTo(loc) {
		t.Fatal("they are connected already")
	}
	h.restart(nil)
	wantTalk(t, h, loc, "after the restart")
	carriedOut(t, h)
	h.advance(5 * time.Second)
	wantDials(t, h, "1-loc 1")
	wantTalk(t, h, h.carrierA, "after the hang-up")
	h.overAndClean()
}

// Asterisk stands still as the line is left and does not take the call's state either.
// The state is there again while it is slow to connect the two, for a server that
// starts then.
func TestTheStateOfACallIsKeptWhileItIsConnected(t *testing.T) {
	h, _, port := ringsUntilTheEnd(t, 50*time.Millisecond, 2, false)
	h.ast.Stall("set global variable", 4) // as the line is left, and as it answers
	h.ast.Stall("create bridge", 6)
	port.holdHangups(1, false)
	h.clk.Advance(time.Second)
	port.waitHangups(t, 1)
	h.carrierA.Answer()
	h.settle()
	for range 2 {
		h.clk.Advance(dialAgainWait)
		h.settle()
	}
	if h.a1.TalksTo(h.carrierA) {
		t.Fatal("they are connected already")
	}
	savedWith(t, h, `"hangup_at":`)
	h.advance(5 * time.Second)
	wantTalk(t, h, h.carrierA, "once Asterisk goes on")
	h.overAndClean()
}

// Two lines were left at once, and the one that is not the dial's hop answers. After a
// restart and the hang-up the call goes on with the third line, and comes back to the
// others.
func TestAHangupFromBeforeARestartOfOneOfTwoLines(t *testing.T) {
	h, third, port := ringsUntilTheEnd(t, 50*time.Millisecond, 3, true)
	port.holdHangups(2, false)
	h.clk.Advance(time.Second)
	port.waitHangups(t, 2)
	line := lineChannel(h, "1")
	h.carrierA.Answer()
	h.settle()
	wantTalk(t, h, h.carrierA, "before the restart")
	h.restart(nil)
	wantTalk(t, h, h.carrierA, "after the restart")
	hangsUpLate(t, h, line)
	h.settle()
	wantDials(t, h, "1 2 3")
	h.advance(DefaultEmergencyRing + time.Second)
	if third.Calls() != 0 || h.carrierA.Calls()+h.carrierB.Calls() != 1 {
		t.Fatalf("the call does not come back to a line that was left, dialled %q", lineDials(h))
	}
	h.overAndClean()
}

// Any other end of the talk ends the call after a restart too: a party hangs up, or
// Asterisk does once the hang-up is known to be lost, which a later restart keeps.
func TestATalkOnALineThatWasLeftEndsAsAlwaysAfterARestart(t *testing.T) {
	for name, c := range map[string]struct {
		end func(t *testing.T, h *routingHarness, line asterisk.ChannelID)
		by  EndedBy
	}{
		"the other side": {func(_ *testing.T, h *routingHarness, _ asterisk.ChannelID) { h.carrierA.HangUp() }, EndedByCallee},
		"the caller":     {func(_ *testing.T, h *routingHarness, _ asterisk.ChannelID) { h.a1.HangUp() }, EndedByCaller},
		"later": {func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.advance(hangupReadFor + recheckEvery)
			h.restart(nil)
			hangsUpLate(t, h, line)
		}, EndedByCallee},
	} {
		t.Run(name, func(t *testing.T) {
			h, line := leftAsItAnswers(t)
			h.carrierA.Answer()
			h.settle()
			h.restart(nil)
			wantTalk(t, h, h.carrierA, "after the restart")
			c.end(t, h, line)
			h.settle()
			wantDials(t, h, "1")
			if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.EndedBy != c.by {
				t.Errorf("record %+v", rec)
			}
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// A call goes on from its marks alone, and Asterisk did not tell on which line it is
// before the answer: it counts there as soon as Asterisk does.
func TestALineToldAfterTheAnswerCountsTheCall(t *testing.T) {
	h := silentHarness(t, time.Hour, onlyLine1)
	line := lineChannel(h, "1")
	h.restart(func() {
		putSnapshots(h, nil)
		h.ast.FailChannelReads(line, forGood)
	})
	h.advance(time.Second)
	h.carrierA.Answer()
	h.advance(emergencyPairWait)
	wantTalk(t, h, h.carrierA, "after the wait")
	h.ast.FailChannelReads(line, 0)
	h.advance(recheckEvery)
	if states, err := h.eng.TrunkStates(t.Context()); err != nil || states["1"].Calls != 1 {
		t.Errorf("line 1 counts %d calls, want the one that talks on it: %v", states["1"].Calls, err)
	}
	if rec := h.liveCalls(); len(rec) != 1 || rec[0].TrunkID != "1" {
		t.Errorf("the call does not name its line: %+v", rec)
	}
	h.restart(nil)
	if states, err := h.eng.TrunkStates(t.Context()); err != nil || states["1"].Calls != 1 {
		t.Errorf("line 1 counts %d calls after another restart, want 1: %v", states["1"].Calls, err)
	}
	endsWithTheCaller(t, h)
}

// cutsAsAsked is an Asterisk where something happens to a line just as the server asks
// about its bridge or its channel.
type cutsAsAsked struct {
	asterisk.Port
	bridge, channel func()
}

func (p *cutsAsAsked) Bridge(ctx context.Context, id asterisk.BridgeID) (asterisk.Bridge, error) {
	if f := p.bridge; f != nil {
		p.bridge = nil
		f()
	}
	return p.Port.Bridge(ctx, id)
}

func (p *cutsAsAsked) Channel(ctx context.Context, id asterisk.ChannelID) (asterisk.Channel, error) {
	if f := p.channel; f != nil && id == "c1-1" {
		p.channel = nil
		f()
	}
	return p.Port.Channel(ctx, id)
}

// Asterisk carries the old hang-up out while the next server takes the call over: the
// line is there as it asks what is, and not any more as it asks about the call. So it goes on after any time away.
func TestAHangupFromBeforeARestartIsCarriedOutDuringTheTakeover(t *testing.T) {
	for name, set := range map[string]func(t *testing.T, h *routingHarness, port *cutsAsAsked, line asterisk.ChannelID){
		"before the bridge is read": func(t *testing.T, h *routingHarness, p *cutsAsAsked, line asterisk.ChannelID) {
			p.bridge = func() { hangsUpLate(t, h, line) }
		},
		"before the channel is read": func(t *testing.T, h *routingHarness, p *cutsAsAsked, line asterisk.ChannelID) {
			p.channel = func() { hangsUpLate(t, h, line) }
		},
		"it has only left the bridge": func(t *testing.T, h *routingHarness, p *cutsAsAsked, line asterisk.ChannelID) {
			p.bridge = func() {
				if err := h.ast.RemoveFromBridge(context.Background(), "c1", line); err != nil {
					t.Error(err)
				}
			}
		},
	} {
		for _, away := range []time.Duration{0, hangupReadFor} {
			t.Run(name+", away for "+away.String(), func(t *testing.T) {
				h, line := leftAsItAnswers(t)
				h.carrierA.Answer()
				h.settle()
				wantTalk(t, h, h.carrierA, "before the restart")
				h.restart(func() {
					h.clk.Advance(away)
					port := &cutsAsAsked{Port: h.ast}
					h.cfg.Asterisk = port
					set(t, h, port, line)
				})
				if wantDials(t, h, "1 2"); h.carrierA.Calls() != 0 || h.a1.Calls() != 1 {
					t.Fatalf("line 1 has %d calls, the caller %d: %v", h.carrierA.Calls(), h.a1.Calls(), h.ast.Leftovers())
				}
				h.carrierB.Answer()
				h.settle()
				wantTalk(t, h, h.carrierB, "after the hang-up")
				h.advance(emergencyPairWait + time.Second)
				wantTalk(t, h, h.carrierB, "after the clean-up")
				h.overAndClean()
			})
		}
	}
}

// The line that goes had the call at its second server: the call goes on with the next
// line, and comes back to that server.
func TestAHangupFromBeforeARestartAtALinesSecondServer(t *testing.T) {
	h, _, port := ringsUntilTheEnd(t, 50*time.Millisecond, 2, false)
	h.a1.HangUp()
	h.settle()
	line := h.r.Trunks["1"]
	line.Second = true
	h.r.Trunks["1"] = line
	h.carrierA.SetNumber("112", refuses)
	second := h.ast.AddPhone("trk-1"+SecondServerSuffix, asterisk.Party{}, rings)
	h.a1.Dial("112")
	h.settle()
	h.advance(DefaultEmergencyRing - time.Second)
	id := lineChannel(h, "1")
	port.holdHangups(1, false)
	h.clk.Advance(time.Second)
	port.waitHangups(t, 1)
	second.Answer()
	h.settle()
	wantTalk(t, h, second, "before the restart")
	h.restart(nil)
	wantTalk(t, h, second, "after the restart")
	hangsUpLate(t, h, id)
	h.settle()
	wantDials(t, h, "1 1 1-2 2")
	h.carrierB.Refuse(asterisk.CauseCongestion)
	h.settle()
	wantDials(t, h, "1 1 1-2 2 1-2")
	second.Answer()
	h.settle()
	wantTalk(t, h, second, "once more")
	h.overAndClean()
}

// Asterisk may carry the hang-up out for half a minute from when it went out, however
// often the server restarts. A line that goes later was hung up by the other side, or
// for good: the call ends, and nobody is dialled. So it does when the saved time is of
// no use.
func TestAHangupFromBeforeARestartCountsForHalfAMinute(t *testing.T) {
	for name, goes := range map[string]func(t *testing.T, h *routingHarness){
		"the server was away for long": func(_ *testing.T, h *routingHarness) {
			h.restart(func() {
				h.clk.Advance(hangupReadFor)
				h.carrierA.HangUp()
			})
		},
		"it restarted again and again": func(t *testing.T, h *routingHarness) {
			for range 4 {
				h.advance(hangupReadFor - 2*recheckEvery)
				h.restart(nil)
			}
			wantTalk(t, h, h.carrierA, "after the restarts")
			h.restart(func() { h.carrierA.HangUp() })
		},
		"the server was away for long, and has watched the line since": func(t *testing.T, h *routingHarness) {
			h.restart(func() { h.clk.Advance(hangupReadFor) })
			wantTalk(t, h, h.carrierA, "after the restart")
			h.advance(hangupWatchFor + recheckEvery)
			hangsUpLate(t, h, lineChannel(h, "1"))
		},
		"the time is still to come": func(t *testing.T, h *routingHarness) {
			h.restart(func() {
				setHangupAt(t, h, func(leg map[string]any) { leg["hangup_at"] = h.clk.Now().Add(24 * time.Hour) })
				h.carrierA.HangUp()
			})
		},
		"the time is still to come, and the line goes later": func(t *testing.T, h *routingHarness) {
			h.restart(func() {
				setHangupAt(t, h, func(leg map[string]any) { leg["hangup_at"] = h.clk.Now().Add(24 * time.Hour) })
			})
			h.advance(hangupReadFor + recheckEvery)
			hangsUpLate(t, h, lineChannel(h, "1"))
		},
		"there is no time": func(t *testing.T, h *routingHarness) {
			h.restart(func() {
				setHangupAt(t, h, func(leg map[string]any) { delete(leg, "hangup_at") })
				h.carrierA.HangUp()
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := leftAsItAnswers(t)
			h.carrierA.Answer()
			h.settle()
			savedWith(t, h, `"hangup_at":`)
			goes(t, h)
			h.advance(emergencyPairWait + recheckEvery)
			if wantDials(t, h, "1"); h.a1.Calls() != 0 {
				t.Errorf("the call did not end: %v", h.ast.Leftovers())
			}
			h.assertClean()
		})
	}
}

// The state says that the hang-up of a line is out before Asterisk answered it: the
// server may stop at any moment.
func TestTheStateNamesAHangupThatIsOut(t *testing.T) {
	t.Run("at the ring time", func(t *testing.T) {
		h, _, port := ringsUntilTheEnd(t, time.Minute, 2, false)
		port.holdHangups(1, false)
		h.clk.Advance(time.Second)
		port.waitHangups(t, 1)
		savedWith(t, h, `"hangup_at":`)
		port.hangUp()
		h.settle()
		h.overAndClean()
	})
	t.Run("for the location", func(t *testing.T) {
		h, _, port := hookedLocationHarness(t)
		onlyLineOne(h)
		h.stopEngine()
		h.cfg.CommandTimeout = time.Minute
		h.startEngine()
		port.silent = true
		h.ast.Phone("trk-1"+LocationSuffix).SetNumber("112", fake.Behaviour{RespondAfter: time.Minute, AnswerAfter: time.Hour})
		out, release := make(chan struct{}), make(chan struct{})
		port.set(&port.hangup, func(context.Context) error {
			port.set(&port.hangup, nil)
			close(out)
			<-release
			return nil
		})
		h.a1.Dial("112")
		h.settle()
		h.clk.Advance(locationSilence)
		reached(t, "to hang the line up", out)
		savedWith(t, h, `"hangup_at":`)
		close(release)
		h.settle()
		h.overAndClean()
	})
}

// losesHangup is an Asterisk that gives no answer to the first hang-up, once told to.
type losesHangup struct {
	*heldReads
	once      sync.Once
	out, lost chan struct{}
}

func (p *losesHangup) Hangup(ctx context.Context, id asterisk.ChannelID, cause asterisk.Cause) error {
	first := false
	p.once.Do(func() { first = true })
	if !first {
		return p.heldReads.Hangup(ctx, id, cause)
	}
	close(p.out)
	<-p.lost
	return errNoAnswer
}

// While the server waits for the answer to the hang-up Asterisk stands still: the half
// minute counts from the end of that.
func TestTheTimeOfAHangupCountsFromWhenItGotNoAnswer(t *testing.T) {
	h, _, port := ringsUntilTheEnd(t, time.Minute, 2, false)
	h.stopEngine()
	loses := &losesHangup{heldReads: port, out: make(chan struct{}), lost: make(chan struct{})}
	h.cfg.Asterisk = loses
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	line := lineChannel(h, "1")
	h.clk.Advance(time.Second)
	reached(t, "to hang the line up", loses.out)
	h.clk.Advance(20 * time.Second)
	h.handled()
	close(loses.lost)
	h.carrierA.Answer()
	h.settle()
	wantTalk(t, h, h.carrierA, "before the restart")
	h.restart(func() {
		h.clk.Advance(15 * time.Second)
		hangsUpLate(t, h, line)
	})
	wantDials(t, h, "1 2")
	h.overAndClean()
}

// Asterisk tells about the channels of an emergency call as the server starts, and not
// the call's state, so the caller is taken over with the line alone. Nobody knows then
// whether a hang-up of it is out: when it goes for one, the call goes on with the next
// line, and once Asterisk has told the state for long enough its end ends the call.
func TestALineGoesOfACallWhoseStateWasNotTold(t *testing.T) {
	for name, tc := range map[string]struct {
		goes  func(t *testing.T, h *routingHarness, line asterisk.ChannelID)
		dials string
	}{
		"while it is not told": {func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			hangsUpLate(t, h, line)
			h.ast.Stall("get global variable", -forGood)
		}, "1 2"},
		"just after it is told": {func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.ast.Stall("get global variable", -forGood)
			h.advance(2 * time.Second)
			hangsUpLate(t, h, line)
		}, "1 2"},
		"long after it is told": {func(t *testing.T, h *routingHarness, line asterisk.ChannelID) {
			h.ast.Stall("get global variable", -forGood)
			h.advance(hangupReadFor + 2*recheckEvery)
			hangsUpLate(t, h, line)
		}, "1"},
		"and the other side hung up": {func(_ *testing.T, h *routingHarness, _ asterisk.ChannelID) {
			h.carrierA.HangUp()
			h.ast.Stall("get global variable", -forGood)
		}, "1"},
	} {
		t.Run(name, func(t *testing.T) {
			h, line := leftAsItAnswers(t)
			h.carrierA.Answer()
			h.settle()
			h.restart(func() { h.ast.Stall("get global variable", forGood) })
			h.advance(hangupReadFor + 5*time.Second)
			wantTalk(t, h, h.carrierA, "while the state is not told")
			tc.goes(t, h, line)
			h.settle()
			if wantDials(t, h, tc.dials); tc.dials == "1" {
				if h.a1.Calls() != 0 {
					t.Errorf("the call did not end: %v", h.ast.Leftovers())
				}
				h.advance(time.Minute)
				h.assertClean()
				return
			}
			h.carrierB.Answer()
			h.settle()
			wantTalk(t, h, h.carrierB, "after the hang-up")
			h.overAndClean()
		})
	}
}

// So does one whose line only rings, and fails.
func TestALineFailsOfACallWhoseStateWasNotTold(t *testing.T) {
	for _, only := range []bool{false, true} {
		h := silentHarness(t, time.Hour)
		if only {
			onlyLines(h, "1")
		}
		h.restart(func() { h.ast.Stall("get global variable", forGood) })
		h.advance(emergencyPairWait + time.Second)
		h.ast.Stall("get global variable", -forGood)
		h.carrierA.SetNumber("112", answers)
		h.carrierA.Refuse(asterisk.CauseCongestion)
		h.advance(2 * time.Second)
		next := h.carrierB
		if only {
			next = h.carrierA
		}
		wantTalk(t, h, next, "after its line failed")
		h.overAndClean()
	}
}

// Nobody told the state of a call that talks, and the server restarts once more: the
// line that is gone then was hung up by the other side for all anybody knows, and the
// caller is not put through again.
func TestALineOfAnUntoldCallThatIsGoneAfterAnotherRestart(t *testing.T) {
	h := silentHarness(t, time.Second)
	wantTalk(t, h, h.carrierA, "before the restarts")
	h.restart(func() { h.ast.Stall("get global variable", forGood) })
	h.advance(5 * time.Second)
	wantTalk(t, h, h.carrierA, "while the state is not told")
	h.restart(func() { h.carrierA.HangUp() })
	h.advance(time.Minute)
	h.ast.Stall("get global variable", -forGood)
	h.advance(emergencyPairWait + 2*stockAgain)
	if wantDials(t, h, "1"); h.a1.Calls() != 0 {
		t.Errorf("the call did not end: %v", h.ast.Leftovers())
	}
	h.assertClean()
}

// The line of a call goes in the instant in which the caller is connected to it. Its
// events say why, a moment later: for the old hang-up the call goes on, and when the
// other side hung up it ends as answered.
func TestWhyALineGoesAsItIsConnected(t *testing.T) {
	for _, untold := range []bool{false, true} {
		for _, hungUp := range []bool{false, true} {
			t.Run(fmt.Sprintf("untold %v, the other side hung up %v", untold, hungUp), func(t *testing.T) {
				h, line := leftAsItAnswers(t)
				savedWith(t, h, `"hangup_at":`)
				port := &goesAsItEnters{Port: h.ast}
				h.restart(func() {
					h.cfg.Asterisk = port
					if untold {
						h.ast.Stall("get global variable", forGood)
					}
					h.carrierA.Answer()
					goes := func() { hangsUpLate(t, h, line) }
					if hungUp {
						goes = func() { h.carrierA.HangUp() }
					}
					port.goes = func() { h.ast.HoldEvents(line); goes() }
				})
				h.advance(whyWaits / 2)
				wantDials(t, h, "1")
				h.ast.ReleaseEvents(line)
				h.settle()
				if untold {
					h.ast.Stall("get global variable", -forGood)
				}
				if hungUp {
					if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCallee || h.a1.Calls() != 0 {
						t.Errorf("record %+v", rec)
					}
				}
				h.advance(2 * whyWaits)
				if hungUp {
					wantDials(t, h, "1")
				} else {
					wantDials(t, h, "1 2")
				}
				h.overAndClean()
			})
		}
	}
}

// goesAsItEnters is an Asterisk whose line goes as it is put into the bridge.
type goesAsItEnters struct {
	asterisk.Port
	goes func()
}

func (p *goesAsItEnters) AddToBridge(ctx context.Context, bridge asterisk.BridgeID, id asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	if f := p.goes; f != nil && id == "c1-1" {
		p.goes = nil
		f()
	}
	return p.Port.AddToBridge(ctx, bridge, id, opts)
}
