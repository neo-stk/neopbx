package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

func TestConnectionLostAndRestoredWhileTalking(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(time.Second)
	s.ast.Disconnect()
	s.advance(10 * time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("the call stopped talking while the connection was down")
	}
	s.ast.Reconnect()
	s.settle()
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("the call stopped talking after the reconnect")
	}
	s.advance(5 * time.Second)
	s.a1.HangUp()
	s.settle()
	rec := s.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.TalkDuration() != 15*time.Second {
		t.Errorf("record %+v", rec)
	}
	types := s.sink.Types("")
	if !slices.Contains(types, LiveAsteriskLost) || !slices.Contains(types, LiveAsteriskRestored) {
		t.Errorf("sink did not hear about the connection: %v", types)
	}
	s.assertClean()
}

func TestCalleeHangsUpWhileTheConnectionIsDown(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(time.Second)
	s.ast.Disconnect()
	s.advance(3 * time.Second)
	s.b1.HangUp() // the events of this hangup are lost
	s.settle()
	if s.a1.Calls() != 1 {
		t.Fatal("the engine acted although the connection was down")
	}
	s.ast.Reconnect()
	s.settle()
	if s.a1.Calls() != 0 {
		t.Fatal("caller still has the call after the reconnect showed the callee is gone")
	}
	rec := s.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCallee {
		t.Errorf("record %+v", rec)
	}
	s.assertClean()
}

func TestRingTimeoutWhileTheConnectionIsDownFinishesAfterTheReconnect(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	s.ast.Disconnect()
	s.advance(30 * time.Second)
	if rec := s.call("c1"); rec.Outcome != OutcomeNoAnswer {
		t.Fatalf("outcome %s, want no_answer", rec.Outcome)
	}
	if !s.b1.Ringing() {
		t.Fatal("hang-ups cannot reach Asterisk while it is gone; b1 should still ring")
	}
	s.ast.Reconnect()
	s.settle()
	if s.b1.Ringing() || s.b2.Ringing() || s.a1.Calls() != 0 {
		t.Fatal("clean-up did not run after the reconnect")
	}
	s.assertClean()
}

func TestCallAnsweredWhileTheConnectionIsDownIsConnectedAfterTheReconnect(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.a1.Dial("202")
	s.settle()
	s.ast.Disconnect()
	s.advance(2 * time.Second)
	s.b2.Answer() // the answer events are lost
	s.ast.Reconnect()
	s.settle()
	if !s.a1.TalksTo(s.b2) {
		t.Fatal("caller does not talk to b2 after the reconnect")
	}
	if s.b1.Ringing() {
		t.Fatal("b1 still rings")
	}
	s.a1.HangUp()
	s.settle()
	if rec := s.call("c1"); rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "b2" {
		t.Errorf("answered by %+v", rec.AnsweredBy)
	}
	s.assertClean()
}

func TestNewCallsDuringTheOutageAreLeftToTheFailsafe(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.ast.Disconnect()
	s.a1.Dial("202")
	s.settle()
	s.ast.Reconnect()
	s.settle()
	if s.ast.Did("originate") || len(s.journal.All()) != 0 {
		t.Fatal("the engine handled a call that never entered the application")
	}
	s.a1.HangUp()
	s.assertClean()
}

// talkThenRestart starts a call from alice to bob that b1 answers, then
// restarts the engine as the server does: a new engine on the same
// Asterisk, which reports the connection as it comes up. before runs
// between the stop and the start.
func talkThenRestart(t *testing.T, before func(s *twoUsers, chans []asterisk.ChannelID)) *twoUsers {
	t.Helper()
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("call does not talk")
	}
	s.stopEngine()
	if before != nil {
		app, err := s.ast.Application(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		before(s, app.Channels)
	}
	s.startEngine()
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.settle()
	return s
}

// A server restart leaves a talking call up: the new engine adopts it, and
// it ends as any call does, with its record (#2016).
func TestRestartedEngineAdoptsATalkingCall(t *testing.T) {
	for _, by := range []EndedBy{EndedByCaller, EndedByCallee} {
		t.Run(string(by), func(t *testing.T) {
			s := talkThenRestart(t, nil)
			s.advance(5 * time.Second)
			if !s.a1.TalksTo(s.b1) || !s.b1.TalksTo(s.a1) {
				t.Fatalf("the call did not survive the restart: %v", s.ast.Leftovers())
			}
			if live := s.liveCalls(); len(live) != 1 || live[0].ID != "c1" || live[0].State != CallTalking {
				t.Fatalf("live calls %+v", live)
			}
			if by == EndedByCaller {
				s.a1.HangUp()
			} else {
				s.b1.HangUp()
			}
			s.settle()
			if s.a1.Calls() != 0 || s.b1.Calls() != 0 {
				t.Fatalf("the adopted call did not end: %v", s.ast.Leftovers())
			}
			rec, ok := s.journal.Get("c1")
			if !ok || rec.Outcome != OutcomeAnswered || rec.EndedBy != by || rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "b1" {
				t.Fatalf("record %+v", rec)
			}
			s.assertClean()
		})
	}
}

// A call the new engine cannot match is cleared as before: here its
// snapshot is gone.
func TestRestartedEngineClearsACallItCannotAdopt(t *testing.T) {
	s := talkThenRestart(t, func(s *twoUsers, chans []asterisk.ChannelID) {
		for _, id := range chans {
			if err := s.ast.SetGlobalVariable(context.Background(), SnapshotVar(id), ""); err != nil {
				t.Fatal(err)
			}
		}
	})
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("the call the old engine left was cleared before the grace ran out")
	}
	s.advance(time.Second)
	if s.a1.Calls() != 0 || s.b1.Calls() != 0 {
		t.Fatalf("phones still have calls: %v", s.ast.Leftovers())
	}
	s.assertClean()
}

// markAsEmergency marks a two-user call's channels as an emergency
// call's, as the engine does: alice's channel is the caller's.
func markAsEmergency(t *testing.T, s *twoUsers, chans []asterisk.ChannelID, only asterisk.ChannelID) {
	t.Helper()
	for _, id := range chans {
		if err := s.ast.SetGlobalVariable(context.Background(), SnapshotVar(id), ""); err != nil {
			t.Fatal(err)
		}
		if only != "" && id != only {
			continue
		}
		role := RoleCaller
		if strings.HasPrefix(string(id), "c1-") {
			role = RoleCallee
		}
		if err := s.ast.SetVariable(context.Background(), id, EmergencyVar, emergencyMark("c1", role)); err != nil {
			t.Fatal(err)
		}
	}
}

// An emergency call whose snapshot is gone, as one answered a moment
// before the restart, is not ended as an orphan: the new engine pairs its
// marked channels and takes it over (rule of #2016).
func TestRestartedEngineNeverEndsAnEmergencyCall(t *testing.T) {
	s := talkThenRestart(t, func(s *twoUsers, chans []asterisk.ChannelID) { markAsEmergency(t, s, chans, "") })
	s.advance(2 * orphanAge)
	if !s.a1.TalksTo(s.b1) || !s.b1.TalksTo(s.a1) {
		t.Fatalf("an emergency call was ended as an orphan: %v", s.ast.Leftovers())
	}
	if live := s.liveCalls(); len(live) != 1 || !live[0].Emergency || live[0].State != CallTalking {
		t.Fatalf("live calls %+v", live)
	}
	s.b1.HangUp()
	s.settle()
	if s.a1.Calls() != 0 {
		t.Fatalf("the caller still has the call: %v", s.ast.Leftovers())
	}
	s.assertClean()
}

// A marked channel with no partner the new engine can pair it with is
// ended after emergencyPairWait, so the caller can dial again: an
// emergency call is never left stuck (rule of #2016). An engine whose server
// stops leaves it to the next one.
func TestRestartedEngineEndsAnUnpairedEmergencyChannel(t *testing.T) {
	restarted := func(t *testing.T) *twoUsers {
		var caller asterisk.ChannelID
		return talkThenRestart(t, func(s *twoUsers, chans []asterisk.ChannelID) {
			for _, id := range chans {
				if !strings.HasPrefix(string(id), "c1-") {
					caller = id
				}
			}
			markAsEmergency(t, s, chans, caller)
		})
	}
	s := restarted(t)
	s.advance(emergencyPairWait - time.Second)
	if s.a1.Calls() != 1 {
		t.Fatalf("the caller's channel ended before the wait: %v", s.ast.Leftovers())
	}
	s.advance(2 * time.Second)
	if s.a1.Calls() != 0 || s.b1.Calls() != 0 {
		t.Fatalf("an unpaired emergency channel stays: %v", s.ast.Leftovers())
	}
	s.assertClean()

	s = restarted(t)
	s.eng.Leaving()
	s.advance(emergencyPairWait + time.Second)
	if s.a1.Calls() != 1 {
		t.Fatalf("a server that stops ended the caller's channel: %v", s.ast.Leftovers())
	}
}

func TestOrphanGraceLetsQueuedCallsClaimTheirChannels(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{}, fake.Behaviour{})
	s.ast.Disconnect()
	s.ast.Reconnect()
	// A call arrives right behind the reconnect, before the engine had
	// a chance to see it: it must not be taken for an orphan.
	s.a1.Dial("202")
	s.settle()
	s.advance(3 * time.Second)
	if !s.b1.Ringing() {
		t.Fatal("a new call was cleared as an orphan")
	}
	s.a1.HangUp()
	s.assertClean()
}

// After another client took the application over, the reconnect does not
// clear the channels the engine does not know: they may be the other
// client's calls (#31). A later reconnect clears them as usual.
func TestReconnectAfterATakeoverLeavesUnknownCallsAlone(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("call does not talk")
	}
	// The call belongs to another server process now: this engine
	// starts fresh and knows nothing of it.
	s.stopEngine()
	s.startEngine()
	s.ast.Replace()
	s.ast.Reconnect()
	s.advance(5 * time.Second)
	if !s.a1.TalksTo(s.b1) {
		t.Fatal("the engine cleared another client's call after a takeover")
	}
	if !slices.Contains(s.sink.Types(""), LiveAsteriskLost) {
		t.Error("the sink did not hear about the takeover")
	}
	s.ast.Disconnect()
	s.ast.Reconnect()
	s.advance(3 * time.Second)
	if s.a1.Calls() != 0 || s.b1.Calls() != 0 {
		t.Fatalf("an ordinary reconnect did not clear the unknown call: %v", s.ast.Leftovers())
	}
	s.assertClean()
}

// The server connects, finds what is left of a call, and is replaced before it ends
// that: by a connection of its own that it had given up, or by another client that
// takes the call over. What nobody took does not stay (#3013).
func TestWhatAnotherClientDidNotTakeOverIsStillEnded(t *testing.T) {
	t.Run("its own old connection", func(t *testing.T) {
		s := talkThenRestart(t, func(s *twoUsers, _ []asterisk.ChannelID) { s.a1.HangUp() })
		s.advance(100 * time.Millisecond)
		s.ast.Replace()
		s.ast.Reconnect()
		s.advance(20 * time.Second)
		if s.b1.Calls() != 0 {
			t.Fatalf("b1 stays in the call alone: %v", s.ast.Leftovers())
		}
		s.assertClean()
	})
	t.Run("a client that took the call", func(t *testing.T) {
		kept := map[asterisk.ChannelID]string{}
		s := talkThenRestart(t, func(s *twoUsers, chans []asterisk.ChannelID) {
			for _, id := range chans {
				kept[id], _ = s.ast.GlobalVariable(t.Context(), SnapshotVar(id))
				if err := s.ast.SetGlobalVariable(t.Context(), SnapshotVar(id), ""); err != nil {
					t.Fatal(err)
				}
			}
		})
		s.advance(100 * time.Millisecond)
		for id, v := range kept {
			if err := s.ast.SetGlobalVariable(t.Context(), SnapshotVar(id), v); err != nil {
				t.Fatal(err)
			}
		}
		s.ast.Replace()
		s.ast.Reconnect()
		s.advance(20 * time.Second)
		if !s.a1.TalksTo(s.b1) || !s.b1.TalksTo(s.a1) {
			t.Fatalf("the other client's call was ended: %v", s.ast.Leftovers())
		}
	})
}

// A channel the engine cannot ask about after a reconnect skips only its
// own call: the other calls are still checked and the orphan check runs
// (#31).
func TestReconnectChecksEveryCallWhenOneChannelCannotBeAsked(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.CommandTimeout = 50 * time.Millisecond })
	alice := h.user("alice", "201", "Alice Example")
	bob := h.user("bob", "202", "Bob Example")
	carol := h.user("carol", "203", "Carol Example")
	dave := h.user("dave", "204", "Dave Example")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	c1 := h.device(carol, "c1", fake.Behaviour{})
	d1 := h.device(dave, "d1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	c1.Dial("204")
	h.advance(time.Second)
	if !a1.TalksTo(b1) || !c1.TalksTo(d1) {
		t.Fatal("calls do not talk")
	}
	h.ast.Disconnect()
	b1.HangUp()
	d1.HangUp()
	h.ast.Stall("get channel", 1)
	h.ast.Reconnect()
	h.settle()
	if c1.Calls() != 0 {
		t.Fatal("the second call was not checked after the first one's channel could not be asked about")
	}
	if a1.Calls() != 1 {
		t.Fatal("the first call was ended although Asterisk said nothing about it")
	}
	// The connection stays up: the call is asked about again (#3013)
	h.advance(stockAgain)
	if a1.Calls() != 0 {
		t.Fatalf("the caller stays in a call whose callee is gone: %v", h.ast.Leftovers())
	}
	h.assertClean()
}

// A started engine that Asterisk does not tell what is there asks again: the
// call goes on meanwhile and is the engine's then, not an orphan (#3013).
func TestRestartedEngineAdoptsACallAsteriskNamedLate(t *testing.T) {
	s := talkThenRestart(t, func(s *twoUsers, _ []asterisk.ChannelID) {
		s.cfg.CommandTimeout = 50 * time.Millisecond
		s.ast.Stall("get application", 3) // the baselines of the orphan scan, and the takeover
	})
	if live := s.liveCalls(); len(live) != 0 {
		t.Fatalf("live calls %+v", live)
	}
	s.advance(stockAgain)
	if live := s.liveCalls(); len(live) != 1 || live[0].ID != "c1" || !s.a1.TalksTo(s.b1) {
		t.Fatalf("live calls %+v: %v", live, s.ast.Leftovers())
	}
	s.a1.HangUp()
	s.settle()
	if s.b1.Calls() != 0 {
		t.Fatalf("the callee stays in the call: %v", s.ast.Leftovers())
	}
	s.assertClean()
}

// A call that Asterisk gives no answer about waits for one beside the loop: a
// channel it stays silent about keeps no other call waiting (#3013).
func TestACallAsteriskStaysSilentAboutHoldsUpNobody(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	carol := s.user("carol", "203", "Carol")
	c1 := s.device(carol, "c1", fake.Behaviour{AnswerAfter: time.Second})
	_ = c1
	s.stopEngine()
	s.cfg.CommandTimeout = 300 * time.Millisecond
	s.startEngine()
	s.a1.Dial("202")
	s.advance(time.Second)
	s.ast.Disconnect()
	s.ast.Stall("get channel", 2)
	s.ast.Reconnect()
	s.settle()
	s.clk.Set(s.clk.Now().Add(stockAgain))
	time.Sleep(50 * time.Millisecond) // the question is out, without an answer
	begin := time.Now()
	if live := s.liveCalls(); len(live) != 1 {
		t.Fatalf("live calls %+v", live)
	}
	if d := time.Since(begin); d > 150*time.Millisecond {
		t.Fatalf("the engine answered only after %v", d)
	}
	s.b1.HangUp()
	s.advance(2 * stockAgain)
	if s.a1.Calls() != 0 {
		t.Fatalf("the caller stays in the call: %v", s.ast.Leftovers())
	}
	s.assertClean()
}

// A party who is out of the call's bridge although nobody said so, as after a
// hold Asterisk carried out once the engine had given it up, is put back: both
// people are there. The call ends as if that party had hung up when Asterisk
// refuses (#3013). A hold through the API, and a call that the emergency service is
// on or may be, are left as they are.
func TestReconnectPutsAPartyBackIntoTheBridge(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(s *twoUsers, c *Call)
		// silent: Asterisk does not answer the first question about the bridge
		held, untouched, left, silent bool
	}{
		{name: "talking"},
		{name: "Asterisk silent about the bridge", silent: true},
		{name: "out of the application too", left: true},
		{name: "held through the API", held: true},
		{name: "emergency", untouched: true, set: func(s *twoUsers, c *Call) { c.rec.Emergency = true }},
		{name: "call back", untouched: true, set: func(s *twoUsers, c *Call) { c.caller.calledBack = true }},
		{name: "came in while a call back is possible", untouched: true, set: func(s *twoUsers, c *Call) {
			c.rec.Direction, c.caller.Trunk = DirectionInbound, "t1"
			s.eng.emergencies = []recentEmergency{{at: s.eng.now(), all: true}}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
			if c.silent {
				s.stopEngine()
				s.cfg.CommandTimeout = 50 * time.Millisecond
				s.startEngine()
			}
			s.a1.Dial("202")
			s.advance(time.Second)
			leg := asterisk.ChannelID("c1-1")
			if s.ast.BridgeOf(leg) == "" {
				t.Fatalf("the callee's channel is not in the bridge: %v", s.ast.Leftovers())
			}
			if c.held {
				if err := s.eng.Hold(t.Context(), "c1", "bob"); err != nil {
					t.Fatal(err)
				}
			}
			if c.set != nil {
				done := make(chan struct{})
				s.eng.post(func() { c.set(s, s.eng.calls["c1"]); close(done) })
				<-done
			}
			s.ast.Disconnect()
			if !c.held {
				s.ast.DropFromBridge(leg)
			}
			if c.left {
				s.ast.DropFromApplication(leg)
			}
			if c.silent {
				s.ast.Stall("get bridge", 1)
			}
			s.ast.Reconnect()
			s.settle()
			if s.a1.Calls() != 1 || s.ast.BridgeOf(leg) != "" {
				t.Fatal("something was done at the first look: a change may be under way")
			}
			s.advance(2 * stockAgain)
			in := s.ast.BridgeOf(leg) != ""
			if goesOn := !c.left; (s.a1.Calls() == 1) != goesOn || (s.b1.Calls() == 1) != goesOn || in != (goesOn && !c.held && !c.untouched) {
				t.Fatalf("the caller has %d calls, the callee %d, in the bridge %v", s.a1.Calls(), s.b1.Calls(), in)
			}
			if !c.left {
				s.a1.HangUp()
				s.settle()
			}
			s.assertClean()
		})
	}
}

// Only an answer that says so gives up a call that was up at the start: while
// Asterisk is silent about its bridge, a channel or its snapshot, both people go
// on talking and the call is the engine's as soon as Asterisk answers (#3022).
func TestRestartedEngineWaitsForAnAnswerAboutACall(t *testing.T) {
	for _, c := range []struct {
		op string
		n  int
	}{{"get bridge", 3}, {"get channel", 3}, {"get global variable", 40}} {
		for _, reconnect := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s reconnect=%v", c.op, reconnect), func(t *testing.T) {
				s := talkThenRestart(t, func(s *twoUsers, _ []asterisk.ChannelID) {
					s.cfg.CommandTimeout = 20 * time.Millisecond
					s.ast.Stall(c.op, c.n)
				})
				if live := s.liveCalls(); len(live) != 0 {
					t.Fatalf("live calls %+v", live)
				}
				if reconnect {
					s.ast.Disconnect()
					s.ast.Reconnect()
				}
				s.advance(2 * time.Minute)
				if live := s.liveCalls(); len(live) != 1 || live[0].ID != "c1" || !s.a1.TalksTo(s.b1) {
					t.Fatalf("live calls %+v: %v", live, s.ast.Leftovers())
				}
				s.a1.HangUp()
				s.settle()
				if s.b1.Calls() != 0 {
					t.Fatalf("the callee stays in the call: %v", s.ast.Leftovers())
				}
				s.assertClean()
			})
		}
	}
}

// Asterisk says of neither channel whether it is an emergency call's, nor which
// call it is part of: the call goes on and is the engine's once it does (#3028).
func TestRestartedEngineTakesACallAsteriskSaidNothingAbout(t *testing.T) {
	for _, c := range []struct{ globals, reads int }{
		{5, 1}, {5, 5}, // the marker, both snapshots and the index
		{3, 1}, {3, 5}, // the index is read, which names the snapshots to keep
	} {
		reads := c.reads
		s := talkThenRestart(t, func(s *twoUsers, chans []asterisk.ChannelID) {
			s.cfg.CommandTimeout = 20 * time.Millisecond
			s.ast.Stall("get global variable", c.globals)
			for _, id := range chans {
				s.ast.FailVariableReads(id, reads)
			}
		})
		s.advance(2 * time.Minute)
		if live := s.liveCalls(); len(live) != 1 || live[0].ID != "c1" || live[0].State != CallTalking || !s.a1.TalksTo(s.b1) {
			t.Fatalf("live calls %+v: %v", live, s.ast.Leftovers())
		}
		s.a1.HangUp()
		s.settle()
		s.assertClean()
	}
}

// A call that ended while Asterisk was silent about it leaves nobody behind
// (#3022).
func TestACallInDoubtThatEndedLeavesNobody(t *testing.T) {
	s := talkThenRestart(t, func(s *twoUsers, _ []asterisk.ChannelID) {
		s.cfg.CommandTimeout = 20 * time.Millisecond
		s.ast.Stall("get bridge", 3)
	})
	s.a1.HangUp()
	s.advance(time.Minute)
	if s.b1.Calls() != 0 {
		t.Fatalf("the callee stays in a call whose caller is gone: %v", s.ast.Leftovers())
	}
	s.assertClean()
}

// Calls in which somebody is out of the talk for a good reason, or a change is
// under way, are as they were after a reconnect (#3013).
func TestReconnectLeavesACallWithAChangeUnderWayAlone(t *testing.T) {
	three := func(t *testing.T, then func(s *threeUsers)) *harness {
		s := newThreeUsers(t, defaults(), noAnswer())
		then(s)
		return s.harness
	}
	hold := func(t *testing.T, h *harness, who string) {
		if err := h.eng.Hold(t.Context(), "c1", who); err != nil {
			t.Fatal(err)
		}
	}
	for name, set := range map[string]func(t *testing.T) *harness{
		"held from the phone": func(t *testing.T) *harness { return three(t, func(s *threeUsers) { s.talking(); s.b1.Hold() }) },
		"held by the caller's API": func(t *testing.T) *harness {
			return three(t, func(s *threeUsers) { s.talking(); hold(t, s.harness, "alice") })
		},
		"a blind transfer rings": func(t *testing.T) *harness {
			return three(t, func(s *threeUsers) { s.talking(); s.b1.Transfer("203") })
		},
		"asking before the transfer": func(t *testing.T) *harness { return three(t, func(s *threeUsers) { s.consulting() }) },
		"both calls held while asking": func(t *testing.T) *harness {
			return three(t, func(s *threeUsers) { s.consulting(); hold(t, s.harness, "bob") })
		},
		"one of three stepped out": func(t *testing.T) *harness {
			return three(t, func(s *threeUsers) {
				s.consulting()
				if err := s.eng.Merge(t.Context(), "c1", "c2", "bob"); err != nil {
					t.Fatal(err)
				}
				hold(t, s.harness, "bob")
			})
		},
		"a third phone rings to join": func(t *testing.T) *harness {
			return three(t, func(s *threeUsers) {
				s.talking()
				if err := s.eng.AddParty(t.Context(), "c1", "bob", "203"); err != nil {
					t.Fatal(err)
				}
			})
		},
		"moving to another device": func(t *testing.T) *harness {
			s := newTwoDevices(t)
			s.talkingOn()
			if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2"}); err != nil {
				t.Fatal(err)
			}
			return s.harness
		},
		"parked": func(t *testing.T) *harness {
			w := newParkWorld(t, twoSlots())
			w.talking()
			w.b1.Transfer("701")
			return w.harness
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := set(t)
			h.settle()
			state := func() []string {
				l := h.ast.Leftovers()
				slices.Sort(l)
				return l
			}
			before, calls := state(), len(h.liveCalls())
			if calls == 0 {
				t.Fatal("no call is up")
			}
			h.ast.Disconnect()
			h.ast.Reconnect()
			h.advance(2 * stockAgain)
			if after := state(); !slices.Equal(before, after) || len(h.liveCalls()) != calls {
				t.Fatalf("%d calls, before %d\n before %v\n after  %v", len(h.liveCalls()), calls, before, after)
			}
		})
	}
}
