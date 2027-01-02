package queues

import (
	"context"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
)

// An agent moves a queue call to another of their devices: the agent
// stays busy and gets no second offer, the queue counts one answered call
// with its whole talk time, and the wrap-up starts when the call ends
// (docs/own-devices.md).
func TestAnAgentMovesAQueueCall(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	h.dir.AddDevice(engine.Device{ID: "da1b", ExtensionID: "a1"})
	desk := h.ast.AddPhone(engine.EndpointPrefix+"da1b", asterisk.Party{Name: "Ext 201", Number: "201"}, fake.Behaviour{})
	k := h.callers(2)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.WrapUp = 20 * time.Second }))
	k[0].Dial("801")
	h.settle()
	ag[0].Answer()
	h.advance(10 * time.Second)
	if !k[0].TalksTo(ag[0]) {
		t.Fatal("caller and agent do not talk")
	}
	if _, err := h.eng.MoveCall(context.Background(), engine.MoveRequest{CallID: "c1", ExtensionID: "a1", DeviceID: "da1b"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	k[1].Dial("801")
	h.settle()
	if ag[0].Calls() != 1 {
		t.Fatal("the agent got a second offer while the call moves")
	}
	if l := h.live("q1"); l.Members[0].State != AgentBusy {
		t.Fatalf("agent %+v during the move", l.Members[0])
	}
	desk.Answer()
	h.settle()
	if !k[0].TalksTo(desk) || ag[0].Calls() != 0 {
		t.Fatal("the call did not move")
	}
	if l := h.live("q1"); l.Members[0].State != AgentBusy || l.Waiting != 1 {
		t.Fatalf("after the move: agent %+v, waiting %d", l.Members[0], l.Waiting)
	}
	h.advance(20 * time.Second)
	k[0].HangUp()
	h.settle()
	c := h.counters("q1")
	if c.Answered != 1 || c.TalkMS != 30000 {
		t.Fatalf("counters %+v", c)
	}
	if l := h.live("q1"); l.Members[0].State != AgentWrapUp {
		t.Fatalf("agent %+v after the call", l.Members[0])
	}
	k[1].HangUp()
	h.assertClean()
}
