package callflows

import (
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// within runs f and stops the test binary when f does not come back in
// time. A call that goes round without end holds the engine's loop; a
// t.Fatal (the harness's own, too) would then wait for it in the
// harness's cleanup until go test's time-out. A panic on the timer's
// goroutine ends the run in seconds, with the message and every stack.
// The timer is stopped only when f returns, not when the test fails.
func within(t *testing.T, d time.Duration, f func()) {
	t.Helper()
	name := t.Name()
	timer := time.AfterFunc(d, func() {
		panic(fmt.Sprintf("%s: the run did not come back within %s: the call goes round without end", name, d))
	})
	f()
	timer.Stop()
}

func flowSegments(h *harness) (int, engine.Segment) {
	var last engine.Segment
	n := 0
	for _, s := range h.record("c1").Segments {
		if s.Kind == SegmentCallFlow {
			last = s
			n++
		}
	}
	return n, last
}

// A flow that sends the call to itself and is its own fallback: at the
// visit limit the fallback is a call flow, so the caller hears "not
// available" and the call ends.
func TestAFlowThatIsItsOwnFallbackEndsTheCall(t *testing.T) {
	self := &calling.Destination{Kind: Kind, ID: "1"}
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("again", TypeTransfer, TransferConfig{Target: "destination", Destination: self}).
		edge("start", "next", "again").Document
	d.Fallback = self
	var h *harness
	within(t, 10*time.Second, func() {
		h = newHarness(t, d)
		h.callIn()
		h.advance(10 * time.Second)
	})
	if !slices.Contains(h.plays(), "1400") {
		t.Errorf("the caller did not hear that the service is not available: %v", h.plays())
	}
	if h.trunk.Calls() != 0 {
		t.Error("the call goes on")
	}
	if n, last := flowSegments(h); n != MaxVisits+1 || last.Result != ResultLoopLimit {
		t.Errorf("%d flow segments, the last %+v", n, last)
	}
	h.clean()
}

// A flow whose fallback is not a call flow but sends the call back to it
// (a ring group, queue or voice menu that ends at the flow) takes that
// fallback once at the visit limit; the next entry ends the call.
func TestTheLimitFallbackThatSendsTheCallBackIsTakenOnce(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("again", TypeTransfer, TransferConfig{Target: "destination", Destination: &calling.Destination{Kind: Kind, ID: "1"}}).
		edge("start", "next", "again").Document
	d.Fallback = &calling.Destination{Kind: KindExternal, ID: "back:1"}
	var h *harness
	within(t, 10*time.Second, func() {
		h = newHarness(t, d)
		h.callIn()
		h.advance(10 * time.Second)
	})
	back := 0
	for _, r := range h.externals {
		if r == KindExternal+":back:1" {
			back++
		}
	}
	if back != 1 {
		t.Errorf("the fallback took the call %d times, want once: %v", back, h.externals)
	}
	if !slices.Contains(h.plays(), "1400") {
		t.Errorf("the caller did not hear that the service is not available: %v", h.plays())
	}
	if h.trunk.Calls() != 0 {
		t.Error("the call goes on")
	}
	if n, last := flowSegments(h); n != MaxVisits+2 || last.Result != ResultLoopLimit {
		t.Errorf("%d flow segments, the last %+v", n, last)
	}
	h.clean()
}

// The longest stretch a call holds the engine's loop without waiting:
// every flow it enters runs its quick steps up to the limit and sends the
// call to the next one. It must stay short, so one looping call cannot
// starve the others.
func TestTheLongestQuickStretchOfACallIsShort(t *testing.T) {
	docs := make([]Document, 2)
	for i := range docs {
		f := newFlow().variable("n", "number", "0").node("start", TypeStart, StartConfig{})
		prev := "start"
		for j := 0; j < MaxQuickSteps-3; j++ {
			id := "s" + string(rune('a'+j/26)) + string(rune('a'+j%26))
			f = f.node(id, TypeSet, SetConfig{Assignments: []Assignment{{Variable: "n", Value: "n + 1"}}}).edge(prev, "next", id)
			prev = id
		}
		next := &calling.Destination{Kind: Kind, ID: []string{"2", "1"}[i]}
		d := f.node("on", TypeTransfer, TransferConfig{Target: "destination", Destination: next}).edge(prev, "next", "on").Document
		docs[i] = d
	}
	var h *harness
	var took time.Duration
	within(t, 10*time.Second, func() {
		h = newHarness(t, docs...)
		start := time.Now()
		h.callIn()
		took = time.Since(start)
		h.advance(10 * time.Second)
	})
	steps := len(h.traces)
	t.Logf("%d trace events in %s", steps, took)
	if n, _ := flowSegments(h); n != MaxVisits+1 {
		t.Errorf("%d flow segments", n)
	}
	if took > 2*time.Second {
		t.Errorf("the call held the engine for %s", took)
	}
	h.clean()
}

// atTheVisitLimitFromAQueue runs a call that waits in a queue between two
// entries of a flow, the way a call comes back to a flow round after round,
// and hands it the visit count and flow time it would have after the
// rounds: the flow is entered for the 21st time while the call waits. The
// flow's own fallback is not a call flow. used is what the call has used of
// its flow time (limit 10 seconds) when it comes back.
func atTheVisitLimitFromAQueue(t *testing.T, used time.Duration) *harness {
	t.Helper()
	d := routeAfterMenu(10, 2, &calling.Destination{Kind: queues.Kind, ID: "1"})
	d.Fallback = &calling.Destination{Kind: KindExternal, ID: "back:1"}
	var h *harness
	within(t, 10*time.Second, func() {
		h = newHarness(t, d)
		addWaitingQueue(t, h, 9*time.Second, "1")
		h.callIn()
		// In the queue from the 2nd second to the 11th
		h.advance(5 * time.Second)
		if err := h.eng.WithCall(t.Context(), "c1", func(call *engine.Call) error {
			call.SetValue(valueVisits, strconv.Itoa(MaxVisits))
			call.SetValue(valueFlowTime, flowTime{used: used, limit: 10 * time.Second})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		h.advance(30 * time.Second)
	})
	return h
}

// With flow time left, the entry over the visit limit goes to the flow's
// fallback.
func TestTheEntryOverTheVisitLimitTakesTheFallbackWhileTheCallHasFlowTime(t *testing.T) {
	h := atTheVisitLimitFromAQueue(t, 2*time.Second)
	if !slices.Equal(h.externals, []string{KindExternal + ":back:1"}) {
		t.Errorf("the fallback took the call %v, want once", h.externals)
	}
	h.clean()
}

// When the call has used all its flow time, the entry over the visit limit
// ends it with "not available" and sends it nowhere: a fallback would get
// a call that no flow may hold any longer.
func TestTheEntryOverTheVisitLimitEndsTheCallWhenItsFlowTimeIsUsedUp(t *testing.T) {
	h := atTheVisitLimitFromAQueue(t, 10*time.Second)
	if len(h.externals) != 0 {
		t.Errorf("the call went to the fallback: %v", h.externals)
	}
	if !slices.Contains(h.plays(), "1400") {
		t.Errorf("the caller did not hear that the service is not available: %v", h.plays())
	}
	if h.trunk.Calls() != 0 {
		t.Error("the call goes on")
	}
	if _, last := flowSegments(h); last.Result != ResultLoopLimit {
		t.Errorf("the last flow segment is %+v, want the loop limit", last)
	}
	h.clean()
}
