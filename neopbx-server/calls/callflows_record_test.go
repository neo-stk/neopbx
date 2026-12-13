//go:build calls

package calls_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// mailBox keeps the mails a flow sends.
type mailBox struct {
	mu   sync.Mutex
	sent []string
}

func (m *mailBox) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, to+"|"+subject+"|"+body)
	return nil
}

func (m *mailBox) all() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.sent...)
}

var flowBeepTone = phonefarm.Tones[3] // tone.beep

func messageDocument(beep bool) callflows.Document {
	cfg := func(value any) json.RawMessage { data, _ := json.Marshal(value); return data }
	return callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Variables: []callflows.Variable{{Name: "message", Type: "string"}},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "rec", Type: callflows.TypeRecord, Config: cfg(callflows.RecordConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}},
				Variable: "message", MaxSeconds: 10, SilenceSeconds: 5, Beep: beep, StopKey: "#"})},
			{ID: "mail", Type: callflows.TypeEmail, Config: cfg(callflows.EmailConfig{To: "office@fernhill.example",
				Subject: "Message from {{caller.number}}", Body: "Recording {{message}}"})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
			{ID: "nothing", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "rec"}, {From: "rec", Port: "recorded", To: "mail"},
			{From: "rec", Port: "empty", To: "nothing"}, {From: "mail", Port: "sent", To: "bye"}, {From: "mail", Port: "failed", To: "bye"}}}
}

// A message after hours on the real Asterisk (#1021): the caller hears the
// prompt and the beep (the catalogue's, not Asterisk's own, which the
// image lacks), speaks six seconds and hangs up, as callers do. The
// recording is kept, the flow takes "if something was recorded" and the
// mail goes out with the recording's name; the file holds the six seconds.
// A short "hello" is a message too. A caller who says nothing, until the
// silence limit or for three seconds and hangs up, leaves no message: no
// mail, and the file is deleted.
func TestACallFlowKeepsAMessageTheCallerEndsByHangingUp(t *testing.T) {
	t.Parallel()
	prog, fs := callflows.Check(messageDocument(true), callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	flows := flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: prog}}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone, "tone.beep": flowBeepTone,
		"general.goodbye": flowByeTone}}
	mails := &mailBox{}
	rt := &callflows.Runtime{Flows: flows, Speaker: speaker, Mailer: mails}
	s := outsideSetup(func(r *engine.Routing) {
		x := r.DIDs[carriersim.RegistrationDID(1)]
		x.Destination = engine.Ref{Kind: callflows.Kind, ID: "1"}
		r.DIDs[x.Number] = x
	})
	s.Engine = func(p *calls.PBX, cfg *engine.Config) {
		dests := engine.NewDestinations(20 * time.Second)
		dests.Register(callflows.Kind, rt)
		cfg.Destinations = dests
	}
	pbx := calls.Start(t, s)
	t.Cleanup(rt.Wait)
	rt.SetRecordings(pbx.ARI())
	files := map[string][]byte{}
	for _, hz := range speaker.Frequencies() {
		files[fmt.Sprintf("neopbx/flow-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, time.Second)
	}
	must(t, pbx.Asterisk.Put(pbx.Context(), sandbox.Upload{Dir: "/var/lib", Files: files}))
	pbx.WaitRegistered()
	// Four calls of up to fifteen seconds
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	// The phone sends its tone all along (the caller speaks) until muted
	for i, tc := range []struct {
		name   string
		speak  time.Duration // after the beep is heard; the beep plays a second
		hangUp time.Duration // after the beep is heard; 0 waits for the silence limit
		mail   bool
		path   string
	}{
		{"six seconds of speech, then a hang-up", 8 * time.Second, 7 * time.Second, true, "start,rec,mail"},
		{"silence to the limit", 0, 0, false, "start,rec,nothing"},
		{"three silent seconds, then a hang-up", 0, 4 * time.Second, false, "start,rec"},
		{"a short hello, then a hang-up", 1700 * time.Millisecond, 3 * time.Second, true, "start,rec,mail"},
	} {
		id, name := fmt.Sprintf("c%d", i+1), fmt.Sprintf("callflows/1-c%d-1", i+1)
		before := len(mails.all())
		out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
		must(t, err)
		must(t, out.WaitAnswered(ctx))
		must(t, out.Hears(ctx, flowMenuTone))
		must(t, out.Hears(ctx, flowBeepTone))
		heard := time.Now()
		if tc.speak < tc.hangUp || tc.hangUp == 0 {
			time.Sleep(tc.speak)
			out.Mute(true)
		}
		if tc.hangUp > 0 {
			time.Sleep(time.Until(heard.Add(tc.hangUp)))
			must(t, out.Hangup(ctx))
		}
		// Else the recording ends at its limit (ten seconds, or five silent
		// ones), and the flow says goodbye and hangs up: the path says which
		// way it took
		rec, err := pbx.WaitEnded(ctx, id)
		must(t, err)
		// The flow ran on after the call ended: its path is in the record
		// saved again then
		rt.Wait()
		rec, _ = pbx.Journal.Get(id)
		seg := flowSegment(t, rec)
		if seg.Detail != tc.path {
			t.Errorf("%s: segment %s %q", tc.name, seg.Result, seg.Detail)
		}
		sent := mails.all()[before:]
		want := "office@fernhill.example|Message from " + rec.From.Number + "|Recording " + name
		if tc.mail != (len(sent) == 1 && sent[0] == want) || (!tc.mail && len(sent) != 0) {
			t.Errorf("%s: mails %q", tc.name, sent)
		}
		size, code, err := pbx.Asterisk.Exec(ctx, "stat", "-c", "%s", "/var/spool/asterisk/recording/"+name+".wav")
		must(t, err)
		kept := code == 0
		switch {
		case tc.mail && !kept:
			t.Errorf("%s: the message's file is gone: %s", tc.name, size)
		case tc.mail && tc.speak > 6*time.Second:
			// 8 kHz, 16 bit: the file holds at least five of the six seconds
			if n, _ := strconv.Atoi(strings.TrimSpace(size)); n < 5*16000 {
				t.Errorf("%s: the recording has %d bytes", tc.name, n)
			}
		case !tc.mail && kept:
			t.Errorf("%s: the silent recording's file stayed (%s bytes)", tc.name, strings.TrimSpace(size))
		}
	}
}
