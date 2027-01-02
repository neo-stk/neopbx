package engine

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// soonerHarness is an emergency call with three lines, each at its turn after the short
// first round, whose servers say nothing until so long after the call began. A line of
// answers has its check answered from then on too.
func soonerHarness(t *testing.T, back map[string]time.Duration, does fake.Behaviour) (*routingHarness, map[string]*fake.Phone) {
	t.Helper()
	h, third, l := checkedHarness(t)
	lines := map[string]*fake.Phone{"1": h.carrierA, "2": h.carrierB, "3": third}
	for id, p := range lines {
		at, ok := back[id]
		if !ok {
			at = never
		}
		l.backAt("trk-"+id, at)
		p.SetNumber("112", backAfter(h, at, does))
	}
	h.a1.Dial("112")
	h.advance(3 * serverSilence)
	wantDials(t, h, "1 2 3 1")
	return h, lines
}

// While the ringing line says nothing the others are checked. One whose provider answers has
// the call within seconds, also when it is the ringing line's own, which Asterisk would
// repeat the call to only later, and also when Asterisk refused the line.
func TestALineThatIsBackIsDialledWhileAnotherSaysNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		line, dials string
		after       time.Duration // the line's turn began
		own         time.Duration // it keeps the call for so long, since it may only be slow
		refused     bool
	}{
		"the next line":             {line: "2", dials: "1 2 3 1 2", after: 5 * time.Second},
		"the last line":             {line: "3", dials: "1 2 3 1 3", after: 5 * time.Second},
		"a line that was refused":   {line: "3", dials: "1 2 3 1 3", after: 5 * time.Second, refused: true},
		"the line that rings":       {line: "1", dials: "1 2 3 1 1", after: 8 * time.Second, own: aliveFor},
		"none, until its next turn": {dials: "1 2 3 1 2"},
	} {
		t.Run(name, func(t *testing.T) {
			h, lines := soonerHarness(t, map[string]time.Duration{tc.line: 3*serverSilence + tc.after}, answers)
			if tc.refused {
				lineGoes(h, "trk-"+tc.line)
			}
			if tc.line == "" {
				h.advance(DefaultEmergencyRing - time.Second)
				wantDials(t, h, "1 2 3 1")
				h.advance(2 * time.Second)
				wantDials(t, h, tc.dials)
				h.overAndClean()
				return
			}
			h.advance(tc.after + tc.own + quietAgain + 2*time.Second)
			wantDials(t, h, tc.dials)
			wantTalk(t, h, lines[tc.line], "once it is back")
			h.overAndClean()
		})
	}
}

// The line that was left for another one has the next turn, with its whole ring time, before
// the lines behind it.
func TestALineLeftForAnotherHasTheNextTurn(t *testing.T) {
	h, _ := soonerHarness(t, map[string]time.Duration{"3": 14 * time.Second}, refuses)
	h.advance(quietAgain + 3*time.Second)
	wantDials(t, h, "1 2 3 1 3 1")
	h.advance(DefaultEmergencyRing - 5*time.Second)
	wantDials(t, h, "1 2 3 1 3 1")
	h.advance(6 * time.Second)
	wantDials(t, h, "1 2 3 1 3 1 2")
	h.overAndClean()
}

// Line 1 goes before line 2, which says nothing, and refuses the call. Asterisk refuses line 2
// then, which it would have rung for its whole time: the call goes on for as long as both would
// have taken one after the other, so line 2 is reached when it is back by then.
func TestWhatALineThatGoesBeforeOthersSavesIsForThem(t *testing.T) {
	h, _, l := checkedHarness(t, "trk-1")
	onlyLines(h, "1", "2")
	l.away["trk-1"], l.away["trk-2"] = true, true
	l.backAt("trk-1", 16*time.Second)
	l.backAt("trk-2", 50*time.Second)
	h.carrierA.SetNumber("112", refuses)
	h.carrierB.SetNumber("112", backAfter(h, 50*time.Second, answers))
	h.a1.Dial("112")
	h.advance(10 * time.Second)
	wantDials(t, h, "1 2")
	lineGoes(h, "trk-2")
	h.advance(15 * time.Second)
	wantDials(t, h, "1 2 1 2")
	h.advance(28 * time.Second)
	wantTalk(t, h, h.carrierB, "once it is back")
	h.overAndClean()
}

// onlyChecks is an emergency call with two lines. The provider of line 2 answers checks and
// says nothing to a call, so that it goes before line 1 at its turn.
func onlyChecks(t *testing.T, first func(h *routingHarness) fake.Behaviour, port func(h *routingHarness) asterisk.Port) *routingHarness {
	t.Helper()
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1", "2")
	h.stopEngine()
	h.cfg.LineAnswers = func(_ context.Context, at string, _ bool) (bool, error) { return at == "trk-2", nil }
	if port != nil {
		h.cfg.Asterisk = port(h)
	}
	h.startEngine()
	h.settle()
	h.carrierA.SetNumber("112", first(h))
	h.carrierB.SetNumber("112", backAfter(h, never, answers))
	h.a1.Dial("112")
	h.advance(2 * serverSilence)
	wantDials(t, h, "1 2 1")
	return h
}

func silentForNow(back time.Duration) func(h *routingHarness) fake.Behaviour {
	return func(h *routingHarness) fake.Behaviour { return backAfter(h, back, answers) }
}

// A provider that answers checks and no calls goes before the others once, and only for the
// seconds of the short first round. Then each line has its whole ring time in turn: line 1 is
// reached when it is back after minutes.
func TestALineThatOnlyAnswersChecksGoesBeforeOthersOnce(t *testing.T) {
	h := onlyChecks(t, silentForNow(3*time.Minute), nil)
	h.advance(serverSilence + time.Second)
	wantDials(t, h, "1 2 1 2")
	h.advance(serverSilence)
	wantDials(t, h, "1 2 1 2 1")
	h.advance(DefaultEmergencyRing - 2*time.Second)
	wantDials(t, h, "1 2 1 2 1")
	h.advance(15 * time.Second)
	before := strings.Fields(lineDials(h))
	h.advance(2 * time.Minute)
	if turns := len(strings.Fields(lineDials(h))) - len(before); turns < 3 || turns > 5 {
		t.Errorf("%d turns of 30 seconds in two minutes: %q", turns, lineDials(h))
	}
	h.advance(45 * time.Second)
	wantTalk(t, h, h.carrierA, "once it is back")
	h.overAndClean()
}

// Line 1 is up and slow: nothing comes back from it for longer than the short first round
// waits. When its provider answers a check, it keeps the call at its turn although line 2
// answers one too, and else it has the call again after seconds, with its whole ring time.
func TestALineThatIsSlowIsReachedBesideOneThatOnlyAnswersChecks(t *testing.T) {
	for name, tc := range map[string]struct {
		word   time.Duration
		checks bool
		dials  string
	}{
		"its provider answers checks": {5 * time.Second, true, "1 2 1"},
		"it answers no check either":  {20 * time.Second, false, "1 2 1 2 1"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, "1", "2")
			h.stopEngine()
			h.cfg.LineAnswers = func(_ context.Context, at string, _ bool) (bool, error) { return at == "trk-2" || tc.checks, nil }
			h.startEngine()
			h.settle()
			h.carrierA.SetNumber("112", fake.Behaviour{FirstWordAfter: tc.word, AnswerAfter: time.Second})
			h.carrierB.SetNumber("112", saysNothing)
			h.a1.Dial("112")
			h.advance(2*serverSilence + tc.word + 2*time.Second)
			if !tc.checks {
				h.advance(2*serverSilence + 2*time.Second)
			}
			wantDials(t, h, tc.dials)
			wantTalk(t, h, h.carrierA, "after its first word")
			h.overAndClean()
		})
	}
}

// Asterisk cannot say whether anything came back from the ringing line: the line keeps the
// call, whatever the other one's provider answers, and is left once Asterisk says it.
func TestALineIsNotLeftForAnotherWhileAsteriskCannotSay(t *testing.T) {
	var port *lineHooks
	h := onlyChecks(t, silentForNow(never), func(h *routingHarness) asterisk.Port {
		port = &lineHooks{Port: h.ast}
		return port
	})
	asked := false
	port.set(&port.heard, func(context.Context) error { asked = true; return errNoAnswer })
	h.advance(DefaultEmergencyRing / 2)
	if wantDials(t, h, "1 2 1"); !asked {
		t.Error("Asterisk was not asked")
	}
	port.set(&port.heard, nil)
	h.advance(quietAgain + time.Second)
	wantDials(t, h, "1 2 1 2")
	h.overAndClean()
}

// Asterisk answers questions and gives no answer to the hang-up of a line that is left for
// another: it is asked again, nobody is dialled beside the line, and the time the call has
// for its lines does not grow with each try.
func TestAHangupWithoutAnAnswerDoesNotStretchTheCall(t *testing.T) {
	var port *lineHooks
	h := onlyChecks(t, silentForNow(never), func(h *routingHarness) asterisk.Port {
		port = &lineHooks{Port: h.ast}
		return port
	})
	ends := func() (at time.Time) {
		if err := h.eng.Exec(t.Context(), func() { at = h.eng.calls["c1"].app.(*OutboundDial).whole.ends() }); err != nil {
			t.Fatal(err)
		}
		return at
	}
	tries := 0
	port.set(&port.hangup, func(context.Context) error { tries++; return errNoAnswer })
	h.advance(serverSilence + time.Second)
	before := ends()
	h.advance(4 * quietAgain)
	if wantDials(t, h, "1 2 1"); tries < 3 || !ends().Equal(before) {
		t.Errorf("after %d tries the time ends at %s, before that at %s", tries, ends(), before)
	}
	port.set(&port.hangup, nil)
	h.advance(quietAgain + time.Second)
	wantDials(t, h, "1 2 1 2")
	// Each line once more after that, not one time for each try
	if most := h.clk.Now().Add(4 * DefaultEmergencyRing); ends().After(most) {
		t.Errorf("the time ends at %s, want %s at most", ends(), most)
	}
	h.overAndClean()
}

// The server stops in the moment a line is left for another: its hang-up is out, and Asterisk
// has carried it out or not. The next server gives both lines their turn, one at a time.
func TestARestartAsALineIsLeftForAnother(t *testing.T) {
	for name, tc := range map[string]struct {
		carriedOut, behind bool // behind: the saved state does not know of the hang-up yet
	}{"the line is gone": {carriedOut: true}, "the line is gone, and that is not saved": {carriedOut: true, behind: true}, "the line is there": {}} {
		for back, line := range map[string]string{"line 1 is back": "1", "line 2 is back": "2"} {
			t.Run(name+", "+back, func(t *testing.T) {
				var port *lineHooks
				h := onlyChecks(t, silentForNow(never), func(h *routingHarness) asterisk.Port {
					port = &lineHooks{Port: h.ast}
					return port
				})
				out := make(chan struct{}, 1)
				h.advance(serverSilence)
				port.set(&port.hangup, holdsUntil(out, nil))
				before := snapshots(h)
				h.clk.Advance(ownFirst)
				<-out
				ringing := lineChannel(h, "1")
				h.restart(func() {
					h.cfg.Asterisk = h.ast
					if tc.behind {
						putSnapshots(h, before)
					}
					if tc.carriedOut {
						if err := h.ast.Hangup(context.Background(), ringing, asterisk.CauseNormal); err != nil {
							t.Fatal(err)
						}
					}
				})
				p := map[string]*fake.Phone{"1": h.carrierA, "2": h.carrierB}[line]
				p.SetNumber("112", answers)
				for range 3 * int(DefaultEmergencyRing/time.Second) {
					if h.advance(time.Second); h.carrierA.Calls()+h.carrierB.Calls() > 1 {
						t.Fatalf("two lines ring at once: %q", lineDials(h))
					}
				}
				wantTalk(t, h, p, "after the restart")
				h.overAndClean()
			})
		}
	}
}

// Line 3 rests: its provider answered a check, and Asterisk refused the line all the same.
// Line 1, silent at first, refuses the call at its turn. No line rings for the time it would
// have had, and line 3 is checked in that time too: it has the call once it is back.
func TestALineThatRestsIsCheckedWhileNoLineRings(t *testing.T) {
	h, third, _ := checkedHarness(t, "trk-2", "trk-3")
	from := h.clk.Now()
	var up atomic.Bool
	h.stopEngine()
	h.cfg.LineAnswers = func(_ context.Context, at string, _ bool) (bool, error) {
		out := h.clk.Now().Sub(from)
		if back := out >= 22*time.Second; at == "trk-3" && back {
			h.ast.Phone(at).SetOnline(true)
			up.Store(true)
			return true, nil
		}
		return at == "trk-3" && out < 15*time.Second, nil
	}
	h.startEngine()
	h.settle()
	h.carrierA.SetNumber("112", backAfter(h, 6*time.Second, refuses))
	h.carrierB.SetNumber("112", answers)
	third.SetNumber("112", answers)
	h.a1.Dial("112")
	h.advance(20 * time.Second)
	if dials := lineDials(h); !strings.HasPrefix(dials, "1 2 3 1 2 3") || h.a1.Calls() != 1 || h.carrierA.Calls() != 0 {
		t.Fatalf("the call does not wait, dialled %q", dials)
	}
	dials := lineDials(h)
	for range 90 {
		if h.advance(100 * time.Millisecond); up.Load() {
			break
		}
	}
	h.advance(lineOrderFor + 50*time.Millisecond)
	// At once, not with the next check of another line
	wantDials(t, h, dials+" 3")
	h.advance(2 * time.Second)
	wantTalk(t, h, third, "once it is back")
	h.overAndClean()
}

// A line that said anything is not left for another one before its ring time is over.
func TestALineThatSaidAnythingIsNotLeftForAnother(t *testing.T) {
	for name, says := range map[string]fake.Behaviour{
		"100 Trying": {RespondAfter: 25 * time.Second},
		"it rings":   rings,
	} {
		t.Run(name, func(t *testing.T) {
			h, _, l := checkedHarness(t)
			onlyLines(h, "1", "2")
			l.backAt("trk-2", 10*time.Second)
			h.carrierA.SetNumber("112", backAfter(h, serverSilence+time.Second, says))
			h.carrierB.SetNumber("112", backAfter(h, 10*time.Second, answers))
			h.a1.Dial("112")
			h.advance(2 * serverSilence)
			wantDials(t, h, "1 2 1")
			h.advance(DefaultEmergencyRing - time.Second)
			wantDials(t, h, "1 2 1")
			h.advance(4 * time.Second)
			wantTalk(t, h, h.carrierB, "after the ring time")
			h.overAndClean()
		})
	}
}

// The silent line answers as it is left for another one, and Asterisk did not hang it up: it
// has the caller, and nobody else is dialled.
func TestALineThatAnswersAsItIsLeftForAnother(t *testing.T) {
	h, _, l := checkedHarness(t)
	onlyLines(h, "1", "2")
	port := &lineHooks{Port: h.ast, silent: true}
	h.stopEngine()
	h.cfg.Asterisk = port
	h.startEngine()
	h.settle()
	l.away["trk-1"] = true
	l.backAt("trk-2", 10*time.Second)
	h.carrierA.SetNumber("112", saysNothing)
	h.carrierB.SetNumber("112", backAfter(h, 10*time.Second, answers))
	h.a1.Dial("112")
	h.advance(2*serverSilence - time.Second)
	h.carrierA.SetNumber("112", fake.Behaviour{RespondAfter: 3 * time.Second, AnswerAfter: time.Hour})
	h.advance(time.Second)
	wantDials(t, h, "1 2 1")
	leg := lineChannel(h, "1")
	h.ast.HoldEvents(leg)
	port.set(&port.hangup, func(context.Context) error {
		port.set(&port.hangup, nil)
		if !h.carrierA.Answer() {
			t.Error("line 1 has no call to answer")
		}
		h.ast.ReleaseEvents(leg)
		return errNoAnswer
	})
	h.advance(quietAgain + serverSilence)
	wantDials(t, h, "1 2 1")
	wantTalk(t, h, h.carrierA, "as it was left")
	h.overAndClean()
}

// A line's own provider answers a check while the line says nothing, and Asterisk gives
// no answer to the hang-up that would re-dial it. When the line then refuses the call,
// the call moves straight to the next line instead of re-dialling the refused line from
// a stale o.sooner. When the hang-up succeeds, the check-winning line is still dialled.
func TestAFailedDropSilentHangupDoesNotLeaveAStaleSoonerLine(t *testing.T) {
	t.Run("hangup fails", func(t *testing.T) {
		h, _, _ := checkedHarness(t)
		onlyLines(h, "1", "2")
		port := &lineHooks{Port: h.ast}
		h.stopEngine()
		h.cfg.Asterisk = port
		h.cfg.LineAnswers = func(_ context.Context, at string, _ bool) (bool, error) { return at == "trk-1", nil }
		h.startEngine()
		h.settle()
		h.carrierA.SetNumber("112", saysNothing)
		h.carrierB.SetNumber("112", saysNothing)
		h.a1.Dial("112")
		h.advance(2 * serverSilence)
		wantDials(t, h, "1 2 1")
		failed := false
		port.set(&port.hangup, func(context.Context) error {
			failed = true
			return errNoAnswer
		})
		h.advance(serverSilence + quietAgain + ownFirst + time.Second)
		if !failed {
			t.Fatal("dropSilent hangup was not attempted")
		}
		wantDials(t, h, "1 2 1")
		port.set(&port.hangup, nil)
		h.carrierA.SetNumber("112", refuses)
		h.carrierB.SetNumber("112", answers)
		h.carrierA.Refuse(asterisk.CauseCongestion)
		h.advance(2 * time.Second)
		wantDials(t, h, "1 2 1 2")
		wantTalk(t, h, h.carrierB, "after line 1 refused")
		h.overAndClean()
	})

	t.Run("ordinary hangup succeeds", func(t *testing.T) {
		h, _, _ := checkedHarness(t)
		onlyLines(h, "1", "2")
		h.stopEngine()
		h.cfg.LineAnswers = func(_ context.Context, at string, _ bool) (bool, error) { return at == "trk-1", nil }
		h.startEngine()
		h.settle()
		h.carrierA.SetNumber("112", saysNothing)
		h.carrierB.SetNumber("112", saysNothing)
		h.a1.Dial("112")
		h.advance(2 * serverSilence)
		wantDials(t, h, "1 2 1")
		h.carrierA.SetNumber("112", answers)
		h.advance(serverSilence + quietAgain + ownFirst + 2*time.Second)
		wantDials(t, h, "1 2 1 1")
		wantTalk(t, h, h.carrierA, "after re-dialling on check")
		h.overAndClean()
	})
}
