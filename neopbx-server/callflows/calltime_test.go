package callflows

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

func TestQueueWaitPausesButDoesNotResetTheFlowLimit(t *testing.T) {
	first := waitingFlow(60, "2")
	first.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, first, waitingFlow(90, "1"))
	manager := queues.New(queues.Options{})
	manager.Register(harness.dests)
	if err := manager.Attach(t.Context(), harness.eng); err != nil {
		t.Fatal(err)
	}
	queue := queues.Queue{ID: "1", Number: "801", Name: "Support", Strategy: queues.Hunt,
		Ring: 15 * time.Second, StatsReset: queues.ResetNever, MaxWait: 120 * time.Second,
		Agents: []queues.Agent{{ExtensionID: "bob", Skill: 1}}, Timeout: engine.Ref{Kind: Kind, ID: "2"}}
	if err := manager.Load(t.Context(), queues.Snapshot{Queues: []queues.Queue{queue}}); err != nil {
		t.Fatal(err)
	}
	harness.callIn()
	harness.advance(179 * time.Second)
	before := len(harness.plays())
	harness.advance(2 * time.Second)
	if played := harness.plays()[before:]; !slices.Contains(played, "1000") {
		t.Fatalf("fallback did not play its menu after the queue: %v", played)
	}
	harness.advance(28 * time.Second)
	if harness.trunk.Calls() == 0 {
		t.Fatal("the fallback got less than its remaining 30 seconds")
	}
	harness.advance(5 * time.Second)
	if harness.trunk.Calls() != 0 {
		t.Fatal("the queue reset the time already spent in the first flow")
	}
	harness.clean()
}

// waitingFlow asks for a key without end and sends the call to the other
// flow when its time is up.
func waitingFlow(seconds int, other string) Document {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("menu", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1"}, TimeoutSeconds: 5}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "menu").edge("menu", "1", "bye").edge("menu", "timeout", "menu").edge("menu", "invalid", "menu").Document
	d.Limits.MaxSeconds = seconds
	d.Fallback = &calling.Destination{Kind: Kind, ID: other}
	return d
}

// Two flows that wait for a key and send the call to each other when their
// time is up: the call's time over all its flows ends at the longest of
// their max_seconds from the first entry (#1268), so the second flow gets
// what is left of it and the caller hears "not available" then, not after
// each flow's own time again and again.
func TestACallsTimeInAllItsFlowsEndsAtTheLongestLimit(t *testing.T) {
	var h *harness
	within(t, 20*time.Second, func() {
		h = newHarness(t, waitingFlow(60, "2"), waitingFlow(90, "1"))
		h.callIn()
		h.advance(61 * time.Second)
		if h.trunk.Calls() == 0 {
			t.Fatal("the call ended at the first flow's limit")
		}
		// The second flow's 90 seconds count from the first entry
		h.advance(35 * time.Second)
	})
	if h.trunk.Calls() != 0 {
		t.Fatal("the call goes on past 90 seconds from its first entry")
	}
	if !slices.Contains(h.plays(), "1400") {
		t.Errorf("the caller did not hear that the service is not available: %v", h.plays())
	}
	if n, last := flowSegments(h); n != 2 || last.Result != ResultLimit {
		t.Errorf("%d flow segments, the last %+v", n, last)
	}
	h.clean()
}
