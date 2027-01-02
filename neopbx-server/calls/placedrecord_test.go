//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// placedFlow enters flow 1 on a call the server placed, as "Call me" does.
type placedFlow struct{ rt *callflows.Runtime }

func (p placedFlow) Name() string { return "placed_flow" }
func (p placedFlow) Enter(c *engine.Call) {
	app, err := p.rt.Resolve(c, engine.Ref{Kind: callflows.Kind, ID: "1"})
	if err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.Enter(app)
}
func (placedFlow) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (placedFlow) Timer(*engine.Call, string)                      {}
func (placedFlow) Leave(*engine.Call)                              {}

// A flow that records a person whose phone the server rang holds all they
// said, and # ends it (#2787): without the way through a bridge the file had
// about half of the three seconds.
func TestAFlowRecordsAllOfAPersonTheServerCalled(t *testing.T) {
	t.Parallel()
	prog, fs := callflows.Check(messageDocument(true), callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone, "tone.beep": flowBeepTone,
		"general.goodbye": flowByeTone}}
	rt := &callflows.Runtime{Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: prog}},
		Speaker: speaker, Mailer: &mailBox{}, Outbox: testFlowOutbox{}}
	s := calls.Setup{Extensions: queueUsers()}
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
	x := queueUsers()[0]
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, id := range []string{"c1", "c2"} {
		_, err := pbx.Engine().MakeCall(ctx, engine.CallRequest{ExtensionID: x.ID, Number: "700", Own: true, Then: placedFlow{rt}})
		must(t, err)
		call, err := pbx.Phone(x.Devices[0].ID).WaitCall(ctx)
		must(t, err)
		must(t, call.Answer(ctx))
		// The phone sends its tone all along: the person speaks
		must(t, call.Hears(ctx, flowBeepTone))
		// The three seconds count from when Asterisk records, which on a
		// busy machine is a moment after the beep
		for live := false; !live; time.Sleep(10 * time.Millisecond) {
			var err error
			live, err = pbx.ARI().LiveRecording(ctx, "callflows/1-"+id+"-1")
			must(t, err)
		}
		time.Sleep(3 * time.Second)
		must(t, call.SendDTMF(ctx, "#"))
		_, err = pbx.WaitEnded(ctx, id)
		must(t, err)
		size, _, err := pbx.Asterisk.Exec(ctx, "stat", "-c", "%s", "/var/spool/asterisk/recording/callflows/1-"+id+"-1.wav")
		must(t, err)
		// 8 kHz, 16 bit
		if n, _ := strconv.Atoi(strings.TrimSpace(size)); n < 2800*16 || n > 5000*16 {
			t.Errorf("%s: the recording of three seconds has %d bytes", id, n)
		}
	}
	pbx.AssertIdle(ctx)
}

// A voicemail message left through click to call holds all the person said,
// and # ends it (#2787).
func TestAMessageLeftThroughClickToCallIsWhole(t *testing.T) {
	t.Parallel()
	o := startVoicemail(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	for i, id := range []string{"c1", "c2"} {
		_, err := o.pbx.Engine().MakeCall(ctx, engine.CallRequest{ExtensionID: "1", Number: "*4202", Own: true})
		must(t, err)
		call, err := o.pbx.Phone("a1").WaitCall(ctx)
		must(t, err)
		must(t, call.Answer(ctx))
		must(t, call.WaitAnswered(ctx))
		// The phone sends its tone all along; without a sound pack the
		// recording begins at once
		time.Sleep(4 * time.Second)
		must(t, call.SendDTMF(ctx, "#"))
		time.Sleep(time.Second)
		must(t, call.Hangup(ctx))
		rec, err := o.pbx.WaitEnded(ctx, id)
		must(t, err)
		if len(rec.Legs) != 1 {
			t.Errorf("%s: %d legs in the journal, want the person's alone: %+v", id, len(rec.Legs), rec.Legs)
		}
		for _, m := range o.waitMessages(t, ctx, i+1)[:1] {
			if m.DurationMS < 3300 || m.DurationMS > 5000 {
				t.Errorf("%s: the message of four seconds has %d ms", id, m.DurationMS)
			}
		}
	}
	o.pbx.AssertIdle(ctx)
}
