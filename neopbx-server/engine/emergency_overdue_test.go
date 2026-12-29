package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The providers of both lines answer checks and take no call. The caller hears the
// announcement after a time, and not the ringing tone for as long as they wait.
func TestAnEmergencyCallNobodyTakesEnds(t *testing.T) {
	for name, does := range map[string]fake.Behaviour{"they say nothing": saysNothing, "one rings now and then": rings} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, "1", "2")
			h.carrierA.SetNumber("112", saysNothing)
			h.carrierB.SetNumber("112", saysNothing)
			h.a1.Dial("112")
			// Two lines have 30 and 30, 30 and 32, and 120 seconds, and 8 each on top
			const most = 258 * time.Second
			h.advance(most - 20*time.Second)
			if h.a1.Calls() != 1 {
				t.Fatalf("the call ended early: %q", lineDials(h))
			}
			h.carrierA.SetNumber("112", does)
			h.carrierB.SetNumber("112", does)
			h.advance(20*time.Second + DefaultEmergencyRing + 15*time.Second)
			if h.a1.Calls() != 0 {
				t.Errorf("the call goes on: %q", lineDials(h))
			}
			if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed {
				t.Errorf("the call ended as %s, want the end with the announcement", rec.Outcome)
			}
			h.assertClean()
		})
	}
}

// A line that answers a moment before the time is over has the call, also after it.
func TestALineThatRingsAsTheTimeIsOverKeepsItsRingTime(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1", "2")
	late := fake.Behaviour{AnswerAfter: 20 * time.Second}
	h.carrierA.SetNumber("112", saysNothing)
	h.carrierB.SetNumber("112", saysNothing)
	h.a1.Dial("112")
	h.advance(225 * time.Second)
	h.carrierA.SetNumber("112", late)
	h.carrierB.SetNumber("112", late)
	h.advance(50 * time.Second)
	if !h.a1.TalksTo(h.carrierA) && !h.a1.TalksTo(h.carrierB) {
		t.Errorf("nobody has the call, dialled %q", lineDials(h))
	}
	h.overAndClean()
}

// Each line of a long route has its whole turn, however long that takes.
func TestEveryLineOfALongRouteHasItsTurn(t *testing.T) {
	h, _, _ := checkedHarness(t)
	h.eng.cfg.LineAnswers = func(context.Context, string, bool) (bool, error) { return false, nil }
	o := newEmergencyDial(Decision{Kind: DecideEmergency, Number: "112", Trunks: make([]TrunkChoice, 20)}, Extension{}, Device{})
	for i := range o.d.Trunks {
		o.d.Trunks[i].TrunkID = "1"
	}
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		if most, want := o.mostTime(h.eng.calls["c1"]), 20*(DefaultEmergencyRing+connectSilence); most != want {
			t.Errorf("twenty lines have %s, want %s", most, want)
		}
	}); err != nil {
		t.Fatal(err)
	}
	h.overAndClean()
}

// The last line rings for two minutes and nobody answers. Before the call ends, a line Asterisk
// refused has its try by address: its provider takes the call.
func TestARefusedLineIsDialledByItsAddressAfterTheLastOneRang(t *testing.T) {
	h, _, l := checkedHarness(t, "trk-1")
	onlyLines(h, "1", "2")
	line := h.r.Trunks["1"]
	line.Address = "sip:203.0.113.10:5060"
	h.r.Trunks["1"] = line
	l.away["trk-1"] = true
	h.carrierA.SetNumber("112", answers)
	h.carrierB.SetNumber("112", rings)
	h.a1.Dial("112")
	h.advance(h.eng.cfg.OutboundRingTimeout - 5*time.Second)
	if h.carrierB.Calls() != 1 {
		t.Fatalf("line 2 does not ring: %q", lineDials(h))
	}
	h.advance(60 * time.Second)
	wantTalk(t, h, h.carrierA, "by its address")
	h.overAndClean()
}
