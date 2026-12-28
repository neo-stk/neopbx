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
		putSnapshots(h, nil)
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
	kept := map[asterisk.ChannelID]string{}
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
				putSnapshots(h, nil)
			})
		}, true, 1},
		{"an emergency caller nobody took", func(t *testing.T) *routingHarness {
			return callerAlone(t, func(h *routingHarness) { putSnapshots(h, nil) })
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
			h.advance(3 * emergencyPairWait)
			if n := h.a1.Calls(); n != tc.stays {
				t.Errorf("a1 has %d calls, want %d: %v", n, tc.stays, h.ast.Leftovers())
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
