//go:build calls

package calls_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
)

// dialledPhone is an outside phone at the simulator with one of the test
// plan's numbers.
const dialledPhone = "+493023125042"

// *31# before a number shows the caller's number, URI parameters after it
// are dropped, and the tones after it reach the outside phone once it
// answered, through Asterisk and the fake trunk (#1233, #1234).
func TestShowNumberCodeAndTonesReachTheOutsidePhone(t *testing.T) {
	t.Parallel()
	setup := outsideSetup(nil)
	setup.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "outside", Number: dialledPhone}}}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := pbx.Phone("a1").Dial(ctx, "*31#03023125042,,5;user=phone")
	must(t, err)
	in, err := outside.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, in.WaitDTMF(ctx, "5"))
	must(t, out.HearsOnly(ctx, outside.Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	recs, err := pbx.Carrier.Records(ctx)
	must(t, err)
	if len(recs) == 0 {
		t.Fatal("the carrier saw no call")
	}
	if r := recs[0]; r.Source != "pbx" || r.CallerNumber != carriersim.AddressDID(1) || r.Privacy != "" {
		t.Errorf("the carrier saw %+v, want the caller's number %s shown", r, carriersim.AddressDID(1))
	}
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.To.Number != dialledPhone || rec.Anonymous || rec.Emergency {
		t.Errorf("record to %q, anonymous %v, emergency %v", rec.To.Number, rec.Anonymous, rec.Emergency)
	}
	pbx.AssertIdle(ctx)
}
