package engine

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// callerAlone restarts the server while a1 waits without a line: the last server
// kept the call that way as it stopped, and line 1 answers from then on. between
// runs before the new server starts.
func callerAlone(t *testing.T, between func(h *routingHarness)) *routingHarness {
	t.Helper()
	h, _, _ := checkedHarness(t)
	h.stopEngine()
	h.cfg.CommandTimeout = 20 * time.Millisecond
	h.startEngine()
	onlyLines(h, "1")
	h.carrierA.SetNumber("112", rings)
	h.a1.Dial("112")
	h.settle()
	h.eng.Leaving()
	h.carrierA.Refuse(asterisk.CauseCongestion)
	h.settle()
	h.restart(func() {
		h.carrierA.SetNumber("112", answers)
		between(h)
	})
	return h
}

// connectedBefore leaves of an emergency call a caller who was connected, and nothing
// that is saved: no server takes such a call over.
func connectedBefore(t *testing.T, h *routingHarness) {
	t.Helper()
	putSnapshots(h, nil)
	if err := h.ast.Answer(t.Context(), dialler(h)); err != nil {
		t.Fatal(err)
	}
	for h.ast.Pending() > 0 {
		<-h.ast.Events()
	}
}

// The state of an emergency call was read as the server started, and Asterisk does
// not tell it again when the takeover is tried once more: what was read counts. The
// caller is not cut off, and the call keeps its other lines.
func TestAnEmergencyCallKeepsTheStateThatWasReadOnce(t *testing.T) {
	silentAfterwards := func(h *routingHarness) {
		h.ast.Stall("get global variable", forGood)
		h.advance(emergencyPairWait + stockAgain + time.Second)
		h.ast.Stall("get global variable", -forGood)
	}
	t.Run("a caller without a line", func(t *testing.T) {
		h := callerAlone(t, func(h *routingHarness) { h.ast.FailChannelReads(dialler(h), 3) })
		silentAfterwards(h)
		talksToTheLastDialled(t, h, h.carrierA)
	})
	t.Run("the next line", func(t *testing.T) {
		h := silentHarness(t, time.Hour)
		h.restart(func() { h.ast.FailChannelReads(dialler(h), 3) })
		silentAfterwards(h)
		h.carrierA.Refuse(asterisk.CauseCongestion)
		talksToTheLastDialled(t, h, h.carrierB)
	})
}

func talksToTheLastDialled(t *testing.T, h *routingHarness, line *fake.Phone) {
	t.Helper()
	h.advance(3 * time.Second)
	if !h.a1.TalksTo(line) {
		t.Fatalf("a1 has %d calls and does not talk to the line, dialled %q", h.a1.Calls(), lineDials(h))
	}
	endsWithTheCaller(t, h)
}

// Nobody could read the state of a caller without a line: they wait until Asterisk
// tells it, for only it says which lines are left to try. Once they hang up nothing
// about the call is kept.
func TestACallerWithoutALineWaitsForTheStateOfTheCall(t *testing.T) {
	for _, hangsUp := range []bool{false, true} {
		h := callerAlone(t, func(h *routingHarness) { h.ast.Stall("get global variable", forGood) })
		h.advance(4 * emergencyPairWait)
		if h.a1.Calls() != 1 {
			t.Fatal("the caller was cut off")
		}
		if hangsUp {
			h.a1.HangUp()
			h.advance(2 * emergencyPairWait)
			if n := len(h.eng.doubts) + len(h.eng.waits) + len(h.eng.heldChans); n != 0 {
				t.Errorf("the engine keeps %d things about a call that is over", n)
			}
		}
		h.ast.Stall("get global variable", -forGood)
		h.advance(2 * stockAgain)
		if !hangsUp {
			talksToTheLastDialled(t, h, h.carrierA)
		}
		h.assertClean()
	}
}

// The wait for the answers is over ten seconds after the start, also when the
// questions go out at other times since the connection was lost.
func TestTheWaitOfAnEmergencyCallInDoubtIsNoLonger(t *testing.T) {
	h := silentHarness(t, time.Hour, onlyLine1)
	h.restart(func() { h.ast.FailChannelReads(dialler(h), forGood) })
	h.advance(3 * time.Second)
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.carrierA.Answer()
	h.advance(emergencyPairWait - 3*time.Second - 100*time.Millisecond)
	if h.a1.TalksTo(h.carrierA) {
		t.Fatal("the call was taken over before the wait was over")
	}
	h.advance(200 * time.Millisecond)
	if !h.a1.TalksTo(h.carrierA) {
		t.Errorf("a1 does not talk to line 1 as the wait is over: %v", h.ast.Leftovers())
	}
	endsWithTheCaller(t, h)
}

// leavesAsAsked is an Asterisk that tells about a mark as the server is told to stop.
type leavesAsAsked struct {
	asterisk.Port
	leave atomic.Pointer[func()]
}

func (p *leavesAsAsked) Variable(ctx context.Context, id asterisk.ChannelID, name string) (string, error) {
	if leave := p.leave.Load(); leave != nil && name == EmergencyVar {
		(*leave)()
	}
	return p.Port.Variable(ctx, id, name)
}

// The server is told to stop while it asks about a caller nobody could take over: it
// does not end them any more, the next server looks for them itself.
func TestAServerThatStopsEndsNoCallerItAsksAbout(t *testing.T) {
	port := &leavesAsAsked{}
	h := callerAlone(t, func(h *routingHarness) {
		connectedBefore(t, h)
		port.Port, h.cfg.Asterisk = h.ast, port
	})
	h.advance(emergencyPairWait - time.Second)
	leave := h.eng.Leaving
	port.leave.Store(&leave)
	h.advance(emergencyPairWait)
	if h.a1.Calls() != 1 {
		t.Error("the caller was cut off while the server stops")
	}
}

// Another client takes the application and a call this server was about to clean up.
// The clean-up that is still to come leaves it alone, and ends only what nobody has.
func TestACleanUpFromBeforeTouchesNoCallOfAnotherClient(t *testing.T) {
	kept, dials := map[asterisk.ChannelID]string{}, ""
	for _, tc := range []struct {
		name  string
		start func(t *testing.T) *routingHarness
		takes bool // the other client has the call: it has a state again
		stays int
	}{
		{"a call no server knew", func(t *testing.T) *routingHarness {
			h := newRoutingHarness(t)
			h.b1.SetNumber("202", rings)
			h.a1.Dial("202")
			h.settle()
			kept = snapshots(h)
			h.restart(func() { putSnapshots(h, nil) })
			return h
		}, true, 1},
		{"an emergency caller without a line", func(t *testing.T) *routingHarness {
			return callerAlone(t, func(h *routingHarness) {
				kept = snapshots(h)
				connectedBefore(t, h)
			})
		}, true, 1},
		{"an emergency caller who hears the ringing tone", func(t *testing.T) *routingHarness {
			// Asterisk tells whose they are only when the other client is there
			h := callerAlone(t, func(h *routingHarness) {
				putSnapshots(h, nil)
				h.ast.FailVariableReads(dialler(h), forGood)
			})
			dials = lineDials(h)
			return h
		}, false, 0},
		{"an emergency caller nobody took", func(t *testing.T) *routingHarness {
			return callerAlone(t, func(h *routingHarness) { connectedBefore(t, h) })
		}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := tc.start(t)
			h.advance(time.Second)
			if tc.takes {
				putSnapshots(h, kept)
			}
			h.ast.Replace()
			h.ast.Reconnect()
			h.advance(time.Second)
			h.ast.FailVariableReads(dialler(h), 0)
			h.advance(3 * emergencyPairWait)
			if n := h.a1.Calls(); n != tc.stays {
				t.Errorf("a1 has %d calls, want %d: %v", n, tc.stays, h.ast.Leftovers())
			}
			if dials != "" {
				wantDials(t, h, dials) // the other client's call: nobody dials for it
				dials = ""
			}
		})
	}
}

// Two talk in an emergency call no server took. Their bridge stays while the clean-up
// leaves one of them alone: because Asterisk does not tell their marks at that moment,
// or because another client has the call.
func TestTheBridgeOfAnEmergencyTalkNoServerTookStays(t *testing.T) {
	for _, tc := range []struct {
		name  string
		marks func(t *testing.T, s *twoUsers, chans []asterisk.ChannelID)
		after time.Duration
		then  func(t *testing.T, s *twoUsers, chans []asterisk.ChannelID)
	}{
		{"untold marks", func(t *testing.T, s *twoUsers, chans []asterisk.ChannelID) {
			markAsEmergency(t, s, chans, "")
			for _, id := range chans {
				if err := s.ast.SetVariable(t.Context(), id, EmergencyVar, emergencyMark("c1", RoleCallee)); err != nil {
					t.Fatal(err)
				}
			}
		}, emergencyPairWait - time.Second, func(_ *testing.T, s *twoUsers, chans []asterisk.ChannelID) {
			for _, id := range chans {
				s.ast.FailVariableReads(id, 1)
			}
		}},
		{"another client's call", func(t *testing.T, s *twoUsers, chans []asterisk.ChannelID) {
			caller := slices.IndexFunc(chans, func(id asterisk.ChannelID) bool { return !strings.HasPrefix(string(id), "c1-") })
			markAsEmergency(t, s, chans, chans[caller])
		}, time.Second, func(t *testing.T, s *twoUsers, chans []asterisk.ChannelID) {
			for _, id := range chans {
				if err := s.ast.SetGlobalVariable(t.Context(), SnapshotVar(id), "its"); err != nil {
					t.Fatal(err)
				}
			}
			s.ast.Replace()
			s.ast.Reconnect()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var both []asterisk.ChannelID
			s := talkThenRestart(t, func(s *twoUsers, chans []asterisk.ChannelID) {
				both = chans
				tc.marks(t, s, chans)
			})
			s.advance(tc.after)
			tc.then(t, s, both)
			s.advance(3 * emergencyPairWait)
			if !s.a1.TalksTo(s.b1) || !s.b1.TalksTo(s.a1) {
				t.Errorf("the talk was cut: %v", s.ast.Leftovers())
			}
		})
	}
}

// Asterisk is slow to tell about a line a takeover could not read: it is asked beside
// the loop, and other calls do not wait.
func TestALineIsAskedAboutAgainBesideTheLoop(t *testing.T) {
	h := silentHarness(t, time.Hour, onlyLine1)
	port := &heldReads{}
	h.restart(func() {
		port.Port, h.cfg.Asterisk, h.cfg.CommandTimeout = h.ast, port, 3*time.Second
		h.ast.FailChannelReads(lineChannel(h, "1"), 1)
	})
	port.hold(1, false)
	h.clk.Advance(recheckEvery)
	port.waitAsked(t, 1)
	h.handled()
	port.goOn()
	h.settle()
	h.carrierA.Answer()
	h.settle()
	if !h.a1.TalksTo(h.carrierA) {
		t.Errorf("a1 does not talk to line 1: %v", h.ast.Leftovers())
	}
}

// Two commands in a row ran out while the engine looks for calls to take over: the
// rest of the look gets a brief time each until Asterisk answers one, for the loop
// serves no other call meanwhile.
func TestATakeoverWaitsBrieflyForAnAsteriskThatStandsStill(t *testing.T) {
	const timeout = 200 * time.Millisecond
	e := &Engine{runCtx: t.Context(), cfg: Config{CommandTimeout: timeout}, silences: new(int)}
	ask := func(answered bool) time.Duration {
		ctx, cancel := e.command()
		defer cancel()
		end, _ := ctx.Deadline()
		has := time.Until(end)
		if !answered {
			<-ctx.Done()
		}
		return has
	}
	ask(false)
	ask(false)
	if has := ask(true); has > timeout/2 {
		t.Errorf("after two that ran out the next one has %s", has)
	}
	if has := ask(true); has < timeout/2 {
		t.Errorf("after an answer the next one has %s", has)
	}
}

// Another client takes the application over, and the server is not connected again yet:
// its commands still reach Asterisk. The clean-up of a caller nobody could take over
// waits until it is, and then leaves a call of that client alone.
func TestACleanUpWaitsUntilTheServerIsConnectedAgain(t *testing.T) {
	for _, takes := range []bool{true, false} {
		kept := map[asterisk.ChannelID]string{}
		h := callerAlone(t, func(h *routingHarness) {
			kept = snapshots(h)
			connectedBefore(t, h)
		})
		h.advance(time.Second)
		if takes {
			putSnapshots(h, kept)
		}
		told := func(evs ...asterisk.Event) {
			if err := h.eng.Exec(t.Context(), func() {
				for _, ev := range evs {
					h.eng.handle(ev)
				}
			}); err != nil {
				t.Fatal(err)
			}
		}
		told(asterisk.ApplicationReplaced{}, asterisk.ConnectionLost{})
		h.advance(3 * emergencyPairWait)
		if h.a1.Calls() != 1 {
			t.Fatal("the caller was cut off while another client had the application")
		}
		told(asterisk.ConnectionRestored{})
		h.advance(emergencyPairWait)
		if stays := h.a1.Calls() == 1; stays != takes {
			t.Errorf("another client has the call: %v, it goes on: %v", takes, stays)
		}
	}
}

// Asterisk did not tell a line's channel for so long that the next line was dialled
// (rule 2). Once it does, that line is released when the caller talks on the other one,
// and also when the caller is gone.
func TestALineReadAfterTheNextOneWasDialledIsReleased(t *testing.T) {
	for _, hangsUp := range []bool{false, true} {
		h := newRoutingHarness(t)
		var first asterisk.ChannelID
		behindTheDial(t, h, func() {
			first = lineChannel(h, "2")
			h.ast.FailChannelReads(first, forGood)
		})
		h.advance(emergencyPairWait + recheckEvery + time.Second)
		if h.carrierB.Calls() != 2 {
			t.Fatalf("line 2 has %d calls after the wait, want the next dial beside the first", h.carrierB.Calls())
		}
		want := 1
		if hangsUp {
			h.a1.HangUp()
			want = 0
		} else {
			h.carrierB.AnswerNewest()
		}
		h.advance(time.Second)
		h.ast.FailChannelReads(first, 0)
		h.advance(2 * recheckEvery)
		if h.carrierB.Calls() != want || h.a1.TalksTo(h.carrierB) == hangsUp {
			t.Errorf("caller gone %v: line 2 has %d calls, talks %v", hangsUp, h.carrierB.Calls(), h.a1.TalksTo(h.carrierB))
		}
		endsWithTheCaller(t, h)
	}
}

// A call that goes on from its marks alone has two lines, and Asterisk told the mark of
// the second one later: that line rings on for the call, and its answer connects.
func TestALineWhoseMarkIsToldLateJoinsACallTakenOverFromItsMarks(t *testing.T) {
	for _, answered := range []bool{false, true} {
		h := silentHarness(t, time.Hour)
		h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
		h.restart(func() {
			putSnapshots(h, nil)
			strayLegOn(t, h, "2")
			h.ast.FailVariableReads("c1-9", forGood)
		})
		h.advance(emergencyPairWait + time.Second)
		if live := h.liveCalls(); len(live) != 1 || h.carrierA.Calls() != 1 || h.carrierB.Calls() != 1 {
			t.Fatalf("live calls %+v, line 1 has %d calls, line 2 %d", live, h.carrierA.Calls(), h.carrierB.Calls())
		}
		if answered {
			h.carrierB.Answer()
			h.settle()
		}
		h.ast.FailVariableReads("c1-9", 0)
		h.advance(2 * recheckEvery)
		if !answered {
			if h.carrierA.Calls() != 1 || h.carrierB.Calls() != 1 {
				t.Fatalf("line 1 has %d calls, line 2 %d, want both to ring on", h.carrierA.Calls(), h.carrierB.Calls())
			}
			h.carrierB.Answer()
			h.settle()
		}
		h.advance(time.Second)
		if !h.a1.TalksTo(h.carrierB) || h.carrierA.Calls() != 0 {
			t.Fatalf("a1 talks to line 2: %v, line 1 has %d calls: %v", h.a1.TalksTo(h.carrierB), h.carrierA.Calls(), h.ast.Leftovers())
		}
		endsWithTheCaller(t, h)
	}
}

// Another client had the application since the call's state was read. What it did with
// the call nobody knows, so only what Asterisk tells now counts: no line is dialled from
// the old state.
func TestAnOldStateOfAnEmergencyCallDoesNotOutliveAnotherClient(t *testing.T) {
	h := callerAlone(t, func(h *routingHarness) { h.ast.FailChannelReads(dialler(h), 3) })
	before := len(h.carrierA.Dials())
	h.advance(time.Second)
	h.ast.Replace()
	h.ast.Stall("get global variable", forGood)
	h.ast.Reconnect()
	h.advance(3 * emergencyPairWait)
	if n := len(h.carrierA.Dials()); n != before || h.a1.Calls() != 1 {
		t.Fatalf("line 1 was dialled %d times before Asterisk told the state, a1 has %d calls", n-before, h.a1.Calls())
	}
	h.ast.Stall("get global variable", -forGood)
	h.advance(2 * stockAgain)
	talksToTheLastDialled(t, h, h.carrierA)
}

// A call in doubt that cannot be taken over after all is ended after the wait, so the
// caller can dial again. That its state is still there does not make it the call of
// another client that had the application before.
func TestAnEmergencyCallNobodyCanTakeOverEndsAfterAnotherClient(t *testing.T) {
	h := callerAlone(t, func(h *routingHarness) {
		editSnapshots(t, h, func(m map[string]any) { m["legs"].([]any)[0].(map[string]any)["device"] = "gone" })
		h.ast.FailChannelReads(dialler(h), 3)
	})
	h.advance(time.Second)
	h.ast.Replace()
	h.ast.Reconnect()
	h.advance(3 * emergencyPairWait)
	if h.a1.Calls() != 0 {
		t.Errorf("the caller waits for nobody: %v", h.ast.Leftovers())
	}
}

// slowRouting is a database that takes a while.
type slowRouting struct {
	RoutingSource
	takes time.Duration
}

func (s slowRouting) Routing(ctx context.Context) (*Routing, error) {
	select {
	case <-time.After(s.takes):
		return s.RoutingSource.Routing(ctx)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// An Asterisk that stands still shortens the questions to it, not those to the database:
// without the route the call would have no line to try.
func TestAStillAsteriskDoesNotShortenTheLookForTheRoute(t *testing.T) {
	h := silentHarness(t, time.Hour)
	h.restart(func() {
		h.cfg.CommandTimeout, h.cfg.Routing = 2*time.Second, slowRouting{h.cfg.Routing, 150 * time.Millisecond}
	})
	var choices []TrunkChoice
	if err := h.eng.Exec(t.Context(), func() {
		silences := takeoverSilences
		h.eng.silences = &silences
		choices, _, _ = h.eng.emergencyChoicesAgain(h.eng.calls["c1"], nil, "112")
		h.eng.silences = nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(choices) != 2 {
		t.Errorf("the route has %d lines, want 2", len(choices))
	}
}
