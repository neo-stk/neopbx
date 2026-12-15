package queues

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A caller who reaches the maximum wait while an agent rings leaves the
// agent's ringing leg on the call for a moment, so the summary the queue
// sends then says busy. Once the agent's phone stops, the queue says again
// that the agent is available, also while the caller still hears why the
// queue let them go (#1484), so the wallboard and the reports do not keep
// a busy agent who is free.
func TestTheQueueSaysAnAgentIsFreeOnceTheCallIsOver(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	q := h.queue("q1", "801", Hunt, 1, func(q *Queue) { q.MaxWait = 10 * time.Second })
	h.load(q)
	k[0].Dial("801")
	h.settle()
	if !ag[0].Ringing() {
		t.Fatal("the agent does not ring")
	}
	h.advance(15 * time.Second)
	if k[0].Calls() != 0 {
		t.Fatal("the caller still waits")
	}
	h.mu.Lock()
	last := h.published[len(h.published)-1]
	h.mu.Unlock()
	if got := last.Members["a1"]; got != AgentAvailable {
		t.Errorf("the last summary says the agent is %s", got)
	}
	if want := h.clk.Now().Add(-5 * time.Second); !last.At.Equal(want) {
		t.Errorf("the last summary is from %s, not from the end of the wait at %s", last.At, want)
	}
}
