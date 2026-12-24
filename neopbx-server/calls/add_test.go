//go:build calls

package calls_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// Bob adds carol to his call with alice, with no second call first: alice
// and bob hear each other while carol's phone rings, each of the three
// hears the other two once she answers, and bob holding the call of three
// leaves alice and carol talking without music (CALL-16).
func TestAPartyAddedToACall(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol()})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	eng := pbx.Engine()

	must(t, eng.AddParty(ctx, "c1", "bob", "203"))
	carol, err := c1.WaitCall(ctx)
	must(t, err)
	if got := carol.Remote(); got.User != "202" {
		t.Errorf("carol's phone shows %+v, want bob", got)
	}
	must(t, carol.Ring(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))

	must(t, carol.Answer(ctx))
	for _, check := range []struct {
		who   *phonefarm.Call
		hears []float64
	}{
		{out, []float64{b1.Tone(), c1.Tone()}},
		{in, []float64{a1.Tone(), c1.Tone()}},
		{carol, []float64{a1.Tone(), b1.Tone()}},
	} {
		for _, f := range check.hears {
			must(t, check.who.Hears(ctx, f))
		}
	}

	must(t, eng.Hold(ctx, "c1", "bob"))
	must(t, in.HearsSilence(ctx))
	must(t, out.StopsHearing(ctx, b1.Tone()))
	must(t, carol.StopsHearing(ctx, b1.Tone()))
	must(t, out.HearsOnly(ctx, c1.Tone()))
	must(t, carol.HearsOnly(ctx, a1.Tone()))
	must(t, eng.Resume(ctx, "c1", "bob"))
	must(t, in.Hears(ctx, a1.Tone()))
	must(t, in.Hears(ctx, c1.Tone()))
	must(t, out.Hears(ctx, b1.Tone()))

	must(t, out.Hangup(ctx))
	must(t, in.StopsHearing(ctx, a1.Tone()))
	must(t, carol.StopsHearing(ctx, a1.Tone()))
	must(t, in.HearsOnly(ctx, c1.Tone()))
	must(t, carol.HearsOnly(ctx, b1.Tone()))
	must(t, carol.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantSegments(t, rec, "ring:bob:answered", "talk:bob:merged", "conference::held", "hold:bob:resumed", "conference::left", "talk:carol:answered")
	pbx.AssertIdle(ctx)
}

// Alice adds an outside number to a call that came in from outside: it goes
// out with her caller ID and all three hear each other.
func TestAnOutsidePartyAddedToACall(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideSetup(nil))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	a1 := pbx.Phone("a1")
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	in, err := a1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, a1.Tone()))
	_, err = pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)

	tone := phonefarm.Tones[6]
	must(t, pbx.Engine().AddParty(ctx, "c1", "alice", carriersim.National(carriersim.ToneNumber(tone))))
	must(t, in.Hears(ctx, tone))
	must(t, in.Hears(ctx, outside.Tone()))
	must(t, out.Hears(ctx, tone))
	must(t, out.Hears(ctx, a1.Tone()))
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if sim.Number != carriersim.National(carriersim.ToneNumber(tone)) || sim.CallerNumber != carriersim.AddressDID(1) {
		t.Errorf("the simulator saw %+v; want the number from alice with her caller ID", sim)
	}
	must(t, in.Hangup(ctx))
	must(t, out.StopsHearing(ctx, a1.Tone()))
	must(t, out.HearsOnly(ctx, tone))
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}
