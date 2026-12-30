package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// noAnswers is an Asterisk that gives no answer to the next dials, at once and not after the time
// of a request. there says that it made the channel of the first one all the same, and quiet that
// it answers no question about itself either.
type noAnswers struct {
	asterisk.Port
	mu           sync.Mutex
	next         int
	first        asterisk.ChannelID
	there, quiet bool
}

func (p *noAnswers) set(fn func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn()
}

var errGaveNone = &asterisk.Error{Op: "test", Kind: asterisk.ErrUnavailable, Err: context.DeadlineExceeded}

func (p *noAnswers) Originate(ctx context.Context, req asterisk.OriginateRequest) (asterisk.Channel, error) {
	lost := false
	p.set(func() {
		if lost = p.next > 0; lost {
			if p.next--; p.first == "" {
				p.first = req.ID
			}
		}
	})
	if lost {
		return asterisk.Channel{}, errGaveNone
	}
	return p.Port.Originate(ctx, req)
}

func (p *noAnswers) Channel(ctx context.Context, id asterisk.ChannelID) (ch asterisk.Channel, err error) {
	there := false
	p.set(func() { there = p.there && id == p.first })
	if there {
		return asterisk.Channel{ID: id, State: asterisk.StateDown}, nil
	}
	return p.Port.Channel(ctx, id)
}

func (p *noAnswers) Application(ctx context.Context) (app asterisk.Application, err error) {
	quiet := false
	p.set(func() { quiet = p.quiet })
	if quiet {
		return app, errGaveNone
	}
	return p.Port.Application(ctx)
}

// noAnswersHarness has line 1 answer 112 at once, and the first n dials of the call get no answer.
func noAnswersHarness(t *testing.T, n int) (*routingHarness, *noAnswers) {
	t.Helper()
	h := newRoutingHarness(t)
	port := &noAnswers{Port: h.ast, next: n}
	h.stopEngine()
	h.cfg.Asterisk = port
	h.startEngine()
	h.settle()
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 100 * time.Millisecond})
	h.carrierB.SetNumber("112", saysNothing)
	return h, port
}

// Line 1 is fine, and Asterisk did not answer its dial. Line 2 is the last of the route and says
// nothing: it is left after its few seconds, and line 1 has the call then, before line 2 has its
// whole ring time (#3465).
func TestAnEmergencyCallLeavesASilentLineForOneWhoseDialGotNoAnswer(t *testing.T) {
	h, _ := noAnswersHarness(t, 1)
	h.a1.Dial("112")
	h.advance(serverSilence - time.Second)
	wantDials(t, h, "2")
	h.advance(2 * time.Second)
	if wantDials(t, h, "2 1"); !h.a1.TalksTo(h.carrierA) {
		t.Error("a1 does not talk to line 1")
	}
	h.overAndClean()
}

// Every other line of the route has its try before line 1 is dialled again.
func TestALineWhoseDialGotNoAnswerComesAfterTheUntriedOnes(t *testing.T) {
	h, _, _ := checkedHarness(t)
	h.stopEngine()
	h.cfg.Asterisk = &noAnswers{Port: h.ast, next: 1}
	h.startEngine()
	h.settle()
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 100 * time.Millisecond})
	h.carrierB.SetNumber("112", saysNothing)
	h.ast.Phone("trk-3").SetNumber("112", saysNothing)
	h.a1.Dial("112")
	h.advance(2*serverSilence + time.Second)
	if wantDials(t, h, "2 3 1"); !h.a1.TalksTo(h.carrierA) {
		t.Error("a1 does not talk to line 1")
	}
	h.overAndClean()
}

// While the channel of the first dial is there line 1 is not dialled a second time.
func TestALineIsNotDialledAgainWhileItsFirstDialIsThere(t *testing.T) {
	h, port := noAnswersHarness(t, 1)
	port.there = true
	h.a1.Dial("112")
	h.advance(serverSilence + 10*time.Second)
	wantDials(t, h, "2")
	port.set(func() { port.there = false })
	h.advance(2 * time.Second)
	if wantDials(t, h, "2 1"); !h.a1.TalksTo(h.carrierA) {
		t.Error("a1 does not talk to line 1")
	}
	h.overAndClean()
}

// Asterisk stands still for longer than the call waits for it: line 1 is not lost by that, and has
// its turn in the route's order.
func TestNoLineIsLostWhenAsteriskStandsStillForLong(t *testing.T) {
	h, port := noAnswersHarness(t, 1)
	port.quiet = true
	h.a1.Dial("112")
	h.advance(dialAgainFor - time.Second)
	wantDials(t, h, "2")
	h.advance(3 * time.Second)
	if wantDials(t, h, "2 1"); !h.a1.TalksTo(h.carrierA) {
		t.Error("a1 does not talk to line 1")
	}
	port.set(func() { port.quiet = false })
	h.overAndClean()
}

// The second dial of line 1 gets no answer either, and line 2 refuses the call then: the call does
// not end, and line 1 is dialled once more.
func TestALineWhoseSecondDialGetsNoAnswerIsNotLost(t *testing.T) {
	h, port := noAnswersHarness(t, 1)
	h.a1.Dial("112")
	h.advance(serverSilence - time.Second)
	port.set(func() { port.next = 1 })
	h.carrierB.SetNumber("112", refuses)
	h.advance(5 * time.Second)
	if wantDials(t, h, "2 2 1"); !h.a1.TalksTo(h.carrierA) {
		t.Error("a1 does not talk to line 1")
	}
	h.overAndClean()
}

// Line 1 says nothing either at its second dial. Both have their whole ring time in the route's
// order then, as if Asterisk had answered at once.
func TestALineKeepsItsTurnWhenItsDialGotNoAnswer(t *testing.T) {
	h, _ := noAnswersHarness(t, 1)
	h.carrierA.SetNumber("112", saysNothing)
	h.a1.Dial("112")
	h.advance(2*serverSilence + time.Second)
	wantDials(t, h, "2 1 1")
	h.advance(DefaultEmergencyRing + time.Second)
	wantDials(t, h, "2 1 1 2")
	h.overAndClean()
}

// Line 1 rings as the last one, and line 2 is back just before the ring time is over: the call
// takes one more look at it and goes there, and does not end (#3465).
func TestAnEmergencyCallLooksOnceMoreBeforeItsRingTimeEndsIt(t *testing.T) {
	for _, back := range []bool{true, false} {
		h, _, l := checkedHarness(t)
		onlyLines(h, "1", "2")
		h.carrierA.SetNumber("112", rings)
		h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: 100 * time.Millisecond})
		h.a1.Dial("112")
		h.settle()
		// The dial as it is once every line had its turn, and line 2 answers no check
		if err := h.eng.Exec(t.Context(), func() {
			c := h.eng.calls["c1"]
			o := c.app.(*OutboundDial)
			rests := o.d.Trunks[o.next]
			o.next, o.pass, o.limited = len(o.d.Trunks), 1, false
			o.resting, o.addressed = []TrunkChoice{rests}, map[string]bool{hopEndpoint(rests): true}
			c.Cancel(restTimer)
			c.After("outbound", time.Minute)
		}); err != nil {
			t.Fatal(err)
		}
		if !back {
			l.away["trk-2"] = true
		}
		h.advance(time.Minute + lineCheckFor + 2*time.Second)
		if rec := h.call("c1"); h.a1.TalksTo(h.carrierB) != back || !back && rec.Outcome != OutcomeNoAnswer {
			t.Errorf("line 2 back %v: talks to it %v, the record says %q", back, h.a1.TalksTo(h.carrierB), rec.Outcome)
		}
		h.overAndClean()
	}
}

// The second dial of line 1 has the call through its lines sooner, and nobody takes it: it does not
// end sooner than without that dial. The lines are looked at for the time it saved, and one that
// is back by then has the call. After that it ends.
func TestTheTimeASecondDialSavesIsTheCallers(t *testing.T) {
	for _, back := range []bool{true, false} {
		h, port := noAnswersHarness(t, 0)
		up := false
		h.stopEngine()
		h.cfg.LineAnswers = func(_ context.Context, endpoint string, _ bool) (bool, error) {
			port.mu.Lock()
			defer port.mu.Unlock()
			return up && endpoint == "trk-1", nil
		}
		h.startEngine()
		h.settle()
		h.carrierA.SetNumber("112", saysNothing)
		h.a1.Dial("112")
		h.settle()
		// The call as it is once every line had its tries, with nothing left but the look at them
		if err := h.eng.Exec(t.Context(), func() {
			c := h.eng.calls["c1"]
			o := c.app.(*OutboundDial)
			o.Leave(c)
			first, second := o.d.Trunks[0], o.d.Trunks[1]
			*o = OutboundDial{d: o.d, emergency: true, forExtension: o.forExtension, forDevice: o.forDevice, next: len(o.d.Trunks), pass: 1,
				looked: true, secondDial: true, turns: 2, resting: []TrunkChoice{first, second},
				addressed: map[string]bool{hopEndpoint(first): true, hopEndpoint(second): true}}
			o.tryNext(c)
		}); err != nil {
			t.Fatal(err)
		}
		h.advance(2 * DefaultEmergencyRing)
		if h.call("c1").Ended() || h.a1.Hears() != "ringback" {
			t.Fatalf("the call ended with the time it saved left: %+v", h.call("c1"))
		}
		if back {
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: 100 * time.Millisecond})
			port.set(func() { up = true })
		}
		h.advance(DefaultEmergencyRing + 2*lineCheckFor)
		if h.a1.TalksTo(h.carrierA) != back || !back && h.call("c1").Outcome != OutcomeTrunksFailed {
			t.Errorf("line 1 is back %v: %+v", back, h.call("c1"))
		}
		h.overAndClean()
	}
}

// The last look at the lines is over as soon as each check has failed, and the call with it.
func TestTheLastLookEndsWithItsChecks(t *testing.T) {
	h, _, l := checkedHarness(t)
	onlyLines(h, "1", "2")
	h.carrierA.SetNumber("112", rings)
	l.away["trk-2"] = true
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		c := h.eng.calls["c1"]
		o := c.app.(*OutboundDial)
		rests := o.d.Trunks[o.next]
		o.next, o.pass, o.limited = len(o.d.Trunks), 1, false
		o.resting, o.addressed = []TrunkChoice{rests}, map[string]bool{hopEndpoint(rests): true}
		c.Cancel(restTimer)
		c.After("outbound", time.Minute)
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Minute)
	if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer {
		t.Errorf("the check failed at once, and the call goes on: %+v", rec)
	}
	h.overAndClean()
}

// Line 1 rings as the last one, and the call saved time by a second dial before: it rings on for
// that time after its ring time, and line 2, which is back only then, has the call.
func TestTheLastLineRingsOnForTheTimeSaved(t *testing.T) {
	h, _, l := checkedHarness(t)
	onlyLines(h, "1", "2")
	h.carrierA.SetNumber("112", rings)
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: 100 * time.Millisecond})
	l.away["trk-2"] = true
	h.a1.Dial("112")
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		c := h.eng.calls["c1"]
		o := c.app.(*OutboundDial)
		rests := o.d.Trunks[o.next]
		o.next, o.pass, o.limited, o.secondDial = len(o.d.Trunks), 1, false, true
		o.resting, o.addressed = []TrunkChoice{rests}, map[string]bool{hopEndpoint(rests): true}
		c.Cancel(restTimer)
		c.After("outbound", time.Minute)
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Minute + DefaultEmergencyRing/2)
	if h.call("c1").Ended() || h.carrierA.Calls() != 1 {
		t.Fatalf("line 1 does not ring on: %+v", h.call("c1"))
	}
	l.mu.Lock()
	l.away["trk-2"] = false
	l.mu.Unlock()
	h.advance(restAgain + 5*time.Second)
	if !h.a1.TalksTo(h.carrierB) {
		t.Errorf("line 2 is back and does not have the call: %+v", h.call("c1"))
	}
	h.overAndClean()
}
