package callflows

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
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

func routeAfterMenu(limit, wait int, destination *calling.Destination) Document {
	doc := newFlow().node("start", TypeStart, StartConfig{}).
		node("menu", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1"}, TimeoutSeconds: wait}).
		node("next", TypeTransfer, TransferConfig{Target: "destination", Destination: destination}).
		edge("start", "next", "menu").edge("menu", "1", "next").edge("menu", "timeout", "next").edge("menu", "invalid", "next").Document
	doc.Limits.MaxSeconds = limit
	return doc
}

func TestQueueWaitPausesButDoesNotResetTheFlowLimit(t *testing.T) {
	first := routeAfterMenu(61, 58, &calling.Destination{Kind: queues.Kind, ID: "1"})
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

func checkEndedAtFlowLimit(t *testing.T, harness *harness, wantFlows, wantWaits int) {
	t.Helper()
	record := harness.record("c1")
	waits := 0
	for _, segment := range record.Segments {
		if segment.Kind == queues.SegmentWait {
			waits++
		}
	}
	played := harness.plays()
	if waits != wantWaits || !record.Ended() || record.EndedBy != engine.EndedBySystem {
		t.Fatalf("want %d queue waits and system hangup; got %d waits, prompts %v, ended by %q", wantWaits, waits, played, record.EndedBy)
	}
	if len(played) == 0 || slices.Index(played, "1400") != len(played)-1 {
		t.Errorf("want unavailable once at the end, got %v", played)
	}
	if count, last := flowSegments(harness); count != wantFlows || last.Result != ResultLimit || record.EndedAt.Sub(last.EndedAt) != 2*time.Second {
		t.Errorf("%d flow segments, the last %+v", count, last)
	}
	harness.clean()
}

func TestAQueueCannotSendAnExpiredMenuBackToTheQueue(t *testing.T) {
	menu := routeAfterMenu(5, 2, &calling.Destination{Kind: queues.Kind, ID: "1"})
	menu.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, menu)
	addWaitingQueue(t, harness, 9*time.Second, "1")
	harness.callIn()
	harness.advance(time.Minute)
	checkEndedAtFlowLimit(t, harness, 2, 1)
}

func TestExpiredReentryRunsNoNodes(t *testing.T) {
	menu := routeAfterMenu(5, 2, &calling.Destination{Kind: queues.Kind, ID: "1"})
	menu.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, menu)
	addWaitingQueue(t, harness, 9*time.Second, "1")
	harness.callIn()
	harness.advance(5 * time.Second)
	if err := harness.eng.WithCall(t.Context(), "c1", func(call *engine.Call) error {
		call.SetValue(valueFlowTime, flowTime{used: 5 * time.Second, limit: 5 * time.Second})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	harness.advance(time.Minute)
	checkEndedAtFlowLimit(t, harness, 2, 1)
	if _, last := flowSegments(harness); last.Detail != "" {
		t.Errorf("expired flow ran %s", last.Detail)
	}
}

func TestAFlowWithoutTimeCannotParkTheCallerInItsFallbackQueue(t *testing.T) {
	second := waitingFlow(5, "1")
	second.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, waitingFlow(5, "2"), second)
	addWaitingQueue(t, harness, 0, "1")
	harness.callIn()
	harness.advance(8 * time.Second)
	checkEndedAtFlowLimit(t, harness, 1, 0)
}

func TestTheTotalFlowLimitEndsTheCallInsteadOfQueuingIt(t *testing.T) {
	second := waitingFlow(10, "1")
	second.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, routeAfterMenu(6, 3, &calling.Destination{Kind: Kind, ID: "2"}), second)
	addWaitingQueue(t, harness, 0, "1")
	harness.callIn()
	harness.advance(13 * time.Second)
	checkEndedAtFlowLimit(t, harness, 2, 0)
}

func TestTheTotalFlowLimitWinsATieWithTheSecondFlowsLimit(t *testing.T) {
	first := routeAfterMenu(10, 3, &calling.Destination{Kind: Kind, ID: "2"})
	second := waitingFlow(5, "1")
	second.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, first, second)
	addWaitingQueue(t, harness, 0, "1")
	harness.callIn()
	harness.advance(13 * time.Second)
	checkEndedAtFlowLimit(t, harness, 2, 0)
}

func TestTheFlowLimitWinsWhenTheMenuTimeoutArrivesFirst(t *testing.T) {
	harness := newHarness(t, routeAfterMenu(6, 3, &calling.Destination{Kind: Kind, ID: "2"}), waitingFlow(12, "1"))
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
	checkEndedAtFlowLimit(t, harness, 2, 0)
}

func TestFirstFlowLimitWinsInEitherTimerOrder(t *testing.T) {
	for _, first := range []string{"limit", "input"} {
		t.Run(first, func(t *testing.T) {
			menu := routeAfterMenu(5, 3, toBob())
			menu.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
			harness := newHarness(t, menu)
			addWaitingQueue(t, harness, 0, "1")
			harness.callIn()
			harness.advance(2 * time.Second)
			if first == "input" {
				if err := harness.eng.WithCall(t.Context(), "c1", func(call *engine.Call) error {
					call.After("limit", 3*time.Second)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			harness.advance(3 * time.Second)
			if harness.bob.Ringing() || !slices.Equal(harness.plays(), []string{"1000", "1400"}) {
				t.Errorf("at the deadline: ringing %t, prompts %v", harness.bob.Ringing(), harness.plays())
			}
			harness.advance(24 * time.Hour)
			checkEndedAtFlowLimit(t, harness, 1, 0)
		})
	}
}

func TestAZeroDurationTransferDoesNotDisableTheFlowLimit(t *testing.T) {
	first := newFlow().node("start", TypeStart, StartConfig{}).
		node("next", TypeTransfer, TransferConfig{Target: "number", Number: "701"}).edge("start", "next", "next").Document
	first.Limits.MaxSeconds = 5
	second := routeAfterMenu(5, 3, toBob())
	second.Fallback = &calling.Destination{Kind: queues.Kind, ID: "1"}
	harness := newHarness(t, first, second)
	addWaitingQueue(t, harness, 0, "1")
	harness.callIn()
	harness.advance(24 * time.Hour)
	checkEndedAtFlowLimit(t, harness, 2, 0)
}

func TestFlowLimitWinsInEitherEventOrder(t *testing.T) {
	for _, action := range []string{"play", "goodbye", "key"} {
		for _, first := range []string{"event", "limit"} {
			t.Run(action+"/"+first, func(t *testing.T) {
				second := routeAfterMenu(7, 5, toBob())
				switch action {
				case "play":
					second = newFlow().node("start", TypeStart, StartConfig{}).
						node("play", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
						node("queue", TypeTransfer, TransferConfig{Target: "destination", Destination: &calling.Destination{Kind: queues.Kind, ID: "1"}}).
						edge("start", "next", "play").edge("play", "next", "queue").Document
				case "goodbye":
					second = newFlow().node("start", TypeStart, StartConfig{}).node("bye", TypeDisconnect, bye()).edge("start", "next", "bye").Document
				}
				second.Limits.MaxSeconds = 7
				harness := newHarness(t, routeAfterMenu(6, 3, &calling.Destination{Kind: Kind, ID: "2"}), second)
				addWaitingQueue(t, harness, 0, "1")
				var active *app
				harness.dests.Register(Kind, engine.ResolverFunc(func(call *engine.Call, ref engine.Ref) (engine.Application, error) {
					resolved, err := harness.rt.Resolve(call, ref)
					active, _ = resolved.(*app)
					return resolved, err
				}))
				harness.callIn()
				harness.advance(5 * time.Second)
				if err := harness.eng.WithCall(t.Context(), "c1", func(call *engine.Call) error {
					var event asterisk.Event = asterisk.PlaybackFinished{Playback: asterisk.Playback{ID: active.playback}}
					if action == "key" {
						event = asterisk.ChannelDTMF{Digit: "1"}
					}
					harness.clk.Advance(2 * time.Second)
					if first == "limit" {
						active.Timer(call, "limit")
					}
					active.Event(call, call.Caller(), event)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				harness.settle()
				if harness.bob.Ringing() || !slices.Contains(harness.plays(), "1400") {
					t.Errorf("at the deadline: ringing %t, prompts %v", harness.bob.Ringing(), harness.plays())
				}
				harness.advance(24 * time.Hour)
				checkEndedAtFlowLimit(t, harness, 2, 0)
			})
		}
	}
}

func TestAKeyBeforeTheLimitStillTransfers(t *testing.T) {
	harness := newHarness(t, routeAfterMenu(5, 3, toBob()))
	harness.callIn()
	harness.advance(4500 * time.Millisecond)
	harness.trunk.SendDTMF("1")
	harness.settle()
	if !harness.bob.Ringing() {
		t.Fatal("the call did not reach Bob with half a second left")
	}
	harness.bob.Answer()
	harness.advance(time.Minute)
	if harness.trunk.Calls() != 1 || slices.Contains(harness.plays(), "1400") {
		t.Fatal("the old deadline interrupted the conversation")
	}
	harness.trunk.HangUp()
	harness.clean()
}

func TestFlowExpiryStopsRecordingBeforeUnavailable(t *testing.T) {
	doc := recordFlow().Document
	doc.Limits.MaxSeconds = 5
	harness := newHarness(t, doc)
	harness.callIn()
	harness.advance(5 * time.Second)
	if !harness.ast.Did("cancel-recording callflows/1-c1-1") || !slices.Contains(harness.plays(), "1400") {
		t.Fatalf("want the recording stopped and unavailable playing, got %v", harness.ast.Actions())
	}
	harness.advance(2 * time.Second)
	checkEndedAtFlowLimit(t, harness, 1, 0)
}

func waitingFlow(seconds int, other string) Document {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("menu", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1"}, TimeoutSeconds: 5}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "menu").edge("menu", "1", "bye").edge("menu", "timeout", "menu").edge("menu", "invalid", "menu").Document
	d.Limits.MaxSeconds = seconds
	d.Fallback = &calling.Destination{Kind: Kind, ID: other}
	return d
}

func TestACallsTimeInAllItsFlowsEndsAtTheLongestLimit(t *testing.T) {
	var h *harness
	within(t, 20*time.Second, func() {
		h = newHarness(t, routeAfterMenu(61, 58, &calling.Destination{Kind: Kind, ID: "2"}), waitingFlow(90, "1"))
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
