package ringgroups

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// bounce is a destination of another kind that sends every call straight
// back to a ring group, as a queue's overflow or a forward could.
type bounce struct {
	rt    *Runtime
	group string
}

func (b bounce) Name() string { return "bounce" }
func (b bounce) Enter(c *engine.Call) {
	app, err := b.rt.Destinations.Application(c, engine.Ref{Kind: KindRingGroup, ID: b.group})
	if err != nil {
		c.GiveUp(engine.OutcomeFailed, asterisk.CauseFailure)
		return
	}
	c.Enter(app)
}
func (bounce) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (bounce) Timer(*engine.Call, string)                      {}
func (bounce) Leave(*engine.Call)                              {}

// A ring group whose calls come back to it through another kind stops
// after maxDestinationHops visits, as a chain of ring groups does (#364);
// before, the count started again at every other kind and the call rang
// forever.
func TestARingGroupLoopThroughAnotherKindStops(t *testing.T) {
	h := newHarness(t)
	caller, _, _, _ := fourPeople(h)
	h.rt.Destinations.Register("bounce", engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
		return bounce{rt: h.rt, group: "7"}, nil
	}))
	h.ringGroup(RingGroup{ID: 7, Number: "600", Name: "A", Strategy: StrategyRingAll, RingSeconds: 5, Members: members(2),
		NoAnswer: &calling.Destination{Kind: "bounce", ID: "1"}})
	caller.Dial("600")
	h.advance(2 * time.Minute)
	rec := h.call("c1")
	if !rec.Ended() || rec.Outcome != engine.OutcomeNoAnswer {
		t.Fatalf("the call must end with no_answer, has %q ended %v", rec.Outcome, rec.Ended())
	}
	if n := len(memberSegments(rec)); n != maxDestinationHops {
		t.Errorf("the member rang %d times, want %d", n, maxDestinationHops)
	}
	h.assertClean()
}
