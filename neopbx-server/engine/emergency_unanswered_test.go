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

// The second dial of line 1 gets no answer either: the call goes on as ever, line 2 has its turn
// and line 1 another one after it.
func TestALineWhoseSecondDialGetsNoAnswerIsNotLost(t *testing.T) {
	h, port := noAnswersHarness(t, 1)
	h.a1.Dial("112")
	h.advance(serverSilence - time.Second)
	port.set(func() { port.next = 1 })
	h.advance(3 * time.Second)
	wantDials(t, h, "2 2")
	h.advance(DefaultEmergencyRing + 2*time.Second)
	if wantDials(t, h, "2 2 1"); !h.a1.TalksTo(h.carrierA) {
		t.Error("a1 does not talk to line 1")
	}
	h.overAndClean()
}
