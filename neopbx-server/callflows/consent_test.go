package callflows

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// consentFlow is the ready flow "Ask before recording", put through to
// Bob.
func consentFlow(t *testing.T) Document {
	t.Helper()
	d, ok := TemplateByID("recording_consent")
	if !ok {
		t.Fatal("no template recording_consent")
	}
	for i, n := range d.Nodes {
		if n.Type == TypeTransfer {
			d.Nodes[i].Config, _ = json.Marshal(TransferConfig{Target: "destination", Destination: toBob()})
		}
	}
	return d
}

// The ready flow "Ask before recording" records only on a clear yes
// (P100): the key 1 records the call, while silence, a wrong key, a
// hang-up during the question or a question that cannot play leave the
// call at "record nothing", which also holds against a rule that records
// always.
func TestTheConsentTemplateRecordsOnlyOnAClearYes(t *testing.T) {
	for _, tc := range []struct {
		name, keys string
		hangUp     bool
		mute       bool
		fail       bool
		early      bool
		held       bool
		want       string
		outcomes   []string
	}{
		{name: "the key 1", keys: "1", want: "yes", outcomes: []string{"asked", "yes"}},
		{name: "1 before the question finishes", early: true, want: "no", outcomes: []string{"asked", "no_answer"}},
		{name: "1 held across the end of the question", held: true, want: "no", outcomes: []string{"asked", "no_answer"}},
		{name: "silence", want: "no", outcomes: []string{"asked", "no_answer"}},
		{name: "a wrong key", keys: "2", want: "no", outcomes: []string{"asked", "no"}},
		{name: "a hang-up during the question", hangUp: true, want: "no", outcomes: []string{"no_answer"}},
		{name: "a question that cannot play", keys: "1", mute: true, want: "no", outcomes: []string{"failed"}},
		{name: "playback failed", keys: "1", fail: true, want: "no", outcomes: []string{"failed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, consentFlow(t))
			var active *app
			h.dests.Register(Kind, engine.ResolverFunc(func(call *engine.Call, ref engine.Ref) (engine.Application, error) {
				resolved, err := h.rt.Resolve(call, ref)
				active, _ = resolved.(*app)
				return resolved, err
			}))
			if !tc.mute {
				withAsk := maps.Clone(tones)
				withAsk["recording.ask_key"] = 2100
				h.rt.Speaker = ToneSpeaker{Dir: "/t", Tones: withAsk}
			}
			var said string
			h.callIn()
			if tc.early {
				h.trunk.SendDTMF("1")
			}
			if tc.fail {
				if err := h.eng.WithCall(t.Context(), "c1", func(call *engine.Call) error {
					active.Event(call, call.Caller(), asterisk.PlaybackFinished{Playback: asterisk.Playback{ID: active.playback, State: asterisk.PlaybackFailed}})
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			if (tc.mute || tc.fail) && !h.bob.Ringing() {
				t.Error("an unheard question waited for a key")
			}
			switch {
			case tc.hangUp:
				h.advance(time.Second)
				if err := h.eng.WithCall(context.Background(), "c1", func(c *engine.Call) error {
					said = c.StringValue(engine.ValueRecording)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				h.trunk.HangUp()
				h.advance(10 * time.Second)
				if strings.Contains(h.ports(), "agreed") {
					t.Errorf("ports %s", h.ports())
				}
			default:
				h.advance(3 * time.Second)
				if tc.held {
					if err := h.eng.WithCall(t.Context(), "c1", func(call *engine.Call) error {
						release := h.clk.Now().Add(-900 * time.Millisecond)
						active.Event(call, call.Caller(), asterisk.ChannelDTMF{At: asterisk.At{At: release}, Digit: "1", Duration: 800 * time.Millisecond})
						return nil
					}); err != nil {
						t.Fatal(err)
					}
				}
				if tc.keys != "" {
					h.trunk.SendDTMF(tc.keys)
				}
				h.advance(12 * time.Second)
				if !h.bob.Ringing() {
					t.Fatalf("bob does not ring: %s", h.ports())
				}
				if err := h.eng.WithCall(context.Background(), "c1", func(c *engine.Call) error {
					said = c.StringValue(engine.ValueRecording)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			if said != tc.want {
				t.Errorf("the call says %q about recording, want %q (ports %s)", said, tc.want, h.ports())
			}
			if tc.mute && !strings.HasPrefix(h.ports(), "start.next refused.next") {
				t.Errorf("ports %s: no is not set before the question", h.ports())
			}
			if h.trunk.Calls() > 0 {
				h.trunk.HangUp()
			}
			h.advance(10 * time.Second)
			var outcomes []string
			for _, segment := range h.record("c1").Segments {
				if segment.Kind == "call_flow_consent" {
					if segment.Detail != "" || segment.Target.ID != "1" {
						t.Errorf("unexpected consent detail or target: %+v", segment)
					}
					outcomes = append(outcomes, segment.Result)
				}
			}
			if !slices.Equal(outcomes, tc.outcomes) {
				t.Errorf("consent outcomes %v, want %v", outcomes, tc.outcomes)
			}
			h.clean()
		})
	}
}

func TestOnlyTheNamedMenuKeyCanAskForRecording(t *testing.T) {
	question := []Item{{Prompt: "recording.ask_key", Vars: map[string]string{"key": "'1'"}}}
	for _, kind := range []string{TypePlay, TypeInput, "missing_key", "swapped_exits"} {
		t.Run(kind, func(t *testing.T) {
			doc := newFlow().node("start", TypeStart, StartConfig{}).
				node("yes", TypeRecordCall, RecordCallConfig{Record: "yes"}).
				node("team", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
				edge("start", "next", "ask").edge("yes", "next", "team")
			menu := MenuConfig{Options: []string{"2"}, TimeoutSeconds: 4, MaxInvalid: 1}
			switch kind {
			case TypePlay:
				doc.node("ask", TypePlay, PlayConfig{Prompts: question}).node("keys", TypeMenu, menu).
					edge("ask", "next", "keys").edge("keys", "2", "yes").edge("keys", "invalid", "team").edge("keys", "timeout", "team")
			case TypeInput:
				doc.variable("answer", "string", "").node("ask", TypeInput, InputConfig{Prompts: question, Variable: "answer", MinDigits: 1, MaxDigits: 1, TimeoutSeconds: 4}).
					edge("ask", "valid", "yes").edge("ask", "invalid", "team").edge("ask", "timeout", "team")
			default:
				menu.Prompts = question
				if kind == "swapped_exits" {
					menu.Options = append(menu.Options, "1")
					doc.edge("ask", "1", "team")
				}
				doc.node("ask", TypeMenu, menu).edge("ask", "2", "yes").edge("ask", "invalid", "team").edge("ask", "timeout", "team")
			}
			program, findings := Check(doc.Document, Env{})
			if !slices.ContainsFunc(findings, func(finding Finding) bool {
				return finding.NodeID == "ask" && finding.Code == "consent_question" && finding.Severity == SeverityError
			}) {
				t.Errorf("the question can be published: %s", show(findings))
			}
			for _, media := range []bool{true, false} {
				harness := newHarness(t, consentFlow(t))
				harness.flows[1].Program = program
				if media {
					withAsk := maps.Clone(tones)
					withAsk["recording.ask_key"] = 2100
					harness.rt.Speaker = ToneSpeaker{Dir: "/t", Tones: withAsk}
				}
				harness.callIn()
				harness.advance(2100 * time.Millisecond)
				if harness.trunk.Calls() > 0 {
					harness.trunk.SendDTMF("2")
					harness.advance(time.Second)
				}
				if harness.bob.Ringing() || strings.Contains(harness.ports(), "yes.next") {
					t.Errorf("media %v: invalid question routed the call: %s", media, harness.ports())
				}
				if harness.trunk.Calls() > 0 {
					harness.trunk.HangUp()
					harness.advance(time.Second)
				}
				if !slices.ContainsFunc(harness.record("c1").Segments, func(segment engine.Segment) bool {
					return segment.Kind == "call_flow_consent" && segment.Result == "failed"
				}) {
					t.Errorf("media %v: missing consent failure", media)
				}
				harness.clean()
			}
		})
	}
}

func TestAChildCannotReplaceARefusalWithoutAsking(t *testing.T) {
	parent := newFlow().node("start", TypeStart, StartConfig{}).
		node("no", TypeRecordCall, RecordCallConfig{Record: "no"}).
		node("child", TypeSubFlow, SubFlowConfig{FlowID: "2"}).
		node("transfer", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		edge("start", "next", "no").edge("no", "next", "child").edge("child", "done", "transfer").edge("child", "error", "transfer")
	child := newFlow().node("start", TypeStart, StartConfig{}).
		node("yes", TypeRecordCall, RecordCallConfig{Record: "yes"}).node("return", TypeGoBack, GoBackConfig{}).
		edge("start", "next", "yes").edge("yes", "next", "return")
	harness := newHarness(t, parent.Document, child.Document)
	harness.callIn()
	if !harness.bob.Ringing() || !strings.Contains(harness.ports(), "yes.next") {
		t.Fatalf("child was not run: %s", harness.ports())
	}
	if err := harness.eng.WithCall(t.Context(), "c1", func(call *engine.Call) error {
		if answer := call.StringValue(engine.ValueRecording); answer != "no" {
			t.Errorf("child changed the refusal to %q", answer)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	harness.trunk.HangUp()
	harness.advance(time.Second)
	harness.clean()
}

// The check warns at a step that records the call and is reached when
// the caller says nothing or presses a wrong key, also through steps that
// do not ask again; a recording reached only by a key gets no warning.
func TestTheCheckWarnsWhenSilenceRecordsTheCall(t *testing.T) {
	optOut := newFlow().node("start", TypeStart, StartConfig{}).
		node("ask", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"2"}, TimeoutSeconds: 4, MaxInvalid: 1}).
		node("no", TypeRecordCall, RecordCallConfig{Record: "no"}).
		node("hello", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		node("yes", TypeRecordCall, RecordCallConfig{Record: "yes"}).
		node("team", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).
		edge("start", "next", "ask").edge("ask", "2", "no").edge("ask", "timeout", "hello").edge("ask", "invalid", "yes").
		edge("hello", "next", "yes").edge("no", "next", "team").edge("yes", "next", "team").Document
	_, fs := Check(optOut, Env{})
	n := 0
	for _, f := range fs {
		if f.Code == FindRecordWithoutYes {
			n++
			if f.NodeID != "yes" || f.Severity != SeverityWarning {
				t.Errorf("finding %+v", f)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d warnings, want one at the recording: %s", n, show(fs))
	}
	_, fs = Check(consentFlow(t), Env{})
	for _, f := range fs {
		if f.Code == FindRecordWithoutYes {
			t.Errorf("the ready flow gets %+v", f)
		}
	}
}
