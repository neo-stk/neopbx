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
