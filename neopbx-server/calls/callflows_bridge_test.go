//go:build calls

package calls_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A caller who reaches a department's call flow over a bridge limited to
// that department types the number of an extension of another department:
// that phone never rings and the caller hears that the service is not
// available. A second caller types an extension of the flow's own
// department, which rings, and both talk (#2559).
func TestABridgeCallerTransfersInAFlowOnlyToTheBridgesDepartment(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, err := json.Marshal(v); must(t, err); return b }
	doc := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion, Limits: callflows.DefaultLimits,
		Variables: []callflows.Variable{{Name: "pin", Type: "string"}},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "pin", Type: callflows.TypeInput, Config: cfg(callflows.InputConfig{Prompts: []callflows.Item{{Prompt: "flow.enter_digits"}},
				Variable: "pin", MinDigits: 3, MaxDigits: 3, TimeoutSeconds: 10, DigitTimeoutSeconds: 5})},
			{ID: "go", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "number", Number: "{{pin}}"})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "pin"}, {From: "pin", Port: "valid", To: "go"},
			{From: "pin", Port: "invalid", To: "bye"}, {From: "pin", Port: "timeout", To: "bye"}}}
	prog, fs := callflows.Check(doc, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"flow.enter_digits": flowInputTone,
		"flow.not_available": flowByeTone, "general.goodbye": flowMenuTone}}
	rt := &callflows.Runtime{Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1},
		Program: prog}}, Speaker: speaker}
	hamburg, berlin := startBridgedWith(t, func(s *calls.Setup) {
		s.Extensions[0].DepartmentID = "1"
		s.Extensions = append(s.Extensions, calls.Extension{ID: "paul", Number: "202", Name: "Paul Lager", DepartmentID: "2",
			Devices: []calls.Device{{ID: "p1"}}})
		routing := s.Routing
		s.Routing = func(p *calls.PBX) *engine.Routing {
			r := routing(p)
			for id, t := range r.Trunks {
				t.Departments = map[string]int{"1": 0}
				r.Trunks[id] = t
			}
			r.Departments = map[engine.Ref]string{{Kind: callflows.Kind, ID: "1"}: "1"}
			return r
		}
		s.Resolve = func(number string) (engine.Destination, bool) {
			return engine.Destination{Kind: callflows.Kind, ID: "1", Number: number}, number == "700"
		}
		s.Engine = func(p *calls.PBX, cfg *engine.Config) {
			dests := engine.NewDestinations(20 * time.Second)
			dests.Register(callflows.Kind, rt)
			cfg.Destinations = dests
		}
	})
	t.Cleanup(rt.Wait)
	files := map[string][]byte{}
	for _, hz := range speaker.Frequencies() {
		files[fmt.Sprintf("neopbx/flow-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, 4*time.Second)
	}
	must(t, hamburg.Asterisk.Put(hamburg.Context(), sandbox.Upload{Dir: "/var/lib", Files: files}))
	ctx := berlin.Context()

	out, err := berlin.Phone("b1").Dial(ctx, "9700")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, flowInputTone))
	must(t, out.SendDTMF(ctx, "202"))
	must(t, out.Hears(ctx, flowByeTone))
	quiet, cancel := context.WithTimeout(ctx, 3*time.Second)
	if c, err := hamburg.Phone("p1").WaitCall(quiet); err == nil {
		cancel()
		t.Fatalf("Paul's phone in department 2 rang for a caller over the bridge of department 1: %+v", c.Remote())
	}
	cancel()
	if rec, err := hamburg.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	} else if rec.AnsweredBy != nil && rec.AnsweredBy.ExtensionID == "paul" {
		t.Errorf("record %+v", rec)
	}
	_, err = berlin.WaitEnded(ctx, "c1")
	must(t, err)

	out, err = berlin.Phone("b1").Dial(ctx, "9700")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, flowInputTone))
	must(t, out.SendDTMF(ctx, "201"))
	in, err := hamburg.Phone("h1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	if _, err := hamburg.WaitRecord(ctx, "c2", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	must(t, out.HearsOnly(ctx, hamburg.Phone("h1").Tone()))
	must(t, in.HearsOnly(ctx, berlin.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err := hamburg.WaitEnded(ctx, "c2")
	must(t, err)
	if rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "h1" {
		t.Errorf("record %+v", rec)
	}
	_, err = berlin.WaitEnded(ctx, "c2")
	must(t, err)
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}
