//go:build calls

package calls_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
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

// What a phone sends once # no longer sends the number (#1846, P157): the
// number with a # at its end, and the codes that hide or show the
// caller's number before it. 112, 112#, 0112#, #31#112# and, behind an
// outside line 9, 9112# reach the emergency sink as 112 with the engine
// and through the failsafe.
func TestWhatAPhoneSendsWithoutItsSendKeyReachesTheEmergencySink(t *testing.T) {
	t.Parallel()
	rules := []engine.OutboundRule{{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{calls.TrunkAddress}}}
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			setup := emergencyFormsSetup(mode == "failsafe")
			base := setup.Routing
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := base(p)
				r.Outbound = append(append([]engine.OutboundRule(nil), rules...), r.Outbound...)
				return r
			}
			setup.Configure = outsideLineConfig(rules)
			pbx := calls.Start(t, setup)
			ctx := pbx.Context()
			for i, dialled := range []string{"112", "112#", "0112#", "#31#112#", "9112#"} {
				out, err := pbx.Phone("a1").Dial(ctx, dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("%s: %v", dialled, err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				recs, err := pbx.Carrier.Records(ctx)
				must(t, err)
				if r := recs[len(recs)-1]; len(recs) != i+1 || !r.Emergency() || r.Number != "112" {
					t.Errorf("%s reached the carrier as %+v", dialled, recs)
				}
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// #31# and *31# before a number reach the server whole and go out to the
// outside phone with the caller's number hidden or shown (#1846, P157).
func TestHideAndShowCodesReachTheServerWhole(t *testing.T) {
	t.Parallel()
	for i, c := range []struct {
		dialled string
		hidden  bool
	}{{"#31#03023125042", true}, {"*31#03023125042", false}} {
		t.Run(c.dialled, func(t *testing.T) {
			t.Parallel()
			setup := outsideSetup(nil)
			setup.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "outside", Number: dialledPhone}}}
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			out, err := pbx.Phone("a1").Dial(ctx, c.dialled)
			must(t, err)
			in, err := outside.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			must(t, out.WaitAnswered(ctx))
			recs, err := pbx.Carrier.Records(ctx)
			must(t, err)
			// The trunk dials the national form
			if len(recs) != 1 || recs[0].Number != "03023125042" || (recs[0].Privacy != "") != c.hidden {
				t.Errorf("case %d: the carrier saw %+v, want 03023125042 with the number hidden %v", i, recs, c.hidden)
			}
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			if rec.To.Number != dialledPhone || rec.Anonymous != c.hidden {
				t.Errorf("record to %q, anonymous %v", rec.To.Number, rec.Anonymous)
			}
			pbx.AssertIdle(ctx)
		})
	}
}
