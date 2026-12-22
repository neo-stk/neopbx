//go:build calls

package calls_test

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

// Bob's phone app sleeps, and his status has push off (EXT-14): a call from
// outside rings his desk phone and leaves the app out. After Bob called the
// emergency number, the emergency service calling back wakes the app too,
// which registers, rings and takes the call. Every number is the carrier
// simulator's, the emergency number its sink.
func TestAStatusWithPushOffLeavesTheAppOutButNotOfAnEmergencyCallBack(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	rules(src, "bob", forwarding.Available, func(p *forwarding.Profile) { p.Push = false })
	s := forwardingSetup(t, src)
	for i := range s.Extensions {
		if s.Extensions[i].ID == "bob" {
			s.Extensions[i].Devices = append(s.Extensions[i].Devices, calls.Device{ID: "b2", Offline: true})
		}
	}
	s.Engine = func(_ *calls.PBX, cfg *engine.Config) {
		cfg.Wakeable = func(id string) bool { return id == "b2" }
		cfg.PushOff = forwarding.PushOff(src, time.Now)
	}
	pbx := calls.Start(t, s)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	woken := func(call string) bool {
		t.Helper()
		live, err := pbx.Engine().Calls(ctx)
		must(t, err)
		for _, c := range live {
			if c.ID == call {
				return slices.Contains(c.WakeDevices, "b2")
			}
		}
		t.Fatalf("call %s is not up: %+v", call, live)
		return false
	}

	out, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	desk, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	if woken("c1") {
		t.Error("the app is woken although the status has push off")
	}
	must(t, desk.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rang(rec, "b2") {
		t.Errorf("the app was rung: %+v", rec.Legs)
	}

	emergency, err := pbx.Phone("b1").Dial(ctx, "112")
	must(t, err)
	must(t, emergency.WaitAnswered(ctx))
	must(t, emergency.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, emergency.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c2")
	must(t, err)

	ctx = pbx.Context()
	back, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	_, err = pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	if !woken("c3") {
		t.Fatal("the emergency service calls back and the app is not woken")
	}
	// What the woken app does: it registers and answers
	must(t, pbx.Phone("b2").Register(ctx))
	must(t, pbx.WaitOnline(ctx, "b2"))
	_, err = pbx.Engine().AnswerPending(ctx, engine.AnswerPendingRequest{CallID: "c3", ExtensionID: "bob", DeviceID: "b2"})
	must(t, err)
	app, err := pbx.Phone("b2").WaitCall(ctx)
	must(t, err)
	must(t, app.Answer(ctx))
	must(t, back.WaitAnswered(ctx))
	must(t, back.HearsOnly(ctx, pbx.Phone("b2").Tone()))
	must(t, app.HearsOnly(ctx, outside.Tone()))
	must(t, back.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c3")
	must(t, err)
	pbx.AssertIdle(ctx)
}
