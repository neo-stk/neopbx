//go:build calls

package calls_test

import (
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// A pickup through the API on the real Asterisk (#500): Bob's phone rings,
// Carol asks to pick up, her own phone rings and shows Alice, and once she
// answers Alice and Carol hear each other and nobody else; Bob's phone
// stops. Erik of another department is refused and his phone stays quiet.
func TestAPickupThroughTheAPIConnectsTheCaller(t *testing.T) {
	t.Parallel()
	pbx := startOffice(t)
	ctx := pbx.Context()
	out, in := ringingAtBob(t, pbx)
	if _, err := pbx.Engine().PickUp(ctx, engine.PickupRequest{ExtensionID: "erik", CallID: "c1"}); !errors.Is(err, engine.ErrPickupRefused) {
		t.Errorf("a pickup from another department: %v", err)
	}
	got, err := pbx.Engine().PickUp(ctx, engine.PickupRequest{ExtensionID: "carol", CallID: "c1"})
	must(t, err)
	if got.CallID != "c1" {
		t.Errorf("picked %+v", got)
	}
	picked, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, picked.Ring(ctx))
	if in.State() != phonefarm.Incoming {
		t.Errorf("bob's phone is %s while carol's rings", in.State())
	}
	must(t, picked.Answer(ctx))
	must(t, in.WaitEnded(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("c1").Tone()))
	must(t, picked.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, out.Hangup(ctx))
	must(t, picked.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCaller)
	if rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "c1" {
		t.Errorf("answered by %+v", rec.AnsweredBy)
	}
	own, err := pbx.WaitEnded(ctx, got.ID)
	must(t, err)
	if own.Outcome != engine.OutcomeFeature {
		t.Errorf("the pickup's own call ended %s", own.Outcome)
	}
	pbx.AssertIdle(ctx)
}
