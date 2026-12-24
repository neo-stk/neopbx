//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// unheardStarts loses the event that a recording began, as a connection for
// events does that breaks in that moment.
type unheardStarts struct {
	asterisk.Port
	events <-chan asterisk.Event
}

func (p unheardStarts) Events() <-chan asterisk.Event { return p.events }

func loseStarts(p asterisk.Port) asterisk.Port {
	out := make(chan asterisk.Event)
	go func() {
		defer close(out)
		for ev := range p.Events() {
			if _, ok := ev.(asterisk.RecordingStarted); !ok {
				out <- ev
			}
		}
	}()
	return unheardStarts{p, out}
}

// Asterisk records a call and the server does not hear that it began. The call
// was told that it is recorded: its recording is there, without what was said
// while it was paused (#2983).
func TestARecordingWhoseStartWasNotHeardIsKept(t *testing.T) {
	t.Parallel()
	for _, stereo := range []bool{false, true} {
		t.Run(map[bool]string{false: "mixed", true: "stereo"}[stereo], func(t *testing.T) {
			t.Parallel()
			setup, svc := recordingRestartSetup(t, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways, AllowControl: true}},
				func(s *recording.Settings) { s.Stereo = stereo })
			run := setup.RunInEngine
			setup.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
				cfg.Asterisk = loseStarts(cfg.Asterisk)
				return run(cfg)
			}
			pbx := calls.Start(t, setup)
			pbx.WaitRegistered()
			ctx, done := context.WithTimeout(context.Background(), 2*time.Minute)
			defer done()
			a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
			out, err := a1.Dial(ctx, "202")
			must(t, err)
			in, err := b1.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 3*time.Second)
			must(t, out.SendDTMF(ctx, "*2"))
			waitSegment(t, pbx, "recording_paused")
			talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 3*time.Second)
			must(t, out.SendDTMF(ctx, "*2"))
			waitPauseEnded(t, pbx)
			talk(t, pbx, out, in, a1.Tone(), b1.Tone(), 3*time.Second)
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			r := waitReady(t, svc(), "c1")
			if len(r.Pauses) != 1 || r.Pauses[0].ToMS-r.Pauses[0].FromMS < 3000 || len(r.MissingSides) != 0 {
				t.Fatalf("recording %+v", r)
			}
			p, both := r.Pauses[0], [2]bool{}
			for c, s := range channels(t, svc(), r) {
				at := func(ms int64) int { return min(max(int(ms*8), 0), len(s)) }
				// A mixed file is a few tenths of a second shorter than the call
				const slack = 800
				before, mid, after := s[:at(p.FromMS-slack)], s[at(p.FromMS+slack):at(p.ToMS-slack)], s[at(p.ToMS+slack):]
				for i, tone := range []float64{a1.Tone(), b1.Tone()} {
					both[i] = both[i] || anyHeard(before, tone) && anyHeard(after, tone)
					if anyHeard(mid, tone) {
						t.Errorf("channel %d: the pause holds party %d", c, i)
					}
				}
			}
			if both != [2]bool{true, true} {
				t.Errorf("heard before and after the pause: %v", both)
			}
			// The entry is ready before Asterisk's copies go, one after the other
			names, err := pbx.ARI().StoredRecordings(ctx)
			for until := time.Now().Add(5 * time.Second); err == nil && len(names) != 0 && time.Now().Before(until); {
				time.Sleep(50 * time.Millisecond)
				names, err = pbx.ARI().StoredRecordings(ctx)
			}
			if err != nil || len(names) != 0 {
				t.Errorf("Asterisk keeps %v %v", names, err)
			}
			pbx.AssertIdle(ctx)
		})
	}
}
