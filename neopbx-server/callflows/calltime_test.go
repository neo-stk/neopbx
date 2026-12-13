package callflows

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

func addWaitingQueue(t *testing.T, harness *harness, wait time.Duration, next string) {
	t.Helper()
	manager := queues.New(queues.Options{})
	manager.Register(harness.dests)
	if err := manager.Attach(t.Context(), harness.eng); err != nil {
		t.Fatal(err)
	}
	queue := queues.Queue{ID: "1", Number: "801", Name: "Support", Strategy: queues.Hunt,
		Ring: 15 * time.Second, StatsReset: queues.ResetNever, MaxWait: wait,
		Agents: []queues.Agent{{ExtensionID: "bob", Skill: 1}}, Timeout: engine.Ref{Kind: Kind, ID: next}}
	if err := manager.Load(t.Context(), queues.Snapshot{Queues: []queues.Queue{queue}}); err != nil {
		t.Fatal(err)
	}
}

func TestQueueWaitPausesButDoesNotResetTheFlowLimit(t *testing.T) {
	first := waitingFlow(60, "2")
	first.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, first, waitingFlow(90, "1"))
	addWaitingQueue(t, harness, 120*time.Second, "2")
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

func checkEndedAtFlowLimit(t *testing.T, harness *harness, wantWaits int) {
	t.Helper()
	record := harness.record("c1")
	waits := 0
	for _, segment := range record.Segments {
		if segment.Kind == queues.SegmentWait {
			waits++
		}
	}
	if waits != wantWaits || !record.Ended() || !slices.Contains(harness.plays(), "1400") {
		t.Fatalf("want %d queue waits, unavailable and hangup; got %d waits, prompts %v, ended %t", wantWaits, waits, harness.plays(), record.Ended())
	}
	if count, last := flowSegments(harness); count != 2 || last.Result != ResultLimit {
		t.Errorf("%d flow segments, the last %+v", count, last)
	}
	harness.clean()
}

func TestAQueueCannotSendAnExpiredMenuBackToTheQueue(t *testing.T) {
	menu := waitingFlow(5, "1")
	menu.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, menu)
	addWaitingQueue(t, harness, 9*time.Second, "1")
	harness.callIn()
	harness.advance(time.Minute)
	checkEndedAtFlowLimit(t, harness, 1)
}

func TestAFlowWithoutTimeCannotParkTheCallerInItsFallbackQueue(t *testing.T) {
	second := waitingFlow(5, "1")
	second.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, waitingFlow(5, "2"), second)
	addWaitingQueue(t, harness, 0, "1")
	harness.callIn()
	harness.advance(8 * time.Second)
	checkEndedAtFlowLimit(t, harness, 0)
}

func TestTheTotalFlowLimitEndsTheCallInsteadOfQueuingIt(t *testing.T) {
	second := waitingFlow(10, "1")
	second.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, waitingFlow(5, "2"), second)
	addWaitingQueue(t, harness, 0, "1")
	harness.callIn()
	harness.advance(13 * time.Second)
	checkEndedAtFlowLimit(t, harness, 0)
}

func TestTheTotalFlowLimitWinsATieWithTheSecondFlowsLimit(t *testing.T) {
	first := newFlow().node("start", TypeStart, StartConfig{}).
		node("menu", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1"}, TimeoutSeconds: 3}).
		node("next", TypeTransfer, TransferConfig{Target: "number", Number: "701"}).
		edge("start", "next", "menu").edge("menu", "1", "next").edge("menu", "timeout", "next").edge("menu", "invalid", "next").Document
	first.Limits.MaxSeconds = 10
	second := waitingFlow(5, "1")
	second.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, first, second)
	addWaitingQueue(t, harness, 0, "1")
	harness.callIn()
	harness.advance(13 * time.Second)
	checkEndedAtFlowLimit(t, harness, 0)
}

func TestTheFlowLimitWinsWhenTheMenuTimeoutArrivesFirst(t *testing.T) {
	harness := newHarness(t, waitingFlow(5, "2"), waitingFlow(12, "1"))
	harness.callIn()
	harness.advance(7 * time.Second)
	if err := harness.eng.WithCall(t.Context(), "c1", func(call *engine.Call) error {
		call.After("limit", 5*time.Second)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	harness.advance(8 * time.Second)
	if played := harness.plays(); !slices.Equal(played, []string{"1000", "1000", "1400"}) {
		t.Fatalf("want one menu per flow then unavailable, got %v", played)
	}
	checkEndedAtFlowLimit(t, harness, 0)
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
