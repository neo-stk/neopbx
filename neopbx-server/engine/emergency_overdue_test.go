package engine

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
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
			h.advance(twoLines - 20*time.Second)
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

// twoLines is how long a call goes on over two lines from which nobody takes it, with the
// default ring times: 30 and 30, 30 and 32, and 120 seconds, and 8 each on top.
const twoLines = 258 * time.Second

// overdueHarness is an emergency call with two lines that have an address. Their providers
// say nothing, and answer the checks that checks lets them answer.
func overdueHarness(t *testing.T, checks func(endpoint string) bool) *routingHarness {
	t.Helper()
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1", "2")
	for id, address := range map[string]string{"1": "sip:203.0.113.10:5060", "2": "sip:203.0.113.11:5060"} {
		line := h.r.Trunks[id]
		line.Address = address
		h.r.Trunks[id] = line
	}
	h.stopEngine()
	h.cfg.LineAnswers = func(_ context.Context, at string, _ bool) (bool, error) { return checks(at), nil }
	h.startEngine()
	h.settle()
	h.carrierA.SetNumber("112", saysNothing)
	h.carrierB.SetNumber("112", saysNothing)
	h.a1.Dial("112")
	h.settle()
	return h
}

// byAddress lists the lines that were dialled by their address.
func byAddress(h *routingHarness) (lines []string) {
	for _, a := range h.ast.Actions() {
		if _, at, ok := strings.Cut(a, "PJSIP/trk-"); ok && strings.HasPrefix(a, "originate ") {
			if line, _, ok := strings.Cut(at, "/sip:"); ok {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

func always(string) bool { return true }

// One line has its turn as the time is over, and the other one, whose provider answers checks,
// would have been next. It has one try by address before the call ends, and the call when it
// takes it then.
func TestASilentLineHasItsTryByAddressWhenTheTimeIsOver(t *testing.T) {
	for name, takes := range map[string]bool{"one takes the call": true, "none does": false} {
		t.Run(name, func(t *testing.T) {
			h := overdueHarness(t, always)
			h.advance(twoLines - time.Second)
			if by := byAddress(h); len(by) != 0 {
				t.Fatalf("dialled by address before the time was over: %q", by)
			}
			waits, line := h.carrierA, "1"
			if h.carrierA.Calls() > 0 {
				waits, line = h.carrierB, "2"
			}
			if takes {
				waits.SetNumber("112", answers)
			}
			h.advance(DefaultEmergencyRing + 3*connectSilence)
			if takes {
				wantTalk(t, h, waits, "by its address")
				h.overAndClean()
				return
			}
			if by := byAddress(h); !slices.Equal(by, []string{line}) || h.a1.Calls() != 0 {
				t.Errorf("dialled by address %q, want line %s once; the caller has %d calls", by, line, h.a1.Calls())
			}
			h.assertClean()
		})
	}
}

// A line that rings at its try by address has the ring time per line, not two minutes: the
// caller has waited for long.
func TestATryByAddressRingsForTheRingTime(t *testing.T) {
	h := overdueHarness(t, always)
	h.advance(twoLines - time.Second)
	for range 40 {
		if len(byAddress(h)) > 0 {
			break
		}
		h.advance(time.Second)
		h.carrierA.SetNumber("112", rings)
		h.carrierB.SetNumber("112", rings)
	}
	h.advance(DefaultEmergencyRing - 2*time.Second)
	if h.carrierA.Calls()+h.carrierB.Calls() != 1 {
		t.Fatalf("the try does not ring for the ring time: %q", byAddress(h))
	}
	h.advance(4 * time.Second)
	if h.a1.Calls() != 0 {
		t.Error("the try rings on")
	}
	h.advance(time.Minute)
	h.assertClean()
}

// Nobody is checked any more once the time is over, while the last line still rings.
func TestTheChecksStopWhenTheTimeIsOver(t *testing.T) {
	var asked atomic.Int64
	h := overdueHarness(t, func(string) bool { asked.Add(1); return true })
	h.advance(time.Minute)
	// The time is over two seconds after a line was dialled for its whole ring time
	for before := lineDials(h); lineDials(h) == before; {
		h.advance(time.Second)
	}
	if err := h.eng.Exec(t.Context(), func() {
		h.eng.calls["c1"].app.(*OutboundDial).until = h.clk.Now().Add(2 * time.Second)
	}); err != nil {
		t.Fatal(err)
	}
	before := asked.Load()
	h.advance(connectSilence)
	now := asked.Load()
	if before == 0 {
		t.Fatal("no line was checked before the time was over")
	}
	h.advance(DefaultEmergencyRing - connectSilence - 2*time.Second)
	if h.a1.Calls() != 1 || h.carrierA.Calls()+h.carrierB.Calls() != 1 {
		t.Fatal("the line did not keep its ring time")
	}
	if after := asked.Load(); after != now {
		t.Errorf("%d checks after the time was over", after-now)
	}
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// The server restarts again and again during the call: each one goes on with the time the
// call has, and the caller hears the announcement when it would have without them.
func TestARestartDoesNotGiveTheCallItsTimeAnew(t *testing.T) {
	h := overdueHarness(t, always)
	for range 5 {
		h.advance(twoLines / 6)
		h.restart(nil)
	}
	h.advance(twoLines/6 - 10*time.Second)
	if h.a1.Calls() != 1 {
		t.Fatalf("the call ended early: %q", lineDials(h))
	}
	h.advance(10*time.Second + DefaultEmergencyRing + 3*connectSilence)
	if h.a1.Calls() != 0 {
		t.Errorf("the call goes on: %q", lineDials(h))
	}
	h.advance(time.Minute)
	h.assertClean()
}

// The time of the call was over by the talk, and an old hang-up ends the line that answered.
// The call goes on with its next line, for a time of its own, also when that happens while no
// server runs.
func TestACallWhoseLineWasCutHasItsTimeAnew(t *testing.T) {
	for name, restart := range map[string]bool{"the server runs": false, "during a restart": true} {
		t.Run(name, func(t *testing.T) {
			h, line := leftAsItAnswers(t)
			h.carrierA.Answer()
			h.settle()
			wantTalk(t, h, h.carrierA, "before the hang-up")
			past := h.clk.Now().Add(-time.Second)
			if restart {
				h.restart(func() {
					editSnapshots(t, h, func(m map[string]any) { m["dial"].(map[string]any)["until"] = past })
					hangsUpLate(t, h, line)
				})
			} else {
				if err := h.eng.Exec(t.Context(), func() { h.eng.calls["c1"].unsure.dial.until = past }); err != nil {
					t.Fatal(err)
				}
				hangsUpLate(t, h, line)
			}
			h.advance(2 * time.Second)
			wantDials(t, h, "1 2")
			h.carrierB.Answer()
			h.settle()
			wantTalk(t, h, h.carrierB, "after the hang-up")
			h.overAndClean()
		})
	}
}
