//go:build calls

package calls_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Bob talks to an outside caller on one phone and dials the take code on
// the other (#678): the call is there at once, with audio both ways, and
// the first phone is free. A colleague who dials it gets nothing.
func TestADeskPhoneTakesTheOwnCallWithADialCode(t *testing.T) {
	t.Parallel()
	setup := outsideTwoDevices()
	setup.DialCodes = func(*calls.PBX) *engine.DialCodes {
		return engine.NewDialCodes(engine.StaticDialCodes{{Code: "*88", Feature: engine.FeatureTake}})
	}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(2))
	must(t, err)
	in1, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in1.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))

	// Alice has no call on another device: hers ends, Bob's goes on
	hers, err := pbx.Phone("a1").Dial(ctx, "*88")
	must(t, err)
	if _, err := hers.WaitFailed(ctx); err != nil {
		t.Errorf("alice's take: %v", err)
	}
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))

	in2, err := pbx.Phone("b2").Dial(ctx, "*88")
	must(t, err)
	must(t, in2.WaitAnswered(ctx))
	must(t, in1.WaitEnded(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b2").Tone()))
	must(t, in2.HearsOnly(ctx, outside.Tone()))
	must(t, in2.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Direction != engine.DirectionInbound || rec.Outcome != engine.OutcomeAnswered || rec.EndedBy != engine.EndedByCallee {
		t.Errorf("record %+v", rec)
	}
	moved := false
	for _, s := range rec.Segments {
		moved = moved || s.Kind == engine.SegmentMove && s.DeviceID == "b2" && s.Detail == "b1"
	}
	if !moved {
		t.Errorf("no move from b1 to b2 in %+v", rec.Segments)
	}
	pbx.AssertIdle(ctx)
}
