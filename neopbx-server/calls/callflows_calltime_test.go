//go:build calls

package calls_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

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
	setup := outsideSetup(func(routing *engine.Routing) {
		did := routing.DIDs[carriersim.RegistrationDID(1)]
		did.Destination = engine.Ref{Kind: callflows.Kind, ID: "1"}
		routing.DIDs[did.Number] = did
	})
	_, attach := withQueues(t, support(func(queue *queues.Queue) {
		queue.Agents = []queues.Agent{{ExtensionID: "bob", Skill: 1}}
		queue.MaxWait = 7 * time.Second
		queue.Timeout = engine.Ref{Kind: callflows.Kind, ID: "2"}
	}))
	setup.RunInEngine = func(config *engine.Config) func(*engine.Engine) {
		start := attach(config)
		config.Destinations.Register(callflows.Kind, runtime)
		return start
	}
	pbx := startWith(t, setup, runtime)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	call, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	must(t, call.WaitAnswered(ctx))
	must(t, call.Hears(ctx, calls.MusicOnHoldTones[0]))
	must(t, call.Hears(ctx, flowByeTone))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// A call's time in flows on the real Asterisk (#1268): two flows that wait
// for a key and send the call to each other at their limit, 6 and 10
// seconds. The second flow gets what is left of the longest limit counted
// from the first entry, so the caller hears "not available" about ten
// seconds after the call came in and the call ends.
func TestACallsTimeInAllItsFlowsEndsOnAsterisk(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	waiting := func(seconds int, other string) callflows.Document {
		d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
			Limits: callflows.DefaultLimits, Fallback: &calling.Destination{Kind: callflows.Kind, ID: other},
			Nodes: []callflows.Node{
				{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
				{ID: "menu", Type: callflows.TypeMenu, Config: cfg(callflows.MenuConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}},
					Options: []string{"1"}, TimeoutSeconds: 3})},
				{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
			},
			Edges: []callflows.Edge{{From: "start", Port: "next", To: "menu"}, {From: "menu", Port: "1", To: "bye"},
				{From: "menu", Port: "timeout", To: "menu"}, {From: "menu", Port: "invalid", To: "menu"}}}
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
	flows := flowStore{
		1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: program(waiting(6, "2"))},
		2: {Flow: callflows.Flow{ID: 2, Number: "701", DepartmentID: 1, PublishedVersion: 1}, Program: program(waiting(10, "1"))},
	}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone,
		"general.goodbye": flowByeTone, "flow.not_available": flowInputTone}}
	pbx := startFlowWith(t, flows, speaker)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	answered := time.Now()
	must(t, out.Hears(ctx, flowMenuTone))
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
