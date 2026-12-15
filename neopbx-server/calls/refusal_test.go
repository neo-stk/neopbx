//go:build calls

package calls_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// TestARefusedCallPlaysItsPromptAsEarlyMedia: a phone that dials a number
// nobody has hears the refusal's prompt before the call is refused
// (#276): Asterisk sends 183 with audio that follows the prompt's file,
// the call is never answered, and the phone gets 404 at the end.
func TestARefusedCallPlaysItsPromptAsEarlyMedia(t *testing.T) {
	t.Parallel()
	lib, enc, uploads := promptSetup(t)
	player := prompts.Player{Library: lib, Languages: []string{"de"}}
	var asked string
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", Codecs: []phonefarm.Codec{phonefarm.PCMU}}}},
		},
		Uploads: uploads,
		Engine: func(p *calls.PBX, cfg *engine.Config) {
			// The test pack has one prompt; every refusal plays it.
			cfg.Announcements = engine.AnnouncementsFunc(func(c *engine.Call, prompt string) []string {
				asked = prompt
				media, err := player.Media(prompts.Say("unavailable.person", nil))
				if err != nil {
					return nil
				}
				return media
			})
		},
	})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "999")
	must(t, err)
	must(t, out.WaitRinging(ctx))
	must(t, out.HearsOtherAudio(ctx))
	code, err := out.WaitFailed(ctx)
	must(t, err)
	if code != 404 {
		t.Errorf("the refused call ended with %d, want 404", code)
	}
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeUnknownNumber, engine.EndedBySystem)
	if asked != engine.PromptUnknown {
		t.Errorf("the engine asked for %q, want %q", asked, engine.PromptUnknown)
	}
	var got []float64
	for _, l := range out.Levels() {
		got = append(got, l.RMS)
	}
	corr, at := bestMatch(expected(enc, "ulaw"), envelope(got))
	t.Logf("the early media matches the file's envelope with %.3f at offset %d of %d", corr, at, len(got))
	if corr < 0.85 {
		t.Errorf("what the phone heard before the refusal does not follow the prompt (correlation %.3f)", corr)
	}
	pbx.AssertIdle(pbx.Context())
}

// A call flow answers Alice and puts her through to Bob, who does not
// answer: Alice hears that the person is not available before the call
// ends, instead of the silence of an answered call that just drops
// (#1484).
func TestACallerAnsweredByAFlowHearsWhyNobodyTookTheCall(t *testing.T) {
	t.Parallel()
	lib, enc, uploads := promptSetup(t)
	player := prompts.Player{Library: lib, Languages: []string{"de"}}
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	doc := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion, Limits: callflows.DefaultLimits,
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
				Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "bob"}}}
	program, findings := callflows.Check(doc, callflows.Env{})
	if callflows.HasErrors(findings) {
		t.Fatalf("the flow has problems: %+v", findings)
	}
	rt := &callflows.Runtime{Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, DepartmentID: 1, PublishedVersion: 1}, Program: program}},
		Speaker: callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{}}}
	var asked []string
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", Codecs: []phonefarm.Codec{phonefarm.PCMU}}}},
			{ID: "bob", Number: "202", Name: "Bob Example", RingTimeout: 3 * time.Second, Devices: []calls.Device{{ID: "b1"}}},
		},
		Uploads: uploads,
		Resolve: func(number string) (engine.Destination, bool) {
			return engine.Destination{Kind: callflows.Kind, ID: "1", Number: number}, number == "700"
		},
		Engine: func(p *calls.PBX, c *engine.Config) {
			dests := engine.NewDestinations(20 * time.Second)
			dests.Register(callflows.Kind, rt)
			c.Destinations = dests
			// The test pack has one prompt; every refusal plays it
			c.Announcements = engine.AnnouncementsFunc(func(_ *engine.Call, prompt string) []string {
				asked = append(asked, prompt)
				media, err := player.Media(prompts.Say("unavailable.person", nil))
				if err != nil {
					return nil
				}
				return media
			})
		},
	})
	t.Cleanup(rt.Wait)
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "700")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	ringing, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, ringing.Ring(ctx))
	must(t, out.HearsOtherAudio(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeNoAnswer, engine.EndedBySystem)
	if len(asked) == 0 || asked[0] != engine.PromptPersonUnavailable {
		t.Errorf("the engine asked for %v, want %q first", asked, engine.PromptPersonUnavailable)
	}
	var got []float64
	for _, l := range out.Levels() {
		got = append(got, l.RMS)
	}
	corr, at := bestMatch(expected(enc, "ulaw"), envelope(got))
	t.Logf("what Alice heard matches the prompt's envelope with %.3f at offset %d of %d", corr, at, len(got))
	if corr < 0.85 {
		t.Errorf("what Alice heard before the end does not follow the prompt (correlation %.3f)", corr)
	}
	pbx.AssertIdle(pbx.Context())
}
