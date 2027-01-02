package queues

import (
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
)

// A caller sent from one queue on to another waits in a new holding bridge;
// the first one's late BridgeDestroyed must not be taken for the second's,
// or the second is left in Asterisk after the call.
func TestOverflowIntoAnotherQueueLeavesNoHoldingBridge(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	q1 := h.queue("q1", "801", RingAll, 0, func(q *Queue) {
		q.MaxWait = 10 * time.Second
		q.Timeout = engine.Ref{Kind: Kind, ID: "q2"}
	})
	q2 := h.queue("q2", "802", RingAll, 1)
	h.load(q1, q2)
	k[0].Dial("801")
	h.advance(10 * time.Second)
	if !ag[0].Ringing() {
		t.Fatal("the agent of q2 does not ring")
	}
	ag[0].Answer()
	h.settle()
	if !k[0].TalksTo(ag[0]) {
		t.Fatal("the caller does not talk to the agent of q2")
	}
	k[0].HangUp()
	h.settle()
	h.assertClean()
}

// The callback prefix is for outside numbers; an internal caller is called
// back on their extension's number as it is.
func TestAnInternalCallerIsCalledBackWithoutThePrefix(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) {
		q.Callback, q.CallbackAfter, q.CallbackKey, q.CallbackPrefix = CallbackOffer, 10*time.Second, "2", "0"
	}))
	ag[0].SetOnline(false)
	k[0].Dial("801")
	h.advance(12 * time.Second)
	k[0].SendDTMF("2")
	h.advance(5 * time.Second)
	if k[0].Calls() != 0 {
		t.Fatal("the caller still has the call after booking")
	}
	ag[0].SetOnline(true)
	h.advance(3 * time.Second)
	if !ag[0].Ringing() {
		t.Fatal("the agent does not ring for the callback")
	}
	ag[0].Answer()
	h.settle()
	if !k[0].Ringing() {
		t.Fatal("the internal caller is not called back on their extension")
	}
	k[0].Answer()
	h.settle()
	k[0].HangUp()
	h.settle()
	h.assertClean()
}
