package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// strayOn makes a channel of the call no saved state names, on an endpoint.
func strayOn(t *testing.T, h *routingHarness, id asterisk.ChannelID, endpoint string) {
	t.Helper()
	if _, err := h.ast.Originate(context.Background(), asterisk.OriginateRequest{ID: id, Endpoint: "PJSIP/" + endpoint,
		AppArgs: []string{"leg", "c1"}, Variables: map[string]string{EmergencyVar: "c1:callee"}}); err != nil {
		t.Fatal(err)
	}
	for h.ast.Pending() > 0 {
		<-h.ast.Events()
	}
}

// The server stops before it saved anything of an emergency call: the next one finds
// only the marks on its channels. The caller reaches a line as without the restart.
func TestAnEmergencyCallWithoutASavedStateGoesOn(t *testing.T) {
	for name, tc := range map[string]struct {
		lines          []string
		between, after func(h *routingHarness)
		dials          string
		second         bool // line 2 has the call in the end
	}{
		"its line fails while no server runs": {lines: []string{"1", "2"}, dials: "1 1 2", second: true,
			between: func(h *routingHarness) {
				h.carrierA.Refuse(asterisk.CauseCongestion)
				h.carrierA.SetNumber("112", refuses)
			}},
		"its only line does": {lines: []string{"1"}, dials: "1 1",
			between: func(h *routingHarness) { h.carrierA.Refuse(asterisk.CauseCongestion) }},
		"its line fails after the restart": {lines: []string{"1", "2"}, dials: "1 2", second: true,
			after: func(h *routingHarness) { h.carrierA.Refuse(asterisk.CauseCongestion) }},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, tc.lines...)
			h.carrierA.SetNumber("112", rings)
			h.carrierB.SetNumber("112", answers)
			h.a1.Dial("112")
			h.settle()
			h.restart(func() {
				putSnapshots(h, nil)
				h.carrierA.SetNumber("112", answers)
				if tc.between != nil {
					tc.between(h)
				}
			})
			if tc.after != nil {
				tc.after(h)
			}
			h.advance(5 * time.Second)
			line := h.carrierA
			if tc.second {
				line = h.carrierB
			}
			wantDials(t, h, tc.dials)
			wantTalk(t, h, line, "after the restart")
			h.overAndClean()
		})
	}
}

// Nobody calls the emergency service again after it has hung up, although nothing is
// saved of the call: the caller was connected.
func TestACallThatWasConnectedIsNotDialledAgain(t *testing.T) {
	for name, saved := range map[string]bool{"nothing is saved": false, "its state is saved": true} {
		for when, after := range map[string]bool{", while no server runs": false, ", after the restart": true} {
			t.Run(name+when, func(t *testing.T) {
				h, _, _ := checkedHarness(t)
				onlyLines(h, "1", "2")
				h.carrierA.SetNumber("112", answers)
				h.a1.Dial("112")
				h.advance(2 * time.Second)
				wantTalk(t, h, h.carrierA, "before the restart")
				h.restart(func() {
					if !saved {
						putSnapshots(h, nil)
					}
					if !after {
						h.carrierA.HangUp()
					}
				})
				if after {
					h.advance(time.Second)
					h.carrierA.HangUp()
				}
				h.advance(emergencyPairWait + 5*time.Second)
				if wantDials(t, h, "1"); h.a1.Calls() != 0 {
					t.Errorf("the caller waits for nobody: %v", h.ast.Leftovers())
				}
				h.assertClean()
			})
		}
	}
}

// Two lines of the call are up over two restarts, one of them with the caller's location.
// Each keeps what was saved of it: when the line refuses the call with the location, it
// gets it again without.
func TestTheLocationStaysWithItsLineOverTwoRestarts(t *testing.T) {
	for name, tc := range map[string]struct {
		older, newer string
	}{
		"the newer line has it": {older: "2", newer: "1-loc"},
		"the older line has it": {older: "1-loc", newer: "2"},
	} {
		t.Run(name, func(t *testing.T) {
			h, loc := locationHarness(t)
			for _, p := range []*fake.Phone{loc, h.carrierB} {
				p.SetNumber("112", rings)
			}
			h.carrierA.SetNumber("112", answers)
			h.a1.Dial("112")
			h.settle()
			h.restart(func() {
				loc.Refuse(asterisk.CauseCongestion)
				strayOn(t, h, "c1-8", "112@trk-"+tc.older)
				strayOn(t, h, "c1-9", "112@trk-"+tc.newer)
			})
			h.restart(nil)
			if loc.Calls() != 1 || h.carrierB.Calls() != 1 {
				t.Fatalf("line 1 has %d calls, line 2 %d", loc.Calls(), h.carrierB.Calls())
			}
			loc.Refuse(asterisk.CauseCongestion)
			h.settle()
			h.carrierB.Refuse(asterisk.CauseCongestion)
			h.advance(5 * time.Second)
			wantTalk(t, h, h.carrierA, "without the location")
			h.overAndClean()
		})
	}
}

// One line of two goes, and the server restarts once more: what is saved is that of the
// line that rings, so it does not get the call again for a location it never had.
func TestTheLineThatIsLeftIsNotTakenForTheOther(t *testing.T) {
	h, loc := locationHarness(t)
	loc.SetNumber("112", rings)
	h.carrierB.SetNumber("112", rings)
	h.carrierA.SetNumber("112", answers)
	h.a1.Dial("112")
	h.settle()
	h.restart(func() { strayLegOn(t, h, "2") })
	loc.Refuse(asterisk.CauseCongestion)
	h.settle()
	h.restart(nil)
	h.carrierB.Refuse(asterisk.CauseCongestion)
	h.advance(5 * time.Second)
	wantDials(t, h, "1-loc 2 1")
	wantTalk(t, h, h.carrierA, "without the location")
	h.overAndClean()
}

// A phone rings for an emergency call that was handed on, nothing of the call is saved,
// and Asterisk tells only later whose the phone is: it rings on, and its answer connects.
func TestAPhoneWhoseMarkIsToldLateRingsOn(t *testing.T) {
	h := silentHarness(t, time.Hour)
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(func() {
		putSnapshots(h, nil)
		strayOn(t, h, "c1-9", "dev-b1")
		h.ast.FailVariableReads("c1-9", forGood)
	})
	h.advance(emergencyPairWait + time.Second)
	h.ast.FailVariableReads("c1-9", 0)
	h.advance(2 * recheckEvery)
	if !h.b1.Ringing() || h.carrierA.Calls() != 1 {
		t.Fatalf("the phone rings: %v, line 1 has %d calls", h.b1.Ringing(), h.carrierA.Calls())
	}
	h.b1.Answer()
	h.advance(time.Second)
	if !h.a1.TalksTo(h.b1) || h.carrierA.Calls() != 0 {
		t.Fatalf("a1 talks to the phone: %v, line 1 has %d calls", h.a1.TalksTo(h.b1), h.carrierA.Calls())
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// Two lines ring with the caller's location, and both refuse it: each gets the call again
// without.
func TestTwoLinesThatRefuseTheLocationGetTheCallWithout(t *testing.T) {
	h, first := locationHarness(t)
	line := h.r.Trunks["2"]
	line.SendsLocation = true
	h.r.Trunks["2"] = line
	second := h.ast.AddPhone("trk-2"+LocationSuffix, asterisk.Party{}, rings)
	for _, p := range []*fake.Phone{first, second} {
		p.SetNumber("112", rings)
	}
	h.carrierA.SetNumber("112", answers)
	h.carrierB.SetNumber("112", refuses)
	h.a1.Dial("112")
	h.settle()
	h.restart(func() { strayOn(t, h, "c1-9", "112@trk-2-loc") })
	first.Refuse(asterisk.CauseCongestion)
	h.settle()
	second.Refuse(asterisk.CauseCongestion)
	h.advance(5 * time.Second)
	wantDials(t, h, "1-loc 2-loc 2 1")
	wantTalk(t, h, h.carrierA, "without the location")
	h.overAndClean()
}

// The first of two lines that ring goes, and its second server is still to try: it gets
// the call once the other line is gone too, also after another restart.
func TestTheSecondServerOfALineThatWentIsStillTried(t *testing.T) {
	for name, again := range map[string]bool{"with the same server": false, "after another restart": true} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, "1", "2")
			second := secondServerOf(h, "1")
			second.SetNumber("112", answers)
			h.carrierA.SetNumber("112", rings)
			h.carrierB.SetNumber("112", rings)
			h.a1.Dial("112")
			h.settle()
			h.restart(func() { strayLegOn(t, h, "2") })
			h.carrierA.Refuse(asterisk.CauseCongestion)
			h.settle()
			if again {
				h.restart(nil)
			}
			h.carrierB.Refuse(asterisk.CauseCongestion)
			h.advance(5 * time.Second)
			wantDials(t, h, "1 2 1-2")
			wantTalk(t, h, second, "after both lines")
			h.overAndClean()
		})
	}
}

// The saved state says that the line rings, but it had answered: the two talked, and the
// emergency service hung up while no server ran. The next server ends the call, and dials
// neither the next line nor the same one again. So it does when the caller was up before,
// as after a menu.
func TestACallWhoseTalkWasNotSavedEnds(t *testing.T) {
	for name, tc := range map[string]struct {
		lines  []string
		upthen bool // the caller was up before the line answered
		unread bool // Asterisk tells of the line only later that it is gone
		saved  bool
	}{
		"another line is left":             {lines: []string{"1", "2"}, saved: true},
		"the only line":                    {lines: []string{"1"}, saved: true},
		"the line is told late":            {lines: []string{"1", "2"}, saved: true, unread: true},
		"the caller was up before":         {lines: []string{"1", "2"}, saved: true, upthen: true},
		"the caller was up, nothing saved": {lines: []string{"1", "2"}, upthen: true},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, tc.lines...)
			h.carrierA.SetNumber("112", rings)
			h.carrierB.SetNumber("112", answers)
			dialsUp(t, h, tc.upthen)
			rang := snapshots(h)
			h.carrierA.Answer()
			h.advance(2 * time.Second)
			wantTalk(t, h, h.carrierA, "before the restart")
			line := lineChannel(h, "1")
			h.restart(func() {
				if !tc.saved {
					rang = nil
				}
				putSnapshots(h, rang)
				h.carrierA.HangUp()
				if tc.unread {
					h.ast.FailChannelReads(line, 1)
				}
			})
			h.advance(2*emergencyPairWait + 5*time.Second)
			if wantDials(t, h, "1"); h.a1.Calls() != 0 {
				t.Errorf("the caller waits for nobody: %v", h.ast.Leftovers())
			}
			h.assertClean()
		})
	}
}

// dialsUp has a1 dial 112 until the line rings, with up as a caller who is up already.
func dialsUp(t *testing.T, h *routingHarness, up bool) {
	t.Helper()
	h.a1.Dial("112")
	h.settle()
	if up {
		if err := h.ast.Answer(t.Context(), dialler(h)); err != nil {
			t.Fatal(err)
		}
		h.settle()
		h.advance(time.Second)
	}
}

// A caller who was up before and never connected, as after a menu, reaches the next line
// as one who hears the ringing tone.
func TestACallerWhoWasUpAndNotConnectedGoesOn(t *testing.T) {
	for name, tc := range map[string]struct {
		lines []string
		saved bool
		dials string
	}{
		"the only line went unseen":              {lines: []string{"1"}, saved: true, dials: "1 1"},
		"nothing is saved":                       {lines: []string{"1", "2"}, dials: "1 1 2"},
		"nothing is saved, and the line refuses": {lines: []string{"1"}, dials: "1 1"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, tc.lines...)
			h.carrierA.SetNumber("112", rings)
			h.carrierB.SetNumber("112", answers)
			dialsUp(t, h, true)
			h.restart(func() {
				if !tc.saved {
					putSnapshots(h, nil)
				}
				h.carrierA.Refuse(asterisk.CauseCongestion)
				h.carrierA.SetNumber("112", map[bool]fake.Behaviour{true: answers, false: refuses}[tc.saved])
			})
			h.advance(5 * time.Second)
			if wantDials(t, h, tc.dials); len(tc.lines) == 2 || tc.saved {
				h.a1.HangUp()
			}
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// Asterisk does not tell the state of a call that was handed on, and a phone answers. Only
// a line may go for a hang-up from before its answer: when Asterisk ends the phone's call,
// as for one that is gone, the call is over, and the emergency service is not dialled.
func TestAPhoneThatAnswersACallWhoseStateIsNotToldEndsItToo(t *testing.T) {
	h := silentHarness(t, time.Hour)
	h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Hour})
	h.restart(func() {
		strayOn(t, h, "c1-9", "dev-b1")
		h.carrierA.Refuse(asterisk.CauseCongestion)
		h.ast.Stall("get global variable", forGood)
	})
	h.advance(emergencyPairWait + 2*time.Second)
	h.b1.Answer()
	h.advance(2 * time.Second)
	wantTalk(t, h, h.b1, "after the answer")
	dials := lineDials(h)
	hangsUpLate(t, h, "c1-9")
	h.advance(5 * time.Second)
	h.ast.Stall("get global variable", -forGood)
	h.advance(time.Minute)
	if wantDials(t, h, dials); h.a1.Calls() != 0 {
		t.Errorf("the caller waits for nobody: %v", h.ast.Leftovers())
	}
}

// Nothing comes back from the only line to a call with the location, and it refuses the
// one without: it is not dialled a third time.
func TestALineThatRefusesTheCallWithoutTheLocationIsNotDialledAgain(t *testing.T) {
	h, loc := locationHarness(t)
	loc.SetNumber("112", fake.Behaviour{Unreachable: true, UnreachableAfter: time.Hour})
	h.carrierA.SetNumber("112", refuses)
	h.carrierB.SetNumber("112", refuses)
	h.a1.Dial("112")
	h.advance(locationSilence + 5*time.Second)
	wantDials(t, h, "1-loc 1 2")
	h.advance(time.Minute)
	h.assertClean()
}

// The hang-up of line 1 is out when it answers, and the talk is not saved. The next server
// connects the two from the state that says "rings". When Asterisk carries the old hang-up
// out after all, the call goes on with line 2: this server saw that nobody else hung up.
func TestAnOldHangupAfterATalkThatWasNotSavedDoesNotEndTheCall(t *testing.T) {
	h, line := leftAsItAnswers(t)
	h.settle()
	rang := snapshots(h)
	h.carrierA.Answer()
	h.settle()
	wantTalk(t, h, h.carrierA, "before the restart")
	h.restart(func() { putSnapshots(h, rang) })
	wantTalk(t, h, h.carrierA, "after the restart")
	hangsUpLate(t, h, line)
	h.advance(2 * time.Second)
	if wantDials(t, h, "1 2"); h.a1.Calls() != 1 {
		t.Fatalf("the caller was cut off: %+v", h.call("c1"))
	}
	h.carrierB.Answer()
	h.settle()
	wantTalk(t, h, h.carrierB, "after the hang-up")
	h.overAndClean()
}

// The same when Asterisk carries it out while no server runs: within half a minute the call
// goes on, as after a talk that was saved. A line that goes later was hung up by the
// emergency service, and nobody is dialled.
func TestAnOldHangupDuringARestartAfterATalkThatWasNotSaved(t *testing.T) {
	for away, dials := range map[time.Duration]string{0: "1 2", hangupReadFor - 2*time.Second: "1 2", hangupReadFor: "1"} {
		t.Run(away.String(), func(t *testing.T) {
			h, line := leftAsItAnswers(t)
			h.settle()
			rang := snapshots(h)
			h.carrierA.Answer()
			h.settle()
			wantTalk(t, h, h.carrierA, "before the restart")
			h.restart(func() {
				putSnapshots(h, rang)
				h.clk.Advance(away)
				hangsUpLate(t, h, line)
			})
			h.advance(2 * time.Second)
			wantDials(t, h, dials)
			if dials == "1" {
				h.advance(2 * emergencyPairWait)
				if h.a1.Calls() != 0 {
					t.Errorf("the caller waits for nobody: %v", h.ast.Leftovers())
				}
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

// The caller was up before, the line answered while no server ran, and the next one connects
// them. That talk is not saved either, and the emergency service hangs up during a second
// restart: the mark on the caller says that they were connected, and nobody is dialled.
func TestATakeoverThatConnectsMarksTheCaller(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1", "2")
	h.carrierA.SetNumber("112", rings)
	h.carrierB.SetNumber("112", answers)
	dialsUp(t, h, true)
	rang := snapshots(h)
	h.restart(func() { h.carrierA.Answer() })
	h.advance(2 * time.Second)
	wantTalk(t, h, h.carrierA, "after the first restart")
	h.restart(func() {
		putSnapshots(h, rang)
		h.carrierA.HangUp()
	})
	h.advance(2*emergencyPairWait + 5*time.Second)
	if wantDials(t, h, "1"); h.a1.Calls() != 0 {
		t.Errorf("the caller waits for nobody: %v", h.ast.Leftovers())
	}
	h.assertClean()
}

// Two lines ring in the saved state, and a hang-up from before was out for one of them. The
// other one answered, and that talk was not saved: when its line is gone too, nobody knows
// that an old hang-up ended it. The emergency service hung up, and nobody is dialled.
func TestAnOldHangupOfAnotherLineDoesNotGoOnWithTheCall(t *testing.T) {
	for _, old := range []string{"1", "2"} {
		t.Run("line "+old, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			lines := map[string]*fake.Phone{"1": h.carrierA, "2": h.carrierB}
			for _, p := range lines {
				p.SetNumber("112", rings)
			}
			h.a1.Dial("112")
			h.settle()
			h.restart(func() { strayLegOn(t, h, "2") })
			// The next server saves it once it knows both
			h.advance(recheckEvery)
			rang := snapshots(h)
			other := lines[map[string]string{"1": "2", "2": "1"}[old]]
			other.Answer()
			h.settle()
			wantTalk(t, h, other, "before the restart")
			dials := lineDials(h)
			h.restart(func() {
				putSnapshots(h, rang)
				named := 0
				editSnapshots(t, h, func(m map[string]any) {
					for _, l := range m["legs"].([]any) {
						if leg := l.(map[string]any); leg["trunk"] != nil && leg["trunk"] != "" {
							if named++; leg["trunk"] == old {
								leg["hangup_at"] = h.clk.Now()
							}
						}
					}
				})
				if named < 2 {
					t.Fatalf("the saved state has %d line legs", named)
				}
				other.HangUp()
			})
			h.advance(2*emergencyPairWait + 5*time.Second)
			if wantDials(t, h, dials); h.a1.Calls() != 0 {
				t.Errorf("the caller waits for nobody: %v", h.ast.Leftovers())
			}
			h.assertClean()
		})
	}
}

// Somebody dials an emergency number as the server stops, before it marked their call: the
// next one places it (#3216). With a line on its way that may be theirs it does not, nor for
// any other number.
func TestACallTheServerBeforeNeverMarkedIsPlaced(t *testing.T) {
	for name, tc := range map[string]struct {
		number string
		stray  bool
		calls  int
	}{
		"an emergency number":             {number: "112", calls: 1},
		"beside a line of nobody's":       {number: "112", stray: true},
		"a number that is no emergency's": {number: "030123456"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRoutingHarness(t)
			onlyLines(h, "1", "2")
			h.carrierA.SetNumber(tc.number, answers)
			h.carrierB.SetNumber("112", rings)
			h.restart(func() {
				h.a1.Dial(tc.number)
				for h.ast.Pending() > 0 {
					<-h.ast.Events()
				}
				if tc.stray {
					strayOn(t, h, "c1-9", "112@trk-2")
				}
			})
			h.advance(time.Second)
			if n := h.carrierA.Calls(); n != tc.calls {
				t.Fatalf("line 1 has %d calls, want %d", n, tc.calls)
			}
			if tc.calls == 1 {
				wantTalk(t, h, h.carrierA, "after the restart")
				h.overAndClean()
			}
		})
	}
}

// The server is killed as it asks Asterisk to dial a line, and nothing comes back from the
// provider: the next one does not wait for a line that may never have been dialled. The
// call goes to the next line, or to the same one again when there is no other (#3216).
func TestALineThatWasMaybeNeverDialledIsLeft(t *testing.T) {
	for name, tc := range map[string]struct {
		lines []string
		dials string
	}{
		"with another line": {lines: []string{"1", "2"}, dials: "1 2"},
		"the only line":     {lines: []string{"1"}, dials: "1 1"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, tc.lines...)
			h.carrierA.SetNumber("112", saysNothing)
			h.carrierB.SetNumber("112", answers)
			h.a1.Dial("112")
			h.settle()
			h.restart(func() {
				putSnapshots(h, nil)
				h.carrierA.SetNumber("112", answers)
			})
			wantDials(t, h, "1")
			h.advance(serverSilence + 3*time.Second)
			wantDials(t, h, tc.dials)
			line := h.carrierB
			if len(tc.lines) == 1 {
				line = h.carrierA
			}
			wantTalk(t, h, line, "after the restart")
			h.overAndClean()
		})
	}
}

// Somebody who was answered already, by a menu say, and whom nobody marked is not a caller
// the former server had no time for: nothing is dialled for them (#3216).
func TestOnlyACallerNobodyAnsweredIsPlacedAgain(t *testing.T) {
	h := newRoutingHarness(t)
	onlyLines(h, "1")
	h.carrierA.SetNumber("112", answers)
	h.restart(func() {
		id := h.a1.Dial("112")
		if err := h.ast.Answer(context.Background(), id); err != nil {
			t.Fatal(err)
		}
		for h.ast.Pending() > 0 {
			<-h.ast.Events()
		}
	})
	h.advance(2 * time.Second)
	wantDials(t, h, "")
}
