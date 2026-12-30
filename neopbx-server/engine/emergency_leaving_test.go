package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// silentAtDial is an Asterisk that loses dials and does not answer questions about
// the application either while it is silent.
type silentAtDial struct {
	dialsLost
	silent atomic.Bool
}

func (p *silentAtDial) Application(ctx context.Context) (asterisk.Application, error) {
	if p.silent.Load() {
		return asterisk.Application{}, errNoAnswer
	}
	return p.dialsLost.Application(ctx)
}

// The server stops, which takes longer than the lines of an emergency call need to
// fail. The call is not given up: the next server dials the lines anew, also when
// Asterisk does not answer its first questions about the caller (#3230), and this
// one does while it still runs.
func TestAnEmergencyCallNoLineTookStaysForTheNextServer(t *testing.T) {
	refused := func(l *checkedLines, lines ...string) {
		for _, line := range lines {
			l.away[line] = true
		}
	}
	for _, tc := range []struct {
		name  string
		lines []string
		// fails has every line of the call, which is dialled here, fail after
		// the stop began
		fails func(t *testing.T, h *routingHarness, l *checkedLines)
	}{
		{"its check runs out", []string{"1"}, func(t *testing.T, h *routingHarness, l *checkedLines) {
			h.ast.Phone("trk-1").SetOnline(false)
			l.hold("trk-1")
			h.a1.Dial("112")
			l.waitAsked(t, 1)
			h.eng.Leaving()
			l.tell("trk-1", false)
		}},
		{"its line fails", []string{"1"}, func(_ *testing.T, h *routingHarness, _ *checkedLines) {
			h.carrierA.SetNumber("112", rings)
			h.a1.Dial("112")
			h.settle()
			h.eng.Leaving()
			h.carrierA.Refuse(asterisk.CauseCongestion)
		}},
		{"both lines do", []string{"1", "2"}, func(_ *testing.T, h *routingHarness, l *checkedLines) {
			h.ast.Phone("trk-1").SetOnline(false)
			refused(l, "trk-1")
			h.carrierB.SetNumber("112", rings)
			h.a1.Dial("112")
			h.settle()
			h.eng.Leaving()
			h.carrierB.Refuse(asterisk.CauseCongestion)
		}},
		{"its line fails after an earlier restart", []string{"1"}, func(_ *testing.T, h *routingHarness, _ *checkedLines) {
			h.carrierA.SetNumber("112", rings)
			h.a1.Dial("112")
			h.settle()
			h.restart(nil)
			h.eng.Leaving()
			h.carrierA.Refuse(asterisk.CauseCongestion)
		}},
		{"Asterisk does not answer its dial", []string{"1"}, func(t *testing.T, h *routingHarness, _ *checkedLines) {
			h.stopEngine()
			port := &silentAtDial{dialsLost: dialsLost{Port: h.ast, lost: map[string]int{"trk-1": 1}}}
			h.cfg.Asterisk = port
			h.startEngine()
			h.settle()
			port.silent.Store(true)
			h.a1.Dial("112")
			savedWith(t, h, `"left":[{"line":"1"}]`)
			h.settle()
			port.silent.Store(false)
		}},
	} {
		back := func(h *routingHarness, l *checkedLines) {
			l.mu.Lock()
			l.away, l.held = map[string]bool{}, nil
			l.mu.Unlock()
			l.comesBack("trk-1")
			h.carrierA.SetNumber("112", answers)
			h.carrierB.SetNumber("112", refuses)
		}
		talks := func(t *testing.T, h *routingHarness) {
			t.Helper()
			for range 6 { // it asks again every five seconds
				if h.advance(3 * time.Second); h.a1.TalksTo(h.carrierA) {
					break
				}
			}
			if !h.a1.TalksTo(h.carrierA) {
				t.Fatalf("a1 does not talk to line 1, dialled %q: %+v", lineDials(h), h.call("c1"))
			}
			h.a1.HangUp()
			h.settle()
			if rec := h.call("c1"); rec.Outcome != OutcomeAnswered || rec.TrunkID != "1" {
				t.Errorf("record %+v", rec)
			}
			h.advance(snapRetry) // a silent Asterisk did not tell the index of the snapshots
			h.assertClean()
		}
		for name, next := range map[string]func(h *routingHarness){
			", the next server":                     func(*routingHarness) {},
			", the next server, Asterisk is silent": func(h *routingHarness) { h.ast.FailChannelReads(dialler(h), 3) },
			", this server":                         nil,
		} {
			t.Run(tc.name+name, func(t *testing.T) {
				h, _, l := checkedHarness(t)
				onlyLines(h, tc.lines...)
				tc.fails(t, h, l)
				h.settle()
				if next != nil {
					h.restart(func() { back(h, l); next(h) })
				} else {
					back(h, l)
				}
				talks(t, h)
			})
		}
	}
}

// A stop that takes long does not have a provider that refuses dialled every
// second.
func TestAnEmergencyCallTriesItsLinesLessOftenInALongStop(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1")
	h.carrierA.SetNumber("112", refuses)
	h.eng.Leaving()
	h.a1.Dial("112")
	h.settle()
	dials := "1"
	wantDials(t, h, dials)
	for _, pause := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second} {
		h.advance(pause - 10*time.Millisecond)
		wantDials(t, h, dials)
		h.advance(10 * time.Millisecond)
		dials += " 1"
		wantDials(t, h, dials)
	}
	h.overAndClean()
}

// The last line's ring time is over while the server stops: it rings on for the
// next one, which gives the call up only when nobody answers then either.
func TestTheLastLineRingsOnWhileTheServerStops(t *testing.T) {
	h, _, _ := checkedHarness(t)
	endsAtTwoMinutes(h)
	onlyLines(h, "1")
	h.carrierA.SetNumber("112", rings)
	h.a1.Dial("112")
	h.settle()
	h.eng.Leaving()
	h.advance(h.eng.cfg.OutboundRingTimeout + time.Second)
	h.restart(nil)
	h.advance(DefaultEmergencyRing - 5*time.Second)
	if wantDials(t, h, "1"); h.carrierA.Calls() != 1 {
		t.Fatalf("line 1 does not ring any more: %+v", h.call("c1"))
	}
	h.advance(5 * time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer {
		t.Errorf("record %+v", rec)
	}
	h.assertClean()
}

// An emergency call no line can take hears so also while the server stops, and one
// whose caller hangs up is over.
func TestAnEmergencyCallThatEndsWhileTheServerStops(t *testing.T) {
	t.Run("no line", func(t *testing.T) {
		h, _, _ := checkedHarness(t)
		onlyLines(h)
		h.eng.Leaving()
		h.a1.Dial("112")
		h.advance(time.Minute)
		if rec := h.call("c1"); rec.Outcome != OutcomeNoRoute {
			t.Errorf("record %+v", rec)
		}
		h.assertClean()
	})
	t.Run("the caller hangs up", func(t *testing.T) {
		h, _, _ := checkedHarness(t)
		onlyLines(h, "1")
		h.carrierA.SetNumber("112", fake.Behaviour{FailCause: asterisk.CauseCongestion})
		h.eng.Leaving()
		h.a1.Dial("112")
		h.settle()
		h.a1.HangUp()
		h.settle()
		if rec := h.call("c1"); rec.Outcome != OutcomeCancelled {
			t.Errorf("record %+v", rec)
		}
		h.assertClean()
	})
}

// Neither server of the only line takes the call during the stop: whoever goes on with
// it, the next server or this one, tries both again, in the line's order.
func TestAnEmergencyCallTriesBothServersOfItsLineAgainAfterAStop(t *testing.T) {
	for name, onSecond := range map[string]bool{"": false, ", on its second server": true} {
		for who, next := range map[string]bool{"the next server": true, "this server": false} {
			t.Run(who+name, func(t *testing.T) {
				h, _, _ := checkedHarness(t)
				onlyLines(h, "1")
				first, second, order := h.carrierA, secondServerOf(h, "1"), "1 1-2"
				if onSecond {
					first, second, order = second, first, "1-2 1"
				}
				h.stopEngine()
				h.cfg.OnSecondServer = func(string) bool { return onSecond }
				h.startEngine()
				h.settle()
				first.SetNumber("112", refuses)
				second.SetNumber("112", rings)
				h.a1.Dial("112")
				h.settle()
				h.eng.Leaving()
				second.Refuse(asterisk.CauseCongestion)
				h.settle()
				wantDials(t, h, order)
				second.SetNumber("112", answers)
				if next {
					h.restart(nil)
				}
				h.advance(leavingAgain[0] + 2*time.Second)
				wantDials(t, h, order+" "+order)
				wantTalk(t, h, second, "after the stop")
				h.overAndClean()
			})
		}
	}
}

// The line takes the caller's location. When the call begins its route again, it carries
// the location again, and goes out without it only when the line does not take it.
func TestAnEmergencyCallCarriesTheLocationAgainAfterAStop(t *testing.T) {
	for how, takes := range map[string]bool{"the line takes it": true, "the line does not take it": false} {
		for who, next := range map[string]bool{", the next server": true, ", this server": false} {
			t.Run(how+who, func(t *testing.T) {
				h, loc := locationHarness(t)
				onlyLineOne(h)
				loc.SetNumber("112", refuses)
				h.carrierA.SetNumber("112", rings)
				h.a1.Dial("112")
				h.settle()
				h.eng.Leaving()
				h.carrierA.Refuse(asterisk.CauseCongestion)
				h.settle()
				wantDials(t, h, "1-loc 1")
				line, dials := h.carrierA, "1-loc 1 1-loc 1"
				if h.carrierA.SetNumber("112", answers); takes {
					loc.SetNumber("112", answers)
					line, dials = loc, "1-loc 1 1-loc"
				}
				if next {
					h.restart(nil)
				}
				h.advance(leavingAgain[0] + 2*time.Second)
				wantDials(t, h, dials)
				wantTalk(t, h, line, "after the stop")
				h.overAndClean()
			})
		}
	}
}

// The connection to Asterisk goes during the stop. The call is kept, whatever its line
// does meanwhile, and the next server goes on with it once it is connected.
func TestAnEmergencyCallOutlivesAConnectionLostDuringAStop(t *testing.T) {
	for name, tc := range map[string]struct {
		before, after bool // when the line fails: before the connection goes, or while it is away
		dials         string
	}{
		"its line rings on":               {dials: "1"},
		"its line fails before":           {before: true, dials: "1 1"},
		"its line fails while it is away": {after: true, dials: "1 1"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _, _ := checkedHarness(t)
			onlyLines(h, "1")
			h.carrierA.SetNumber("112", rings)
			h.a1.Dial("112")
			h.settle()
			h.eng.Leaving()
			if tc.before {
				h.carrierA.Refuse(asterisk.CauseCongestion)
				h.settle()
			}
			h.ast.Disconnect()
			h.settle()
			if tc.after {
				h.carrierA.Refuse(asterisk.CauseCongestion)
			}
			h.advance(500 * time.Millisecond)
			h.carrierA.SetNumber("112", answers)
			h.stopEngine()
			h.startEngine()
			h.advance(3 * time.Second)
			if h.a1.Calls() != 1 {
				t.Fatalf("the caller was hung up: %+v", h.call("c1"))
			}
			h.ast.Reconnect()
			h.settle()
			if !tc.before && !tc.after {
				h.carrierA.Answer()
			}
			h.advance(3 * time.Second)
			wantDials(t, h, tc.dials)
			wantTalk(t, h, h.carrierA, "after the stop")
			h.overAndClean()
		})
	}
}
