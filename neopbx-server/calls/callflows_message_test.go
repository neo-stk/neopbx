//go:build calls

package calls_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// A message left in a call flow on the real Asterisk goes through the
// recording part (#546): Alice hears the notice her rule asks for, then the
// prompt, speaks and presses #; she hears her own message again, the mail
// step names the recording, its file holds her voice, and Asterisk keeps no
// copy once she hung up.
func TestACallFlowMessageIsKeptAsARecording(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	prog, fs := callflows.Check(callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Variables: []callflows.Variable{{Name: "message", Type: "string"}},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "rec", Type: callflows.TypeRecord, Config: cfg(callflows.RecordConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}},
				Variable: "message", MaxSeconds: 20, SilenceSeconds: 10, StopKey: "#"})},
			{ID: "mail", Type: callflows.TypeEmail, Config: cfg(callflows.EmailConfig{To: "office@fernhill.example", Subject: "Message",
				Body: "A message", Recording: "message"})},
			{ID: "again", Type: callflows.TypePlay, Config: cfg(callflows.PlayConfig{Prompts: []callflows.Item{{Recording: "message"}}})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "rec"}, {From: "rec", Port: "recorded", To: "mail"},
			{From: "rec", Port: "empty", To: "bye"}, {From: "mail", Port: "sent", To: "again"}, {From: "mail", Port: "failed", To: "bye"},
			{From: "again", Port: "next", To: "bye"}}}, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone, "general.goodbye": flowByeTone}}
	mails := &attachedMails{}
	rt := &callflows.Runtime{Speaker: speaker, Mailer: mails, Outbox: testFlowOutbox{},
		Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", Name: "After hours", DepartmentID: 1, PublishedVersion: 1}, Program: prog}}}
	rule := recording.RuleRow{Name: "All", AppliesTo: recording.AppliesServer, Direction: recording.DirectionAll, Mode: recording.ModeOnDemand,
		Announcement: recording.AnnounceNotice}
	pbx, svc := recordingPBXWith(t, []calls.Extension{{ID: "1", Number: "201", Name: "Alice Example", DepartmentID: "1", Devices: []calls.Device{{ID: "a1"}}}},
		[]recording.RuleRow{rule}, func(s *recording.Settings) { s.Encrypt = true }, func(s *calls.Setup) {
			s.PhoneTimeout = 60 * time.Second
			s.Resolve = func(number string) (engine.Destination, bool) {
				return engine.Destination{Kind: callflows.Kind, ID: "1", Number: number}, number == "700"
			}
			s.Destinations = func(*calls.PBX) *engine.Destinations {
				dests := engine.NewDestinations(20 * time.Second)
				dests.Register(callflows.Kind, rt)
				return dests
			}
		})
	t.Cleanup(rt.Wait)
	rt.SetRecordings(pbx.ARI())
	rt.Recorder = svc.Service
	files := map[string][]byte{}
	for _, hz := range speaker.Frequencies() {
		files[fmt.Sprintf("neopbx/flow-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, time.Second)
	}
	must(t, pbx.Asterisk.Put(pbx.Context(), sandbox.Upload{Dir: "/var/lib", Files: files}))
	ctx := pbx.Context()
	voice := pbx.Phone("a1").Tone()

	call, err := pbx.Phone("a1").Dial(ctx, "700")
	must(t, err)
	must(t, call.WaitAnswered(ctx))
	must(t, call.Hears(ctx, noticeTone))
	must(t, call.Hears(ctx, flowMenuTone))
	time.Sleep(4 * time.Second)
	must(t, call.SendDTMF(ctx, "#"))
	call.Mute(true)
	must(t, call.Hears(ctx, voice))
	must(t, call.Hears(ctx, flowByeTone))
	must(t, call.WaitEnded(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)

	rows, _, err := recording.List(ctx, svc.db, recording.Filter{Scope: "1=1", Limit: 5})
	must(t, err)
	if len(rows) != 1 || rows[0].State != recording.StateReady || rows[0].Reason != recording.ReasonFlowMessage || !rows[0].Encrypted ||
		rows[0].From.ExtensionID != "1" {
		t.Fatalf("recordings %+v", rows)
	}
	if got := mails.all(); len(got) != 1 || got[0] != rows[0].ID {
		t.Errorf("the mail step sent %q, want %q", got, rows[0].ID)
	}
	sides := channels(t, svc, rows[0])
	if len(sides) != 1 || len(sides[0]) < 3*8000 || !heard(sides[0], voice) || anyHeard(sides[0], noticeTone) {
		t.Errorf("the file does not hold Alice's message alone: %d channels", len(sides))
	}
	track := "/var/spool/asterisk/recording/callflows/1-" + rows[0].ID + ".wav"
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		_, code, err := pbx.Asterisk.Exec(ctx, "test", "-e", track)
		must(t, err)
		if code != 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Asterisk still has its copy after the call")
		}
	}
	pbx.AssertIdle(ctx)
}

// A message whose file cannot be made on the server takes the record step's
// own output (#2828): Alice hears the way for it right after she spoke, not
// the one for silence nor the one for a message, and the administrators get
// an event.
func TestACallFlowMessageThatCannotBeKeptTakesItsOwnWay(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	end := func(id, prompt string) callflows.Node {
		return callflows.Node{ID: id, Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: prompt}}})}
	}
	prog, fs := callflows.Check(callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Variables: []callflows.Variable{{Name: "message", Type: "string"}},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "rec", Type: callflows.TypeRecord, Config: cfg(callflows.RecordConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}},
				Variable: "message", MaxSeconds: 20, SilenceSeconds: 10, StopKey: "#"})},
			end("bye", "general.goodbye"), end("sorry", "ivr.sorry"),
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "rec"}, {From: "rec", Port: "recorded", To: "bye"},
			{From: "rec", Port: "empty", To: "bye"}, {From: "rec", Port: "not_kept", To: "sorry"}}}, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	const sorryTone = 2600
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone, "general.goodbye": flowByeTone, "ivr.sorry": sorryTone}}
	rt := &callflows.Runtime{Speaker: speaker, Outbox: testFlowOutbox{},
		Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", Name: "After hours", DepartmentID: 1, PublishedVersion: 1}, Program: prog}}}
	pbx, svc := recordingPBXWith(t, []calls.Extension{{ID: "1", Number: "201", Name: "Alice Example", DepartmentID: "1", Devices: []calls.Device{{ID: "a1"}}}},
		nil, nil, func(s *calls.Setup) {
			s.PhoneTimeout = 60 * time.Second
			s.Resolve = func(number string) (engine.Destination, bool) {
				return engine.Destination{Kind: callflows.Kind, ID: "1", Number: number}, number == "700"
			}
			s.Destinations = func(*calls.PBX) *engine.Destinations {
				dests := engine.NewDestinations(20 * time.Second)
				dests.Register(callflows.Kind, rt)
				return dests
			}
		})
	t.Cleanup(rt.Wait)
	rt.SetRecordings(pbx.ARI())
	rt.Recorder = svc.Service
	// A file where the recordings' folder belongs
	must(t, os.WriteFile(svc.Dir(), nil, 0o600))
	// Nor does the folder they wait in while that is away
	must(t, os.WriteFile(filepath.Join(filepath.Dir(svc.Dir()), recording.WaitingDir), nil, 0o600))
	files := map[string][]byte{}
	for _, hz := range speaker.Frequencies() {
		files[fmt.Sprintf("neopbx/flow-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, time.Second)
	}
	must(t, pbx.Asterisk.Put(pbx.Context(), sandbox.Upload{Dir: "/var/lib", Files: files}))
	ctx := pbx.Context()

	call, err := pbx.Phone("a1").Dial(ctx, "700")
	must(t, err)
	must(t, call.WaitAnswered(ctx))
	must(t, call.Hears(ctx, flowMenuTone))
	time.Sleep(4 * time.Second)
	must(t, call.SendDTMF(ctx, "#"))
	must(t, call.Hears(ctx, sorryTone))
	must(t, call.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if !slices.ContainsFunc(rec.Segments, func(s engine.Segment) bool {
		return s.Kind == callflows.SegmentNode && s.Detail == "record:rec" && s.Result == "not_kept"
	}) {
		t.Errorf("the record step left another way: %+v", rec.Segments)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		events, _, err := eventlog.List(ctx, svc.db, eventlog.Filter{Codes: eventlog.MessageLostCodes}, 5, 0)
		must(t, err)
		if len(events) == 1 && events[0].Code == eventlog.CodeMessageLost && events[0].Details["flow"] == "After hours" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("events %+v", events)
		}
	}
	pbx.AssertIdle(ctx)
}

// attachedMails keeps the recordings a flow's mails name.
type attachedMails struct{ mailBox }

func (m *attachedMails) Send(_ context.Context, x callflows.Mail) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, x.Recording)
	return nil
}
