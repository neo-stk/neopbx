package callflows

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/audio"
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

type heldMessage struct {
	asterisk.Recordings
	ready <-chan struct{}
}

func (message heldMessage) StoredRecording(ctx context.Context, name string, writer io.Writer) error {
	select {
	case <-message.ready:
		return message.Recordings.StoredRecording(ctx, name, writer)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestHangupStopsChargingTimeWhileTheMessageIsChecked(t *testing.T) {
	checkMessageAtFlowLimit(t, true, true)
}

func TestFlowExpiryStopsRecordingBeforeUnavailable(t *testing.T) {
	t.Run("immediate read", func(t *testing.T) { checkMessageAtFlowLimit(t, false, false) })
	t.Run("read after unavailable", func(t *testing.T) { checkMessageAtFlowLimit(t, false, true) })
}

func TestMessageAtTheStepLimitCannotPlayUnavailableTwice(t *testing.T) {
	doc := recordFlow().Document
	doc.Limits.MaxSeconds = 7
	harness := newHarness(t, doc)
	harness.callIn()
	harness.advance(6 * time.Second)
	if err := harness.eng.WithCall(t.Context(), "c1", func(call *engine.Call) error {
		call.SetValue(valueCallSteps, strconv.Itoa(maxCallSteps))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	harness.advance(3 * time.Second)
	checkEndedAtFlowLimit(t, harness, 1, 0)
}

func checkMessageAtFlowLimit(t *testing.T, hangUp, holdRead bool) {
	t.Helper()
	doc := newFlow().variable("message", "string", "").variable("who", "string", "").node("start", TypeStart, StartConfig{}).
		node("rec", TypeRecord, RecordConfig{Prompts: prompt("flow.record_after_tone"), Beep: true, Variable: "message", MaxSeconds: 30}).
		node("find", TypeLookup, LookupConfig{Provider: "phonebook", Number: "caller.number", NameVariable: "who", WhileWaiting: prompt("ivr.welcome")}).
		node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "Message from {{who}}", Body: "{{message}}"}).
		node("person", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		edge("start", "next", "rec").edge("rec", "recorded", "find").edge("rec", "empty", "person").
		edge("find", "found", "mail").edge("find", "not_found", "mail").edge("mail", "sent", "person").edge("mail", "failed", "person").Document
	doc.Limits.MaxSeconds = 7
	doc.Fallback = toBob()
	const name = "callflows/1-c1-1"
	for _, sound := range []string{"speech", "silence"} {
		t.Run(sound, func(t *testing.T) {
			harness := newHarness(t, doc)
			ready := make(chan struct{})
			release := sync.OnceFunc(func() { close(ready) })
			defer release()
			if holdRead {
				harness.rt.SetRecordings(heldMessage{Recordings: harness.ast, ready: ready})
			}
			harness.callIn()
			harness.advance(4 * time.Second)
			if sound == "silence" {
				if err := harness.ast.MuteRecording(t.Context(), name); err != nil {
					t.Fatal(err)
				}
			}
			duration := 3 * time.Second
			if hangUp {
				duration = 2800 * time.Millisecond
				harness.advance(duration)
				harness.trunk.HangUp()
			} else {
				harness.clk.Advance(duration)
			}
			if err := harness.eng.Sync(t.Context()); err != nil {
				t.Fatal(err)
			}
			if hangUp {
				harness.clk.Advance(400 * time.Millisecond)
			} else {
				if !slices.Equal(harness.plays(), []string{"1700+1800", "1400"}) {
					t.Errorf("prompts at the deadline: %v", harness.plays())
				}
				if !holdRead {
					harness.settle()
				}
				harness.clk.Advance(2 * time.Second)
				if err := harness.eng.Sync(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			release()
			harness.settle()
			segment := harness.flowSegment(harness.record("c1"))
			if hangUp {
				if segment.Result != "left" || slices.Contains(harness.plays(), "1400") {
					t.Errorf("after hangup: %s, prompts %v", segment.Result, harness.plays())
				}
			} else {
				checkEndedAtFlowLimit(t, harness, 1, 0)
			}
			if harness.ast.Did("originate") {
				t.Error("the caller-free path rang a person")
			}
			if sound == "silence" {
				if len(harness.mailer.sent) != 0 || !harness.ast.Did("delete-stored-recording "+name) || segment.Detail != "start,rec" {
					t.Errorf("silent message: %v, path %s, actions %v", harness.mailer.sent, segment.Detail, harness.ast.Actions())
				}
			} else {
				if !slices.Equal(harness.mailer.sent, []string{"office@fernhill.example|Message from Ben Schulz|" + name}) || segment.Detail != "start,rec,find,mail" {
					t.Errorf("spoken message: %v, path %s", harness.mailer.sent, segment.Detail)
				}
				var file bytes.Buffer
				if err := harness.ast.StoredRecording(t.Context(), name, &file); err != nil {
					t.Fatal(err)
				}
				signal, err := audio.ReadWAV(file.Bytes(), time.Minute)
				if err != nil || audio.Heard(signal, DefaultQuietLevel) != duration || signal.Duration() != duration {
					t.Errorf("want %v of usable speech, got %v: %v", duration, signal.Duration(), err)
				}
			}
			harness.clean()
		})
	}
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

// A queue that gives up on its caller sends them to a flow that says
// goodbye. Asterisk lets the caller out of the queue's holding bridge a
// moment after it answered the request to destroy it; a prompt asked for
// in that moment is lost (#1643). The flow's prompt plays all the same.
func TestAFlowAfterAQueuePlaysOnceTheCallerLeftTheHoldingBridge(t *testing.T) {
	first := newFlow().node("start", TypeStart, StartConfig{}).
		node("queue", TypeTransfer, TransferConfig{Target: "destination", Destination: &calling.Destination{Kind: queues.Kind, ID: "1"}}).
		edge("start", "next", "queue").Document
	second := newFlow().node("start", TypeStart, StartConfig{}).node("bye", TypeDisconnect, bye()).edge("start", "next", "bye").Document
	harness := newHarness(t, first, second)
	harness.ast.SetHoldLeaveDelay(300 * time.Millisecond)
	addWaitingQueue(t, harness, 5*time.Second, "2")
	harness.callIn()
	// The queue gives up after 5 s; the caller is out of its bridge 300 ms
	// later, and the goodbye starts then, not only after Enter's longest
	// wait
	harness.advance(5500 * time.Millisecond)
	if !slices.Contains(harness.plays(), "1100") {
		t.Fatalf("the caller did not hear the goodbye after the queue: %v", harness.ast.Actions())
	}
	harness.advance(10 * time.Second)
	harness.clean()
}

// A call blind-transferred to a flow waits with music while it is routed;
// the flow stops it before it talks, so the caller hears the flow alone
// (as after a parked call comes back, #1643).
func TestAFlowStopsTheMusicOfATransferBeforeItTalks(t *testing.T) {
	flow := newFlow().node("start", TypeStart, StartConfig{}).node("hello", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		node("bye", TypeDisconnect, bye()).edge("start", "next", "hello").edge("hello", "next", "bye").Document
	harness := newHarness(t, flow)
	harness.alice.Dial("202")
	harness.settle()
	harness.bob.Answer()
	harness.advance(time.Second)
	if !harness.alice.TalksTo(harness.bob) {
		t.Fatal("alice and bob do not talk")
	}
	if !harness.bob.Transfer("700") {
		t.Fatal("bob could not transfer")
	}
	harness.settle()
	actions := harness.ast.Actions()
	moh, stop, play := -1, -1, -1
	for i, a := range actions {
		switch {
		case strings.HasPrefix(a, "bridge-moh c1 "):
			moh = i
		case strings.HasPrefix(a, "bridge-stop-moh c1"):
			stop = i
		case strings.HasPrefix(a, "play ") && strings.Contains(a, "/1000") && play < 0:
			play = i
		}
	}
	if moh < 0 || play < 0 || stop < moh || stop > play {
		t.Fatalf("the transfer's music did not stop before the flow played (music %d, stop %d, play %d): %v", moh, stop, play, actions)
	}
	harness.advance(10 * time.Second)
	harness.clean()
}
