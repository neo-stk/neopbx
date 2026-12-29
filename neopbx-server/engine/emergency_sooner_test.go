package engine

import (
	"context"
	"strings"
	"testing"
	"time"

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
		refused     bool
	}{
		"the next line":             {line: "2", dials: "1 2 3 1 2", after: 5 * time.Second},
		"the last line":             {line: "3", dials: "1 2 3 1 3", after: 5 * time.Second},
		"a line that was refused":   {line: "3", dials: "1 2 3 1 3", after: 5 * time.Second, refused: true},
		"the line that rings":       {line: "1", dials: "1 2 3 1 1", after: 8 * time.Second},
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
			h.advance(tc.after + quietAgain + 2*time.Second)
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

// A provider that answers checks and no calls goes before the others twice at most. Then each
// line has its whole ring time in turn, for as long as the caller waits: line 1 is reached
// when it is back after minutes.
func TestALineThatOnlyAnswersChecksGoesBeforeOthersTwice(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1", "2")
	h.stopEngine()
	h.cfg.LineAnswers = func(_ context.Context, at string, _ bool) (bool, error) { return at == "trk-2", nil }
	h.startEngine()
	h.settle()
	h.carrierA.SetNumber("112", backAfter(h, 10*time.Minute, answers))
	h.carrierB.SetNumber("112", backAfter(h, never, answers))
	h.a1.Dial("112")
	h.advance(time.Minute)
	before := strings.Fields(lineDials(h))
	h.advance(4 * time.Minute)
	if turns := len(strings.Fields(lineDials(h))) - len(before); turns < 7 || turns > 9 {
		t.Errorf("%d turns of 30 seconds in four minutes: %q", turns, lineDials(h))
	}
	h.advance(6*time.Minute + 5*time.Second)
	wantTalk(t, h, h.carrierA, "once it is back")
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
