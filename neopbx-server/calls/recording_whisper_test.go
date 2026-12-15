//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/monitor"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// A supervisor who whispers to the agent of a recorded call is not in the
// recording: the whisper goes to the agent's phone only, not into the
// call's bridge or a party's own track. Mixed and stereo.
func TestAWhisperIsNotInTheRecording(t *testing.T) {
	t.Parallel()
	for _, stereo := range []bool{false, true} {
		name := "mixed"
		if stereo {
			name = "stereo"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			svc := monitor.New(monitor.Options{
				Authorize: func(context.Context, string, engine.Target) error { return nil },
			})
			pbx, rec := recordingPBXWith(t, []calls.Extension{
				{ID: "1", Number: "201", Name: "Caller", Devices: []calls.Device{{ID: "a1"}}},
				{ID: "2", Number: "202", Name: "Agent", Devices: []calls.Device{{ID: "b1"}}},
				{ID: "9", Number: "900", Name: "Supervisor", Devices: []calls.Device{{ID: "s1"}}},
			}, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways}},
				func(s *recording.Settings) { s.Stereo = stereo },
				func(setup *calls.Setup) {
					setup.PhoneTimeout = 30 * time.Second
					setup.DialCodes = func(*calls.PBX) *engine.DialCodes {
						f := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*81", Feature: monitor.FeatureWhisper}})
						svc.RegisterFeatures(f)
						return f
					}
					setup.RunInEngine = func(*engine.Config) func(*engine.Engine) { return svc.Attach }
				})
			ctx := pbx.Context()
			a, b, s := pbx.Phone("a1").Tone(), pbx.Phone("b1").Tone(), pbx.Phone("s1").Tone()
			caller, agent, sup := supervised(t, pbx, "*81202")
			// The agent hears the supervisor: the whisper runs while the
			// call is recorded.
			must(t, agent.Hears(ctx, s))
			must(t, caller.StopsHearing(ctx, s))
			time.Sleep(3 * time.Second)
			must(t, sup.Hangup(ctx))
			must(t, caller.Hangup(ctx))
			if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
				t.Fatal(err)
			}
			r := waitReady(t, rec, "c1")
			ch := channels(t, rec, r)
			for _, samples := range ch {
				if anyHeard(samples, s) {
					t.Errorf("the supervisor (%.0f Hz) is in the recording", s)
				}
			}
			// Mixed: one channel with both; stereo: the caller's, then the
			// agent's.
			first, last := ch[0], ch[len(ch)-1]
			if !heard(first, a) || !heard(last, b) {
				t.Errorf("the recording does not hold both parties (%.0f Hz, %.0f Hz)", a, b)
			}
		})
	}
}
