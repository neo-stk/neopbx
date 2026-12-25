package queues

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// slotDirectory also knows the numbers of the parking slots.
type slotDirectory struct {
	engine.Directory
	slots engine.StaticParkSlots
}

func (d slotDirectory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if ref, ok := engine.ResolveParkNumber(number, engine.DefaultParkCodes, d.slots); ok {
		return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: number}, nil
	}
	return d.Directory.ResolveNumber(ctx, number)
}

// nobody is a destination that reaches no phone.
type nobody struct{}

func (nobody) Name() string                                    { return "nobody" }
func (nobody) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (nobody) Timer(*engine.Call, string)                      {}
func (nobody) Leave(*engine.Call)                              {}
func (nobody) Enter(c *engine.Call) {
	c.GiveUp(engine.OutcomeUnavailable, asterisk.CauseSubscriberAbsent)
}

// A parked call that nobody could be reached for comes back to a queue with agents: it
// waits there and no longer on its slot, so nobody who dials the slot takes it away from
// the agent who rings (#3014).
func TestAParkedCallThatComesBackToAQueueLeavesItsSlot(t *testing.T) {
	slots := engine.StaticParkSlots{{ID: "s1", Number: "701", Name: "Front desk", Timeout: time.Minute, Return: engine.Ref{Kind: "back", ID: "1"}}}
	h := newHarness(t, func(c *engine.Config) {
		c.Directory = slotDirectory{Directory: c.Directory, slots: slots}
		c.Parking = &engine.Parking{Source: slots}
	})
	tries := 0
	h.dests.Register("back", engine.ResolverFunc(func(c *engine.Call, _ engine.Ref) (engine.Application, error) {
		if tries++; tries == 1 {
			return nobody{}, nil
		}
		return h.dests.Application(c, engine.Ref{Kind: Kind, ID: "q1"})
	}))
	agent := h.agents(1, fake.Behaviour{})[0]
	h.load(h.queue("q1", "800", RingAll, 1))
	parker := h.ext("p1", "3101", fake.Behaviour{AnswerAfter: time.Second})
	caller := h.callers(1)[0]
	parked := func() int {
		t.Helper()
		m, err := h.eng.Parked(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return len(m["s1"])
	}
	caller.Dial("3101")
	h.advance(2 * time.Second)
	parker.Transfer("701")
	h.advance(90 * time.Second)
	if parked() != 1 || agent.Ringing() {
		t.Fatalf("after the first try %d calls on the slot, the agent's phone rings %v", parked(), agent.Ringing())
	}
	h.advance(40 * time.Second)
	if parked() != 0 || !agent.Ringing() || h.ast.DeviceState("ext-701") != asterisk.DeviceNotInUse {
		t.Errorf("in the queue: %d calls on the slot, the agent's phone rings %v, the lamp %q", parked(), agent.Ringing(), h.ast.DeviceState("ext-701"))
	}
	agent.Answer()
	h.settle()
	if !agent.TalksTo(caller) {
		t.Error("the agent and the caller do not talk")
	}
	caller.HangUp()
	h.settle()
	h.assertClean()
}
