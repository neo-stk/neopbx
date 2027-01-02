//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/calls"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
	"github.com/neo-stk/neopbx/neopbx-server/monitor"
	"github.com/neo-stk/neopbx/neopbx-server/phonefarm"
)

// Listen, whisper and barge through the real Asterisk: the caller 201
// (a1) talks to the agent 202 (b1), and the supervisor 900 (s1) joins
// with a dial code. Each phone plays its own tone, so who hears whom is
// checked by frequency.

// withSupervisor starts the phone system with the monitor's dial codes.
func withSupervisor(t *testing.T) *calls.PBX {
	svc := monitor.New(monitor.Options{
		Authorize: func(context.Context, string, engine.Target) error { return nil },
	})
	return calls.Start(t, calls.Setup{
		PhoneTimeout: 30 * time.Second,
		Extensions: []calls.Extension{
			{ID: "1", Number: "201", Name: "Caller", DepartmentID: "1", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "2", Number: "202", Name: "Agent", DepartmentID: "1", Devices: []calls.Device{{ID: "b1"}}},
			{ID: "9", Number: "900", Name: "Supervisor", DepartmentID: "1", Devices: []calls.Device{{ID: "s1"}}},
		},
		DialCodes: func(*calls.PBX) *engine.DialCodes {
			f := engine.NewDialCodes(engine.StaticDialCodes{
				{Code: "*80", Feature: monitor.FeatureListen},
				{Code: "*81", Feature: monitor.FeatureWhisper},
				{Code: "*82", Feature: monitor.FeatureBarge},
			})
			svc.RegisterFeatures(f)
			return f
		},
		RunInEngine: func(*engine.Config) func(*engine.Engine) { return svc.Attach },
	})
}

// supervised sets up the answered call and the supervisor's session with
// code, and returns the three calls: the caller's, the agent's and the
// supervisor's.
func supervised(t *testing.T, pbx *calls.PBX, code string) (caller, agent, sup *phonefarm.Call) {
	t.Helper()
	ctx := pbx.Context()
	caller, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	agent, err = pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, agent.Answer(ctx))
	_, err = pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)
	must(t, caller.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, agent.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	sup, err = pbx.Phone("s1").Dial(ctx, code)
	must(t, err)
	must(t, sup.WaitAnswered(ctx))
	_, err = pbx.WaitRecord(ctx, "c2", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)
	return caller, agent, sup
}

func TestListenLetsTheSupervisorHearBothAndNobodyHearTheSupervisor(t *testing.T) {
	t.Parallel()
	pbx := withSupervisor(t)
	ctx := pbx.Context()
	a, b, s := pbx.Phone("a1").Tone(), pbx.Phone("b1").Tone(), pbx.Phone("s1").Tone()
	caller, agent, sup := supervised(t, pbx, "*80202")

	must(t, sup.Hears(ctx, a))
	must(t, sup.Hears(ctx, b))
	must(t, caller.HearsOnly(ctx, b))
	must(t, agent.HearsOnly(ctx, a))
	must(t, caller.StopsHearing(ctx, s))
	must(t, agent.StopsHearing(ctx, s))

	must(t, sup.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c2")
	must(t, err)
	if seg := rec.Segments[len(rec.Segments)-1]; seg.Kind != "listen" || seg.Target.ID != "c1" {
		t.Fatalf("segment %+v", seg)
	}
	// The call goes on without the supervisor.
	must(t, caller.HearsOnly(ctx, b))
	must(t, agent.HearsOnly(ctx, a))
	must(t, caller.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

func TestWhisperReachesTheAgentAndNotTheCaller(t *testing.T) {
	t.Parallel()
	pbx := withSupervisor(t)
	ctx := pbx.Context()
	a, b, s := pbx.Phone("a1").Tone(), pbx.Phone("b1").Tone(), pbx.Phone("s1").Tone()
	caller, agent, sup := supervised(t, pbx, "*81202")

	must(t, sup.Hears(ctx, a))
	must(t, sup.Hears(ctx, b))
	must(t, agent.Hears(ctx, s))
	must(t, agent.Hears(ctx, a))
	must(t, caller.HearsOnly(ctx, b))
	must(t, caller.StopsHearing(ctx, s))

	// The call listened to ends: the supervisor's call ends with it.
	must(t, caller.Hangup(ctx))
	_, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	must(t, sup.WaitEnded(ctx))
	_, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)
	pbx.AssertIdle(ctx)
}

func TestBargeLetsAllThreeHearEachOther(t *testing.T) {
	t.Parallel()
	pbx := withSupervisor(t)
	ctx := pbx.Context()
	a, b, s := pbx.Phone("a1").Tone(), pbx.Phone("b1").Tone(), pbx.Phone("s1").Tone()
	caller, agent, sup := supervised(t, pbx, "*82202")

	must(t, sup.Hears(ctx, a))
	must(t, sup.Hears(ctx, b))
	must(t, agent.Hears(ctx, s))
	must(t, agent.Hears(ctx, a))
	must(t, caller.Hears(ctx, s))
	must(t, caller.Hears(ctx, b))

	// Back to listening with the key 4: the parties stop hearing the
	// supervisor.
	must(t, sup.SendDTMF(ctx, "4"))
	must(t, caller.StopsHearing(ctx, s))
	must(t, agent.StopsHearing(ctx, s))
	must(t, sup.Hears(ctx, a))

	must(t, sup.Hangup(ctx))
	must(t, caller.Hangup(ctx))
	_, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	_, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)
	pbx.AssertIdle(ctx)
}
