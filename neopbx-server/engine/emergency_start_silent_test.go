package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// startedIntoSilence restarts the server three seconds after a1 dialled 112 over
// the only line, whose far end answers after answer; Asterisk then says nothing
// to the first questions about a channel.
func startedIntoSilence(t *testing.T, answer time.Duration, change ...func(*Routing)) *routingHarness {
	t.Helper()
	h := newRoutingHarnessWith(t, func(c *Config) { c.CommandTimeout = 20 * time.Millisecond }, change...)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: answer})
	h.a1.Dial("112")
	h.advance(3 * time.Second)
	h.restart(func() { h.ast.Stall("get channel", 3) })
	if live := h.liveCalls(); len(live) != 0 {
		t.Fatalf("the server has the call although Asterisk said nothing about it: %+v", live)
	}
	return h
}

func onlyLine1(r *Routing) { delete(r.Trunks, "2") }

// An emergency call Asterisk says nothing about as a server starts goes on as it is
// and is the server's once Asterisk answers: it is not ended as one that cannot be
// taken over (#3230).
func TestAnEmergencyCallAsteriskIsSilentAboutAtTheStartIsNotEnded(t *testing.T) {
	for name, answer := range map[string]time.Duration{
		"it talks":                   time.Second,
		"it rings":                   40 * time.Second,
		"answered before it is told": 5 * time.Second,
	} {
		t.Run(name, func(t *testing.T) {
			h := startedIntoSilence(t, answer, onlyLine1)
			h.advance(time.Minute)
			live := h.liveCalls()
			if len(live) != 1 || live[0].ID != "c1" || !live[0].Emergency || !h.a1.TalksTo(h.carrierA) || len(h.carrierA.Dials()) != 1 {
				t.Fatalf("live calls %+v, %d dials: %v", live, len(h.carrierA.Dials()), h.ast.Leftovers())
			}
			h.a1.HangUp()
			h.settle()
			if rec := h.call("c1"); rec.Outcome != OutcomeAnswered {
				t.Errorf("record %+v", rec)
			}
			h.assertClean()
		})
	}
}

// Such a call moves on to its next line, and one whose caller hangs up while
// Asterisk is silent leaves nobody behind.
func TestAnEmergencyCallInDoubtGoesOnOrEnds(t *testing.T) {
	h := startedIntoSilence(t, time.Hour)
	h.advance(DefaultEmergencyRing + 5*time.Second)
	if !h.a1.TalksTo(h.carrierB) || len(h.carrierA.Dials()) != 1 {
		t.Errorf("a1 talks to line 2: %v, %d dials of line 1", h.a1.TalksTo(h.carrierB), len(h.carrierA.Dials()))
	}
	h.a1.HangUp()
	h.assertClean()

	h = startedIntoSilence(t, time.Hour, onlyLine1)
	h.a1.HangUp()
	h.advance(time.Minute)
	if h.carrierA.Calls() != 0 {
		t.Errorf("line 1 still rings for a caller who is gone: %v", h.ast.Leftovers())
	}
	h.assertClean()
}

const forGood = 1_000_000

// dialler is the channel of the phone that dialled the only call.
func dialler(h *routingHarness) asterisk.ChannelID {
	app, _ := h.ast.Application(context.Background())
	for _, id := range app.Channels {
		if !strings.HasPrefix(string(id), "c1-") {
			return id
		}
	}
	return ""
}

// silentHarness has 112 answered on line 1 after answer and on line 2 a second
// after it is dialled there.
func silentHarness(t *testing.T, answer time.Duration, change ...func(*Routing)) *routingHarness {
	t.Helper()
	return silentHarnessFor(t, 20*time.Millisecond, answer, change...)
}

// silentHarnessFor is silentHarness with the time a request to Asterisk has: enough that on a busy
// machine only those run out of it that are meant to.
func silentHarnessFor(t *testing.T, timeout, answer time.Duration, change ...func(*Routing)) *routingHarness {
	t.Helper()
	h := newRoutingHarnessWith(t, func(c *Config) { c.CommandTimeout = timeout }, change...)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: answer})
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	return h
}

// talksWithin advances until a1 talks to the line, with one dial of it.
func talksWithin(t *testing.T, h *routingHarness, line *fake.Phone, d time.Duration) {
	t.Helper()
	for range int(d / time.Second) {
		if h.a1.TalksTo(line) {
			break
		}
		h.advance(time.Second)
	}
	if live := h.liveCalls(); !h.a1.TalksTo(line) || len(line.Dials()) != 1 || len(live) != 1 || !live[0].Emergency {
		t.Fatalf("a1 talks to the line %v, %d dials, live calls %+v: %v", h.a1.TalksTo(line), len(line.Dials()), live, h.ast.Leftovers())
	}
}

// endsWithTheCaller hangs a1 up: nobody is left.
func endsWithTheCaller(t *testing.T, h *routingHarness) {
	t.Helper()
	h.a1.HangUp()
	h.advance(emergencyPairWait + recheckEvery)
	h.assertClean()
}

// The caller talks to the emergency service all the while the call is in doubt,
// also when a line leg nobody names still rings for it.
func TestADoubtLeavesTheTalkOfAnEmergencyCallAlone(t *testing.T) {
	h := silentHarness(t, time.Second)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(func() {
		h.ast.FailChannelReads(dialler(h), 8)
		strayLeg(t, h)
	})
	for i := range 60 {
		if !h.a1.TalksTo(h.carrierA) {
			t.Fatalf("the talk is cut after %d s: %v", i, h.ast.Leftovers())
		}
		h.advance(time.Second)
	}
	if h.carrierA.Calls() != 1 || len(h.liveCalls()) != 1 {
		t.Errorf("line 1 has %d calls, %d are live", h.carrierA.Calls(), len(h.liveCalls()))
	}
	endsWithTheCaller(t, h)
}

// However long Asterisk is silent about the caller's or the line's channel, the
// caller is connected to the line that answers, or goes on to the next one: an
// emergency call waits emergencyPairWait for the answers at most.
func TestAnEmergencyCallDoesNotWaitForGoodForAnAnswerAboutAChannel(t *testing.T) {
	for _, c := range []struct {
		name         string
		caller, line int
	}{
		{"the line's for good", 4, forGood},
		{"the caller's for good", forGood, 0},
		{"both for good", forGood, forGood},
		{"both for a while", 5, 5},
	} {
		restart := func(t *testing.T, answer time.Duration) *routingHarness {
			h := silentHarness(t, answer)
			h.restart(func() {
				h.ast.FailChannelReads(dialler(h), c.caller)
				h.ast.FailChannelReads(lineChannel(h, "1"), c.line)
			})
			return h
		}
		t.Run(c.name+", line 1 answers", func(t *testing.T) {
			h := restart(t, 7*time.Second)
			talksWithin(t, h, h.carrierA, 12*time.Second)
			endsWithTheCaller(t, h)
		})
		t.Run(c.name+", line 1 never answers", func(t *testing.T) {
			h := restart(t, time.Hour)
			within := DefaultEmergencyRing + 5*time.Second
			if c.line == forGood {
				within += emergencyPairWait // it may have answered (rule 4)
			}
			talksWithin(t, h, h.carrierB, within)
			if len(h.carrierA.Dials()) != 1 {
				t.Errorf("%d dials of line 1", len(h.carrierA.Dials()))
			}
			endsWithTheCaller(t, h)
		})
	}
}

// The connection to a silent Asterisk goes while the call is in doubt, also as
// the takeover is tried again and, as #2520 has it, with the application replaced.
func TestADoubtAboutAnEmergencyCallOutlivesTheConnection(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		for _, before := range []time.Duration{2 * time.Second, 6 * time.Second} {
			t.Run(fmt.Sprintf("after %s, replaced=%v", before, replaced), func(t *testing.T) {
				h := silentHarness(t, 20*time.Second, onlyLine1)
				h.restart(func() { h.ast.FailChannelReads(dialler(h), 2) })
				if before > stockAgain {
					// The question is answered, the takeover's own list is not
					h.advance(stockAgain - time.Second)
					h.ast.FailChannelReads(dialler(h), 0)
					h.ast.Stall("get application", 2)
					before -= stockAgain - time.Second
				}
				h.advance(before)
				if replaced {
					h.ast.Replace()
				} else {
					h.ast.Disconnect()
				}
				h.ast.Reconnect()
				talksWithin(t, h, h.carrierA, 25*time.Second)
				endsWithTheCaller(t, h)
			})
		}
	}
}

// After another client had the application, only the call in doubt is taken over
// or ended: the others may be that client's.
func TestADoubtTouchesNoCallOfAnotherClient(t *testing.T) {
	h := silentHarness(t, time.Hour, onlyLine1)
	h.restart(func() { h.ast.FailChannelReads(dialler(h), 3) })
	h.advance(time.Second)
	h.ast.Replace()
	h.b1.Dial("112") // the other client's
	h.ast.Reconnect()
	h.advance(time.Minute)
	if live := h.liveCalls(); len(live) != 1 || live[0].ID != "c1" || h.b1.Calls() != 1 {
		t.Fatalf("live calls %+v, %d calls of the other client: %v", live, h.b1.Calls(), h.ast.Leftovers())
	}
}

// A caller who is not in the bridge with the line has not left the call: the
// former server had not put them in yet, or they hold the call.
func TestACallerOutOfTheBridgeIsStillThere(t *testing.T) {
	for _, lost := range []int{2, 4, 6} {
		h := silentHarness(t, time.Hour, onlyLine1)
		h.restart(func() {
			h.carrierA.Answer()
			ctx := context.Background()
			if _, err := h.ast.CreateBridge(ctx, asterisk.BridgeRequest{ID: "c1"}); err != nil {
				t.Fatal(err)
			}
			if err := h.ast.AddToBridge(ctx, "c1", lineChannel(h, "1"), asterisk.BridgeOptions{}); err != nil {
				t.Fatal(err)
			}
			h.ast.FailChannelReads(dialler(h), lost)
		})
		talksWithin(t, h, h.carrierA, 12*time.Second)
		endsWithTheCaller(t, h)

		h = silentHarness(t, time.Second, onlyLine1)
		if err := h.eng.Hold(context.Background(), "c1", "alice"); err != nil {
			t.Fatal(err)
		}
		h.settle()
		h.restart(func() { h.ast.FailChannelReads(dialler(h), lost) })
		h.advance(time.Minute)
		if err := h.eng.Resume(context.Background(), "c1", "alice"); err != nil {
			t.Fatalf("%d lost answers: %v; %v", lost, err, h.ast.Leftovers())
		}
		h.settle()
		talksWithin(t, h, h.carrierA, time.Second)
		endsWithTheCaller(t, h)
	}
}

// An Asterisk that says nothing at all for a while, not even whose channels
// these are, costs the call nothing either.
func TestAnEmergencyCallOutlastsAnAsteriskThatSaysNothingAtAll(t *testing.T) {
	for _, answer := range []time.Duration{5 * time.Second, time.Hour} {
		for _, lost := range []int{1, 3, 4, 8, 20} {
			t.Run(fmt.Sprintf("%d lost answers, answered after %s", lost, answer), func(t *testing.T) {
				h := silentHarness(t, answer, onlyLine1)
				h.restart(func() {
					for _, op := range []string{"get channel", "get bridge", "get channel variable", "get global variable"} {
						h.ast.Stall(op, lost)
					}
				})
				h.advance(80 * time.Second)
				if answer == time.Hour {
					h.carrierA.Answer()
				}
				talksWithin(t, h, h.carrierA, 5*time.Second)
				endsWithTheCaller(t, h)
			})
		}
	}
	t.Run("once more after a doubt", func(t *testing.T) {
		h := silentHarness(t, time.Hour, onlyLine1)
		h.restart(func() { h.ast.FailChannelReads(dialler(h), 3) })
		h.advance(4 * time.Second)
		h.ast.Stall("get channel variable", 3)
		h.ast.Stall("get global variable", 3)
		h.advance(30 * time.Second)
		h.carrierA.Answer()
		talksWithin(t, h, h.carrierA, 5*time.Second)
		endsWithTheCaller(t, h)
	})
}

// A line that rings for a call in doubt goes on ringing although no snapshot
// names it, and is not dialled again.
func TestADoubtKeepsALineTheSnapshotDoesNotName(t *testing.T) {
	for _, lost := range []int{3, 4, 6, forGood} {
		h := newRoutingHarness(t)
		behindTheDial(t, h, func() { h.ast.FailChannelReads(dialler(h), lost) })
		h.advance(12 * time.Second)
		h.carrierB.Answer()
		talksWithin(t, h, h.carrierB, 5*time.Second)
		endsWithTheCaller(t, h)
	}
}

// A caller who hangs up while Asterisk says nothing about any channel leaves
// nobody on the line for long.
func TestTheCallerEndsAnEmergencyCallInDoubt(t *testing.T) {
	for _, answer := range []time.Duration{time.Second, time.Hour} {
		h := silentHarness(t, answer, onlyLine1)
		h.restart(func() { h.ast.Stall("get channel", forGood) })
		h.advance(7 * time.Second)
		h.a1.HangUp()
		h.advance(5 * time.Second)
		if h.carrierA.Calls() != 0 {
			t.Errorf("answered after %s: line 1 is left alone: %v", answer, h.ast.Leftovers())
		}
	}
}

// A talk whose bridge Asterisk never tells about is the server's all the same, and
// a caller who left it before then leaves nobody on the line.
func TestAnEmergencyTalkWhoseBridgeStaysUntold(t *testing.T) {
	restart := func() *routingHarness {
		h := silentHarness(t, time.Second, onlyLine1)
		h.restart(func() { h.ast.Stall("get bridge", forGood) })
		return h
	}
	h := restart()
	h.advance(20 * time.Second)
	talksWithin(t, h, h.carrierA, 0)
	endsWithTheCaller(t, h)

	h = restart()
	h.advance(7 * time.Second)
	h.a1.HangUp()
	h.advance(emergencyPairWait)
	if h.carrierA.Calls() != 0 {
		t.Errorf("line 1 is left alone: %v", h.ast.Leftovers())
	}
}

// A lost answer costs the call neither its snapshot nor with it its other lines,
// nor does an unread snapshot keep a line that answered from the caller.
func TestALostAnswerLeavesAnEmergencyCallItsLines(t *testing.T) {
	const enough = 150 * time.Millisecond
	for _, op := range []string{"get channel", "get global variable"} {
		for _, lost := range []int{1, 2, 3, 4} {
			h := silentHarnessFor(t, enough, time.Hour)
			h.restart(func() { h.ast.Stall(op, lost) })
			h.advance(4 * time.Second)
			h.carrierA.HangUp()
			talksWithin(t, h, h.carrierB, 12*time.Second)
			endsWithTheCaller(t, h)
		}
	}
	h := silentHarnessFor(t, enough, time.Hour)
	h.restart(func() {
		h.carrierA.Answer()
		h.ast.Stall("get global variable", 5)
	})
	talksWithin(t, h, h.carrierA, 0)
	endsWithTheCaller(t, h)
}

// Nor does one whose next line rings beside the line that answered: those two are no
// talk, also when Asterisk does not tell about the bridge.
func TestTheCallerOfAnEmergencyCallLeavesNoTwoLinesBehind(t *testing.T) {
	h := silentHarness(t, time.Second)
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(func() {
		h.ast.Stall("get bridge", forGood)
		strayLegOn(t, h, "2")
	})
	h.advance(4 * time.Second)
	if !h.a1.TalksTo(h.carrierA) || h.carrierB.Calls() != 1 {
		t.Fatalf("no talk with a line that rings beside it: %v", h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.advance(emergencyPairWait)
	if h.carrierA.Calls()+h.carrierB.Calls() != 0 {
		t.Errorf("the lines are left alone: %v", h.ast.Leftovers())
	}
}

// bridgeSilence is an Asterisk that never tells about a bridge: it says on asked
// that it was asked, and leaves the question open until its time is over.
type bridgeSilence struct {
	asterisk.Port
	asked chan struct{}
}

func (p *bridgeSilence) Bridge(ctx context.Context, _ asterisk.BridgeID) (asterisk.Bridge, error) {
	select {
	case p.asked <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return asterisk.Bridge{}, errNoAnswer
}

// transferredTalk is an emergency talk with somebody the call was transferred to,
// whom no mark names as the caller, after a restart that lost its snapshot: no
// server can take it over, and Asterisk never tells about its bridge.
func transferredTalk(t *testing.T, timeout time.Duration) (*twoUsers, *bridgeSilence) {
	t.Helper()
	port := &bridgeSilence{asked: make(chan struct{}, 1)}
	return talkThenRestart(t, func(s *twoUsers, chans []asterisk.ChannelID) {
		markAsEmergency(t, s, chans, "")
		for _, id := range chans {
			if err := s.ast.SetVariable(context.Background(), id, EmergencyVar, emergencyMark("c1", RoleCallee)); err != nil {
				t.Fatal(err)
			}
		}
		port.Port, s.cfg.Asterisk, s.cfg.CommandTimeout = s.ast, port, timeout
	}), port
}

// The two talk on, and when one hangs up the other does not stay.
func TestATransferredEmergencyTalkWithAnUntoldBridgeGoesOn(t *testing.T) {
	s, _ := transferredTalk(t, 20*time.Millisecond)
	s.advance(time.Minute)
	if !s.a1.TalksTo(s.b1) || !s.b1.TalksTo(s.a1) {
		t.Fatalf("the talk was ended: %v", s.ast.Leftovers())
	}
	s.b1.HangUp()
	s.advance(emergencyPairWait)
	if s.a1.Calls() != 0 {
		t.Errorf("the other one is left alone: %v", s.ast.Leftovers())
	}
}

// Asterisk is asked about it beside the loop: a call that begins then does not wait.
func TestNobodyWaitsForTheBridgeOfAnEmergencyTalkNoServerTook(t *testing.T) {
	s, port := transferredTalk(t, time.Second)
	s.advance(emergencyPairWait)
	for len(port.asked) > 0 {
		<-port.asked
	}
	s.clk.Advance(recheckEvery)
	reached(t, "about the bridge", port.asked)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.eng.Exec(ctx, func() {}); err != nil {
		t.Errorf("the other calls wait: %v", err)
	}
}

// The look at such a talk goes on beside the loop while the engine looks for calls to
// take over again. Its questions are not that takeover's: they do not count as answers
// or silences there, and get their full time.
func TestALookAtATalkBesideATakeoverDoesNotCountInIt(t *testing.T) {
	s, port := transferredTalk(t, 100*time.Millisecond)
	s.advance(emergencyPairWait)
	for len(port.asked) > 0 {
		<-port.asked
	}
	s.clk.Advance(recheckEvery)
	reached(t, "about the bridge of the first of the two", port.asked)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	silences, second := takeoverSilences, false
	if err := s.eng.Exec(ctx, func() {
		s.eng.silences = &silences // as in a takeover that Asterisk is silent about
		select {
		case <-port.asked: // the first look is over, with answers from Asterisk
			second = true
		case <-ctx.Done():
		}
		s.eng.silences = nil
		s.eng.adopt()
	}); err != nil {
		t.Fatal(err)
	}
	if !second || silences != takeoverSilences {
		t.Errorf("the second of the two was asked about %v, the takeover counts %d silences, want %d", second, silences, takeoverSilences)
	}
	s.advance(emergencyPairWait)
	if !s.a1.TalksTo(s.b1) {
		t.Errorf("the talk was ended: %v", s.ast.Leftovers())
	}
}
