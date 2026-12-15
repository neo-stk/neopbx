//go:build calls

package calls_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

func internalFlowSetup() calls.Setup {
	return calls.Setup{Extensions: queueUsers(), Resolve: func(number string) (engine.Destination, bool) {
		return engine.Destination{Kind: callflows.Kind, ID: "1", Number: number}, number == "700"
	}}
}

type delayedFlowRecording struct {
	asterisk.Recordings
	ready <-chan struct{}
}

func (recording delayedFlowRecording) StoredRecording(ctx context.Context, name string, writer io.Writer) error {
	select {
	case <-recording.ready:
		return recording.Recordings.StoredRecording(ctx, name, writer)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestHangupBeforeTheFlowLimitKeepsTheNoticeOnAsterisk(t *testing.T) {
	t.Parallel()
	checkFlowMessageOnAsterisk(t, true)
}

func TestFlowExpiryKeepsTheMessageOnAsterisk(t *testing.T) {
	t.Parallel()
	checkFlowMessageOnAsterisk(t, false)
}

func checkFlowMessageOnAsterisk(t *testing.T, hangUp bool) {
	t.Helper()
	doc := messageDocument(false)
	doc.Limits.MaxSeconds = 8
	program, findings := callflows.Check(doc, callflows.Env{})
	if callflows.HasErrors(findings) {
		t.Fatalf("flow: %+v", findings)
	}
	mails := &mailBox{}
	recording := make(chan struct{}, 1)
	runtime := &callflows.Runtime{Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: program}},
		Mailer: mails, Outbox: testFlowOutbox{}, Waiting: func(_, _, _ string) { recording <- struct{}{} },
		Speaker: callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone,
			"general.goodbye": flowByeTone, "flow.not_available": flowInputTone}}}
	setup := internalFlowSetup()
	setup.PhoneTimeout = 30 * time.Second
	pbx := startWith(t, setup, runtime)
	ctx := pbx.Context()
	ready := make(chan struct{})
	release := sync.OnceFunc(func() { close(ready) })
	defer release()
	if hangUp {
		runtime.SetRecordings(delayedFlowRecording{Recordings: pbx.ARI(), ready: ready})
	} else {
		runtime.SetRecordings(pbx.ARI())
	}
	call, err := pbx.Phone("a1").Dial(ctx, "700")
	must(t, err)
	must(t, call.WaitAnswered(ctx))
	afterLimit := time.Now().Add(9 * time.Second)
	must(t, call.Hears(ctx, flowMenuTone))
	select {
	case <-recording:
	case <-ctx.Done():
		t.Fatal("the recording did not start")
	}
	wantResult := callflows.ResultLimit
	if hangUp {
		time.Sleep(2 * time.Second)
		must(t, call.Hangup(ctx))
		wantResult = "left"
	} else {
		must(t, call.Hears(ctx, flowInputTone))
	}
	record, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if hangUp {
		if record.EndedBy != engine.EndedByCaller || record.EndedAt.Sub(flowSegment(t, record).StartedAt) >= 8*time.Second {
			t.Errorf("the call ended at %v by %s, want caller hangup before expiry", record.EndedAt.Sub(flowSegment(t, record).StartedAt), record.EndedBy)
		}
		time.Sleep(time.Until(afterLimit))
	}
	release()
	runtime.Wait()
	record, _ = pbx.Journal.Get("c1")
	if segment := flowSegment(t, record); segment.Result != wantResult || segment.Detail != "start,rec,mail" {
		t.Errorf("flow result %s, path %s", segment.Result, segment.Detail)
	}
	const name = "callflows/1-c1-1"
	if sent := mails.all(); !slices.Equal(sent, []string{"office@fernhill.example|Message from 201|Recording " + name}) {
		t.Errorf("message notices %q", sent)
	}
	var file bytes.Buffer
	must(t, pbx.ARI().StoredRecording(ctx, name, &file))
	signal, err := audio.ReadWAV(file.Bytes(), time.Minute)
	must(t, err)
	if heard := audio.Heard(signal, callflows.DefaultQuietLevel); heard < time.Second || signal.Duration() > 5*time.Second {
		t.Errorf("recording has %v of speech in %v, want only speech before the limit", heard, signal.Duration())
	}
	pbx.AssertIdle(ctx)
}

func TestQueueWaitDoesNotUseTheFallbackFlowsTime(t *testing.T) {
	t.Parallel()
	flow := func(id int64, kind string, config any) *callflows.Running {
		data, err := json.Marshal(config)
		must(t, err)
		doc := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
			Limits: callflows.Limits{MaxSeconds: 5},
			Nodes: []callflows.Node{{ID: "start", Type: callflows.TypeStart, Config: json.RawMessage(`{}`)},
				{ID: "action", Type: kind, Config: data}},
			Edges: []callflows.Edge{{From: "start", Port: "next", To: "action"}}}
		program, findings := callflows.Check(doc, callflows.Env{})
		if callflows.HasErrors(findings) {
			t.Fatalf("flow %d: %+v", id, findings)
		}
		return &callflows.Running{Flow: callflows.Flow{ID: id, DepartmentID: 1, PublishedVersion: 1}, Program: program}
	}
	runtime := &callflows.Runtime{Flows: flowStore{
		1: flow(1, callflows.TypeTransfer, callflows.TransferConfig{Target: "number", Number: "801"}),
		2: flow(2, callflows.TypeDisconnect, callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}}),
	}, Speaker: callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{
		"general.goodbye": flowByeTone, "flow.not_available": flowInputTone,
	}}}
	setup := internalFlowSetup()
	_, attach := withQueues(t, support(func(queue *queues.Queue) {
		queue.Agents = []queues.Agent{{ExtensionID: "bob", Skill: 1}}
		queue.MaxWait = 7 * time.Second
		queue.Timeout = engine.Ref{Kind: callflows.Kind, ID: "2"}
	}))
	setup.RunInEngine = func(config *engine.Config) func(*engine.Engine) {
		start := attach(config)
		config.Destinations.Register(callflows.Kind, runtime)
		// A goodbye that never plays says why in the log (#1643)
		tracePlays(t, config)
		return start
	}
	pbx := startWith(t, setup, runtime)
	ctx := pbx.Context()
	call, err := pbx.Phone("a1").Dial(ctx, "700")
	must(t, err)
	must(t, call.WaitAnswered(ctx))
	must(t, call.Hears(ctx, calls.MusicOnHoldTones[0]))
	must(t, call.Hears(ctx, flowByeTone))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

func TestACallsTimeInAllItsFlowsEndsOnAsterisk(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	waiting := func(seconds int, timeout string) callflows.Document {
		d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
			Limits: callflows.DefaultLimits,
			Nodes: []callflows.Node{
				{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
				{ID: "menu", Type: callflows.TypeMenu, Config: cfg(callflows.MenuConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}},
					Options: []string{"1"}, TimeoutSeconds: 3})},
				{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
			},
			Edges: []callflows.Edge{{From: "start", Port: "next", To: "menu"}, {From: "menu", Port: "1", To: "bye"},
				{From: "menu", Port: "timeout", To: timeout}, {From: "menu", Port: "invalid", To: "menu"}}}
		d.Limits.MaxSeconds = seconds
		return d
	}
	program := func(d callflows.Document) *callflows.Program {
		prog, fs := callflows.Check(d, callflows.Env{})
		if callflows.HasErrors(fs) {
			t.Fatalf("the flow has problems: %+v", fs)
		}
		return prog
	}
	first := waiting(9, "next")
	first.Nodes = append(first.Nodes, callflows.Node{ID: "next", Type: callflows.TypeTransfer,
		Config: cfg(callflows.TransferConfig{Target: "destination", Destination: &calling.Destination{Kind: callflows.Kind, ID: "2"}})})
	flows := flowStore{
		1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: program(first)},
		2: {Flow: callflows.Flow{ID: 2, Number: "701", DepartmentID: 1, PublishedVersion: 1}, Program: program(waiting(10, "menu"))},
	}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone,
		"general.goodbye": flowByeTone, "flow.not_available": flowInputTone}}
	pbx := startWith(t, internalFlowSetup(), &callflows.Runtime{Flows: flows, Speaker: speaker})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "700")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	answered := time.Now()
	must(t, out.Hears(ctx, flowMenuTone))
	must(t, out.Hears(ctx, flowInputTone))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if took := time.Since(answered); took < 8*time.Second || took > 18*time.Second {
		t.Errorf("the call ended %v after it was answered, want about ten seconds", took)
	}
	n := 0
	var last string
	for _, s := range rec.Segments {
		if s.Kind == callflows.SegmentCallFlow {
			n++
			last = s.Result
		}
	}
	if n != 2 || last != callflows.ResultLimit {
		t.Errorf("%d flow segments, the last %q", n, last)
	}
}

// The agent login step through the real Asterisk (#544): Bob, an agent of
// Support, calls a flow that logs him out of it and hears the goodbye of
// the way for agents, and Support no longer counts him; Alice, who is no
// agent there, takes the other way and hears its prompt.
func TestACallFlowLogsTheCallingAgentOutOnAsterisk(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	doc := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion, Limits: callflows.DefaultLimits,
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "out", Type: callflows.TypeAgentLogin, Config: cfg(callflows.AgentLoginConfig{Action: "logout", QueueID: "q1"})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
			{ID: "no", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "flow.enter_digits"}}})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "out"}, {From: "out", Port: "done", To: "bye"}, {From: "out", Port: "not_agent", To: "no"}}}
	program, findings := callflows.Check(doc, callflows.Env{})
	if callflows.HasErrors(findings) {
		t.Fatalf("the flow has problems: %+v", findings)
	}
	m, attach := withQueues(t, support(nil))
	runtime := &callflows.Runtime{Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, DepartmentID: 1, PublishedVersion: 1}, Program: program}},
		Speaker: callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{
			"general.goodbye": flowByeTone, "flow.enter_digits": flowInputTone,
		}}, AgentLogin: m.AgentLogin}
	setup := internalFlowSetup()
	setup.RunInEngine = func(config *engine.Config) func(*engine.Engine) {
		start := attach(config)
		config.Destinations.Register(callflows.Kind, runtime)
		return start
	}
	pbx := startWith(t, setup, runtime)
	ctx := pbx.Context()
	state := func(ext string) queues.AgentState {
		live, err := m.Live(ctx, "q1")
		must(t, err)
		for _, a := range live.Members {
			if a.ExtensionID == ext {
				return a.State
			}
		}
		return ""
	}
	if s := state("bob"); s != queues.AgentAvailable {
		t.Fatalf("bob starts %s", s)
	}
	bob, err := pbx.Phone("b1").Dial(ctx, "700")
	must(t, err)
	must(t, bob.WaitAnswered(ctx))
	must(t, bob.Hears(ctx, flowByeTone))
	if s := state("bob"); s != queues.AgentLoggedOut {
		t.Errorf("after the flow bob is %s, want logged out", s)
	}
	alice, err := pbx.Phone("a1").Dial(ctx, "700")
	must(t, err)
	must(t, alice.WaitAnswered(ctx))
	must(t, alice.Hears(ctx, flowInputTone))
	if s := state("carol"); s != queues.AgentAvailable {
		t.Errorf("carol is %s after alice's call, want available", s)
	}
	pbx.AssertIdle(ctx)
}
