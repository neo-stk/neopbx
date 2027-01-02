package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The providers of both lines answer checks and take no call. The caller hears the
// announcement after a time, and not the ringing tone for as long as they wait.
func TestAnEmergencyCallNobodyTakesEnds(t *testing.T) {
	for name, does := range map[string]fake.Behaviour{"they say nothing": saysNothing, "one rings now and then": rings} {
		t.Run(name, func(t *testing.T) {
			last := DefaultEmergencyRing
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
			if !does.Unreachable {
				last = h.eng.cfg.OutboundRingTimeout
			}
			h.advance(20*time.Second + last + 15*time.Second)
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

// longRoute is three lines, each with a second server, that do on 112 what does says.
func longRoute(t *testing.T, does map[string]fake.Behaviour) *routingHarness {
	t.Helper()
	h, _, _ := checkedHarness(t)
	for _, id := range []string{"1", "2", "3"} {
		line := h.r.Trunks[id]
		line.Second = true
		h.r.Trunks[id] = line
		h.ast.AddPhone("trk-"+id+SecondServerSuffix, asterisk.Party{}, fake.Behaviour{})
		for _, server := range []string{"", SecondServerSuffix} {
			h.ast.Phone("trk-"+id+server).SetNumber("112", does[id])
		}
	}
	return h
}

// The emergency service rings, or plays that all its lines are busy, and answers late. On a long
// route each server rings for the ring time per line only, so before the call ends the one that
// rang last does so for the outbound ring time.
func TestAnEmergencyServiceThatAnswersLateHasTheCallOnALongRoute(t *testing.T) {
	for name, does := range map[string]fake.Behaviour{
		"rings for 45 seconds":  {AnswerAfter: 45 * time.Second},
		"plays for 110 seconds": {Progress: true, AnswerAfter: 110 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			h := longRoute(t, map[string]fake.Behaviour{"1": does, "2": saysNothing, "3": saysNothing})
			h.a1.Dial("112")
			service := []*fake.Phone{h.carrierA, h.ast.Phone("trk-1" + SecondServerSuffix)}
			for range 60 {
				if h.advance(10 * time.Second); h.a1.TalksTo(service[0]) || h.a1.TalksTo(service[1]) {
					h.overAndClean()
					return
				}
			}
			t.Errorf("the emergency service does not have the call: %q", lineDials(h))
		})
	}
}

// The line that rings as the time is over goes on ringing, and the caller keeps their place there.
// When a line rests that was not dialled by its address yet, that comes first as before, and then
// the call goes back to the one that rang.
func TestALineThatRingsAsTheTimeIsOverRingsOn(t *testing.T) {
	for name, tc := range map[string]struct {
		rests bool
		dials string
	}{
		"nothing else is left": {dials: "1"},
		"another line rests":   {rests: true, dials: "1 1"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			line := h.r.Trunks["2"]
			line.Address = "sip:203.0.113.20:5060"
			h.r.Trunks["2"] = line
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 100 * time.Second})
			h.carrierB.SetNumber("112", saysNothing)
			h.a1.Dial("112")
			h.settle()
			if err := h.eng.Exec(t.Context(), func() {
				o := h.eng.calls["c1"].app.(*OutboundDial)
				o.until = h.clk.Now().Add(20 * time.Second)
				if tc.rests {
					o.resting = append(o.resting, o.d.Trunks[1])
				}
			}); err != nil {
				t.Fatal(err)
			}
			h.advance(DefaultEmergencyRing + 105*time.Second + time.Minute)
			wantDials(t, h, tc.dials)
			if got := strings.Count(strings.Join(h.ast.Actions(), "\n"), "sip:112@203.0.113.20"); got != 0 != tc.rests {
				t.Errorf("line 2 was dialled by its address %d times", got)
			}
			wantTalk(t, h, h.carrierA, "after its two minutes")
			h.overAndClean()
		})
	}
}

// Nobody answers there either: the line has its two minutes once, and the call ends.
func TestTheLineThatRingsLastDoesSoOnce(t *testing.T) {
	h := longRoute(t, map[string]fake.Behaviour{"1": rings, "2": saysNothing, "3": saysNothing})
	h.a1.Dial("112")
	h.settle()
	for began := h.clk.Now(); h.a1.Calls() == 1; h.advance(time.Second) {
		if h.clk.Now().Sub(began) > 10*time.Minute {
			t.Fatalf("the call goes on: %q", lineDials(h))
		}
	}
	h.assertClean()
}
