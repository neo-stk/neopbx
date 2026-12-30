package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// atTheEnd is an emergency call over two lines with an address, whose first line does what first
// says. The call had its time, and set changes where it is.
func atTheEnd(t *testing.T, first fake.Behaviour, set func(h *routingHarness, c *Call, o *OutboundDial, one, two TrunkChoice)) *routingHarness {
	t.Helper()
	h, _, l := checkedHarness(t)
	l.away["trk-1"] = first.Unreachable
	onlyLines(h, "1", "2")
	for _, id := range []string{"1", "2"} {
		line := h.r.Trunks[id]
		line.Address = "sip:203.0.113.1" + id + ":5060"
		h.r.Trunks[id] = line
	}
	h.carrierA.SetNumber("112", first)
	h.carrierB.SetNumber("112", answers)
	h.a1.Dial("112")
	h.settle()
	inDial(t, h, func(c *Call, o *OutboundDial) {
		one, two := o.d.Trunks[0], o.d.Trunks[1]
		o.next, o.pass, o.limited, o.over, o.looked = len(o.d.Trunks), 1, false, true, true
		o.until = h.clk.Now()
		c.Cancel(restTimer)
		set(h, c, o, one, two)
	})
	h.settle()
	return h
}

// inDial runs fn in the engine's loop with the emergency call and its dial.
func inDial(t *testing.T, h *routingHarness, fn func(c *Call, o *OutboundDial)) {
	t.Helper()
	if err := h.eng.Exec(t.Context(), func() {
		c := h.eng.calls["c1"]
		o, ok := c.app.(*OutboundDial)
		if !ok {
			t.Errorf("the call is in %T", c.app)
			return
		}
		fn(c, o)
	}); err != nil {
		t.Fatal(err)
	}
}

// One line had its long time already, and another one rings at its try by address while a third
// address is still to try: it is left for that one, and gets the call back after it.
func TestALineThatRingsAtItsAddressGetsTheCallBack(t *testing.T) {
	for name, tc := range map[string]struct{ answers time.Duration }{"it answers": {80 * time.Second}, "nobody does": {time.Hour}} {
		t.Run(name, func(t *testing.T) {
			h := atTheEnd(t, fake.Behaviour{AnswerAfter: tc.answers}, func(h *routingHarness, c *Call, o *OutboundDial, one, two TrunkChoice) {
				o.Leave(c)
				o.leg, o.choice, o.rangLong = nil, TrunkChoice{}, true
				o.resting = []TrunkChoice{one, two}
				o.tryNext(c)
			})
			h.carrierB.SetNumber("112", saysNothing)
			began := h.clk.Now()
			for h.a1.Calls() == 1 && !h.a1.TalksTo(h.carrierA) {
				if h.advance(5 * time.Second); h.clk.Now().Sub(began) > 14*time.Minute {
					t.Fatalf("the call goes on: %v", h.ast.Leftovers())
				}
			}
			if h.a1.TalksTo(h.carrierA) != (tc.answers < time.Hour) {
				t.Errorf("the line that rings has the call: %v", h.a1.TalksTo(h.carrierA))
			}
			if n := len(h.carrierA.Dials()); n > 3 {
				t.Errorf("line 1 was dialled %d times", n)
			}
			h.overAndClean()
		})
	}
}

// The last line had its whole long time, and only then another one has a try by address left: the
// call goes there and ends, and does not go back for another long time.
func TestALineThatHadItsLongTimeDoesNotGetTheCallBack(t *testing.T) {
	h := atTheEnd(t, rings, func(h *routingHarness, c *Call, o *OutboundDial, one, two TrunkChoice) {
		o.began, o.rangLong = h.clk.Now().Add(-h.eng.cfg.EmergencyStays), true
		o.leg.StartedAt = h.clk.Now().Add(-h.eng.lineStays())
		o.resting = []TrunkChoice{two}
		o.ends = h.clk.Now()
		c.After("outbound", 0)
	})
	h.carrierB.SetNumber("112", saysNothing)
	for began := h.clk.Now(); h.a1.Calls() == 1; h.advance(5 * time.Second) {
		if h.clk.Now().Sub(began) > time.Minute {
			t.Fatalf("the call goes on: %q", lineDials(h))
		}
	}
	if len(byAddress(h)) != 1 || len(h.carrierA.Dials()) != 1 {
		t.Errorf("by address %q, line 1 was dialled %d times", byAddress(h), len(h.carrierA.Dials()))
	}
	h.assertClean()
}

// A line rang, and refuses the call as it is dialled again: it is not called once more before the
// call ends.
func TestALineThatRangAndRefusesIsNotTheLastOne(t *testing.T) {
	h, _, _ := checkedHarness(t)
	onlyLines(h, "1", "2")
	h.carrierA.SetNumber("112", rings)
	h.carrierB.SetNumber("112", refuses)
	h.a1.Dial("112")
	h.settle()
	h.carrierA.SetNumber("112", refuses)
	h.advance(DefaultEmergencyRing + 10*time.Second)
	for range 6 {
		h.advance(10 * time.Second)
	}
	wantDials(t, h, "1 2 1")
	if h.a1.Calls() != 0 {
		t.Error("the call goes on")
	}
	h.assertClean()
}

// lasted is how long a call goes on when a line that is dialled for its ring time in so long
// would still keep it under its longest time.
func lasted(h *routingHarness, in time.Duration) time.Time {
	return h.clk.Now().Add(in + DefaultEmergencyRing - longestCall(DefaultEmergencyRing))
}

// A call that is about to last too long dials no line any more that is back: not after a last
// look at the lines, not after the one that rings, and not before one that says nothing. While
// there is time, it does.
func TestALineThatIsBackIsDialledOnlyWhileThereIsTime(t *testing.T) {
	for name, tc := range map[string]struct {
		first fake.Behaviour
		// needs is how long after now the other line is dialled
		needs time.Duration
		set   func(h *routingHarness, c *Call, o *OutboundDial, one, two TrunkChoice)
	}{
		"after a last look": {rings, 0, func(h *routingHarness, c *Call, o *OutboundDial, one, two TrunkChoice) {
			o.Leave(c)
			o.leg, o.choice, o.rangLong, o.secondDial = nil, TrunkChoice{}, true, true
			o.resting, o.restSince = []TrunkChoice{two}, h.clk.Now().Add(-time.Minute)
			o.addressed = map[string]bool{hopEndpoint(one): true, hopEndpoint(two): true}
			o.tryNext(c)
		}},
		"after the line that rings": {rings, time.Minute, func(h *routingHarness, c *Call, o *OutboundDial, one, two TrunkChoice) {
			o.resting, o.addressed = []TrunkChoice{two}, map[string]bool{hopEndpoint(two): true}
			o.until, o.ends = h.clk.Now().Add(5*time.Minute), h.clk.Now().Add(time.Minute)
			c.After("outbound", time.Minute)
			o.checkResting(c)
		}},
		"before one that says nothing": {saysNothing, ownFirst, func(h *routingHarness, c *Call, o *OutboundDial, one, two TrunkChoice) {
			o.resting, o.addressed = []TrunkChoice{two}, map[string]bool{hopEndpoint(two): true}
			o.until, o.ends = h.clk.Now().Add(5*time.Minute), h.clk.Now().Add(5*time.Minute)
			o.choice.atLast, o.patient = true, o.leg
			c.After("outbound", 5*time.Minute)
			o.checkResting(c)
		}},
	} {
		for _, time4it := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				h := atTheEnd(t, tc.first, func(h *routingHarness, c *Call, o *OutboundDial, one, two TrunkChoice) {
					margin := 100 * time.Millisecond
					if time4it {
						margin = -margin
					}
					o.began = lasted(h, tc.needs-margin)
					tc.set(h, c, o, one, two)
				})
				h.advance(ownFirst)
				time.Sleep(2 * readsOn) // the clock stands while Asterisk is asked and the server decides
				h.settle()
				h.advance(max(0, tc.needs-ownFirst))
				h.advance(5 * time.Second)
				if got := len(h.carrierB.Dials()) > 0; got != time4it {
					t.Errorf("there is time %v, line 2 was dialled %v: %q", time4it, got, lineDials(h))
				}
				h.overAndClean()
			})
		}
	}
}

// A line had the long time at the end: the next server does not give it again, and a call whose
// line was cut after the answer begins anew.
func TestTheNextServerKnowsThatALineHadItsTime(t *testing.T) {
	h := atTheEnd(t, rings, func(h *routingHarness, c *Call, o *OutboundDial, one, two TrunkChoice) {
		o.rangLong = true
		c.dirty = true
		c.save()
	})
	h.restart(nil)
	inDial(t, h, func(_ *Call, o *OutboundDial) {
		if !o.rangLong {
			t.Error("the next server gives a line the time again")
		}
	})
	h.overAndClean()
	for name, restart := range map[string]bool{"the server runs": false, "during a restart": true} {
		t.Run(name, func(t *testing.T) {
			h, line := leftAsItAnswers(t)
			inDial(t, h, func(_ *Call, o *OutboundDial) { o.rangLong = true })
			h.carrierA.Answer()
			h.settle()
			wantTalk(t, h, h.carrierA, "before the hang-up")
			if restart {
				h.restart(func() { hangsUpLate(t, h, line) })
			} else {
				hangsUpLate(t, h, line)
			}
			h.advance(2 * time.Second)
			inDial(t, h, func(_ *Call, o *OutboundDial) {
				if o.rangLong {
					t.Error("the call that begins anew has no long time at its end")
				}
			})
			h.a1.HangUp()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// The long time at the end is given once: a line that is left in it all the same is not dialled
// for it again.
func TestTheLineThatIsLeftInItsLongTimeDoesNotGetItAgain(t *testing.T) {
	h := atTheEnd(t, rings, func(h *routingHarness, c *Call, o *OutboundDial, one, two TrunkChoice) {
		o.Leave(c)
		o.leg, o.choice = nil, TrunkChoice{}
		one.rang = true
		o.longRing = &one
		o.addressed = map[string]bool{hopEndpoint(one): true, hopEndpoint(two): true}
		o.tryNext(c)
	})
	if n := len(h.carrierA.Dials()); n != 2 {
		t.Fatalf("line 1 was dialled %d times", n)
	}
	inDial(t, h, func(c *Call, o *OutboundDial) { o.leaveRinging(c) })
	h.advance(5 * time.Second)
	if n := len(h.carrierA.Dials()); n != 2 {
		t.Errorf("line 1 was dialled %d times", n)
	}
	h.advance(time.Minute)
	h.assertClean()
}

// The server restarts while the caller hears why the call ends: the next one plays the
// announcement once more and ends the call, a third one ends it at once, and nobody is dialled.
func TestARestartDuringTheLastAnnouncementEndsTheCall(t *testing.T) {
	for name, tc := range map[string]struct {
		first    fake.Behaviour
		restarts int
		plays    int
	}{
		"no line took it":                   {refuses, 1, 2},
		"no line took it, and two restarts": {refuses, 2, 2},
		"the last line rang":                {rings, 1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRoutingHarness(t)
			onlyLines(h, "1")
			h.stopEngine()
			h.cfg.Announcements = announced
			h.startEngine()
			h.settle()
			endsAtTwoMinutes(h)
			h.carrierA.SetNumber("112", tc.first)
			h.a1.Dial("112")
			played := func() (n int) {
				for _, a := range h.ast.Actions() {
					if strings.HasPrefix(a, "play ") && strings.Contains(a, PromptEmergencyNoRoute) {
						n++
					}
				}
				return n
			}
			for began := h.clk.Now(); played() == 0; h.advance(200 * time.Millisecond) {
				if h.clk.Now().Sub(began) > 5*time.Minute {
					t.Fatal("the caller does not hear why the call ends")
				}
			}
			dials, outcome := lineDials(h), h.call("c1")
			for range tc.restarts {
				h.restart(nil)
			}
			h.advance(20 * time.Second)
			if got := lineDials(h); got != dials {
				t.Errorf("dialled %q after the restart, before %q", got, dials)
			}
			if got := played(); got != tc.plays {
				t.Errorf("the announcement played %d times, want %d", got, tc.plays)
			}
			rec := h.call("c1")
			if h.a1.Calls() != 0 || rec.Outcome != OutcomeTrunksFailed && rec.Outcome != OutcomeNoAnswer {
				t.Errorf("the caller has %d calls, the record says %q, before %q", h.a1.Calls(), rec.Outcome, outcome.Outcome)
			}
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}
