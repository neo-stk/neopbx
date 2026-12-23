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
// neither its stops nor the calls' snapshots any more.
type dyingPort struct {
	asterisk.Port
	dead *atomic.Bool
}

func (p dyingPort) StopRecording(ctx context.Context, name string) error {
	if p.dead.Load() {
		return nil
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
	if p.dead.Load() {
		return nil
	}
	return p.Port.SetGlobalVariable(ctx, name, value)
}

// A server that dies after it saved what somebody asked for, and before the
// call's snapshot said so, leaves a call the next one treats as its people were
// told: a stopped recording ends at the stop, and a paused one holds nothing
// more, although Asterisk went on (#2878).
func TestAStopAndAPauseHoldWhenTheServerDiesRightAfter(t *testing.T) {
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
