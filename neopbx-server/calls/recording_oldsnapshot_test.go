//go:build calls

package calls_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// dyingPort is the link of a server that dies: while dead is set, Asterisk gets
// neither its stops nor the calls' snapshots any more, and the database none of
// the calls' journal.
type dyingPort struct {
	asterisk.Port
	dead *atomic.Bool
}

func (p dyingPort) StopRecording(ctx context.Context, name string) error {
	if p.dead.Load() {
		<-ctx.Done() // nobody answers
		return asterisk.NewError("stop recording", asterisk.ErrUnavailable, "the server is gone")
	}
	return p.Port.StopRecording(ctx, name)
}

func (p dyingPort) Hangup(ctx context.Context, id asterisk.ChannelID, cause asterisk.Cause) error {
	if p.dead.Load() && strings.HasPrefix(string(id), recording.NamePrefix) {
		return nil
	}
	return p.Port.Hangup(ctx, id, cause)
}

func (p dyingPort) SetGlobalVariable(ctx context.Context, name, value string) error {
	if p.dead.Load() && strings.HasPrefix(name, "NPBX_ADOPT") {
		return nil
	}
	return p.Port.SetGlobalVariable(ctx, name, value)
}

type dyingJournal struct {
	engine.Journal
	engine.JournalReader
	dead *atomic.Bool
}

func (j dyingJournal) Save(ctx context.Context, rec engine.CallRecord) error {
	if j.dead.Load() {
		return nil
	}
	return j.Journal.Save(ctx, rec)
}

// A server that dies right after somebody asked for something, before the
// journal and the call's snapshot say so, leaves a call the next one treats as its people were
// told: a stopped recording ends at the stop, and a paused one holds nothing
// more, although Asterisk went on (#2878).
func TestAStopAndAPauseHoldWhenTheServerDiesRightAfter(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		action string
		stereo bool
	}{{recording.ActionStop, false}, {recording.ActionStop, true}, {recording.ActionPause, false}, {recording.ActionPause, true}} {
		name := c.action + " mixed"
		if c.stereo {
			name = c.action + " stereo"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			setup, svc := recordingRestartSetup(t, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer,
				Mode: recording.ModeAlways, Announcement: recording.AnnounceNotice, AllowControl: true}}, func(s *recording.Settings) { s.Stereo = c.stereo })
			var dead atomic.Bool
			run := setup.RunInEngine
			setup.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
				cfg.Asterisk = dyingPort{cfg.Asterisk, &dead}
				if r, ok := cfg.Journal.(engine.JournalReader); ok {
					cfg.Journal = dyingJournal{cfg.Journal, r, &dead}
				}
				return run(cfg)
			}
			pbx := calls.Start(t, setup)
			pbx.WaitRegistered()
			// Longer than the phone system's own: what a server left is finished
			// 15 seconds after the next one starts
			ctx, done := context.WithTimeout(context.Background(), 2*time.Minute)
			defer done()
			a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
			out, err := a1.Dial(ctx, "202")
			must(t, err)
			in, err := b1.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			must(t, out.Hears(ctx, noticeTone))
			must(t, out.StopsHearing(ctx, noticeTone))
			waitSegment(t, pbx, "recording")
			talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 3*time.Second)

			dead.Store(true)
			act, cancel := context.WithTimeout(ctx, 2*time.Second)
			// Nobody answers the stop
			if _, err := svc().Control(act, pbx.Engine().WithCall, "c1", c.action, "", 7); err != nil && !(c.action == recording.ActionStop && errors.Is(err, context.DeadlineExceeded)) {
				t.Fatal(err)
			}
			cancel()
			pbx.StopEngine()
			dead.Store(false)
			pbx.StartEngine()
			talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 5*time.Second)
			st, err := svc().CallState(ctx, pbx.Engine().WithCall, "c1", "")
			must(t, err)
			if stopped := c.action == recording.ActionStop; st.Recording == stopped || st.Paused == stopped {
				t.Errorf("after the restart: %+v", st)
			}

			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			r := waitReady(t, svc(), "c1")
			ch := channels(t, svc(), r)
			if c.action == recording.ActionStop {
				if r.DurationMS < 1500 || r.DurationMS > 5500 {
					t.Errorf("the recording lasts %d ms, want the three seconds before the stop", r.DurationMS)
				}
			} else {
				if r.PausedMS < 5000 {
					t.Errorf("paused for %d ms, want all from the pause on", r.PausedMS)
				}
				for i, s := range ch {
					tail := s[max(0, len(s)-24000):] // three seconds
					if anyHeard(tail, a1.Tone()) || anyHeard(tail, b1.Tone()) {
						t.Errorf("channel %d holds what was said after the pause", i)
					}
				}
			}
			if !anyHeard(ch[0][:min(len(ch[0]), 16000)], a1.Tone()) {
				t.Error("nothing is heard before it")
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// Alice pauses the recording while the code of the door goes out: nothing of
// what follows is in the file, neither the code nor what the two say.
func TestAPauseWhileADoorsCodeGoesOutKeepsTheRestOut(t *testing.T) {
	t.Parallel()
	const code = "7391"
	pbx, svc := recordingPBXWith(t, []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "211", Name: "Front door", Devices: []calls.Device{{ID: "d1"}}},
	}, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways, AllowControl: true}}, nil, func(s *calls.Setup) {
		s.Engine = func(_ *calls.PBX, c *engine.Config) {
			c.Doors = func(ext string) (engine.Door, bool) {
				return engine.Door{ExtensionID: "2", Code: code, Key: "#", People: map[string]bool{"1": true}}, ext == "2"
			}
		}
	})
	ctx := pbx.Context()
	alice, station := pbx.Phone("a1"), pbx.Phone("d1")
	bell, err := station.Dial(ctx, "201")
	must(t, err)
	in, err := alice.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	waitSegment(t, pbx, "recording")
	talk(t, pbx, in, bell, alice.Tone(), station.Tone(), 2*time.Second)
	if _, err := pbx.Engine().OpenDoor(ctx, "c1", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Control(ctx, pbx.Engine().WithCall, "c1", recording.ActionPause, "1", 0); err != nil {
		t.Fatal(err)
	}
	must(t, bell.WaitDTMF(ctx, code))
	time.Sleep(6 * time.Second)
	must(t, in.Hangup(ctx))
	must(t, bell.WaitEnded(ctx))
	for i, ch := range channels(t, svc, waitReady(t, svc, "c1")) {
		tail := ch[max(0, len(ch)-48000):] // six seconds
		for _, f := range []float64{alice.Tone(), station.Tone(), 697, 770, 852, 1209, 1336, 1477} {
			if anyHeard(tail, f) {
				t.Errorf("channel %d holds a tone of %v Hz after the pause", i, f)
			}
		}
		if !anyHeard(ch[:min(len(ch), 16000)], alice.Tone()) && !anyHeard(ch[:min(len(ch), 16000)], station.Tone()) {
			t.Errorf("channel %d holds nothing from before it", i)
		}
	}
	pbx.AssertIdle(ctx)
}
