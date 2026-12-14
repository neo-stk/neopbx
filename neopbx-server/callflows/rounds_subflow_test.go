package callflows

import (
	"slices"
	"testing"
	"time"
)

// A flow that runs a sub-flow again each time it comes back sends the call
// round without waiting: every run and every way back is an entry, so the
// visit limit ends it, the caller hears "not available" and the call ends.
func TestAFlowThatRunsItsSubFlowAgainAndAgainEndsTheCall(t *testing.T) {
	main := newFlow().node("start", TypeStart, StartConfig{}).
		node("run", TypeSubFlow, SubFlowConfig{FlowID: "2"}).node("bye", TypeDisconnect, bye()).
		edge("start", "next", "run").edge("run", "done", "run").edge("run", "error", "bye").Document
	sub := newFlow().node("start", TypeStart, StartConfig{}).node("back", TypeGoBack, GoBackConfig{}).
		edge("start", "next", "back").Document
	var h *harness
	within(t, 10*time.Second, func() {
		h = newHarness(t, main, sub)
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
