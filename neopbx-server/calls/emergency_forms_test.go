//go:build calls

package calls_test

import (
	"fmt"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Every form a phone, an app, a link or a redial can carry Germany's
// emergency numbers in (numbering.Plan.EmergencyForms) reaches the
// emergency sink of the carrier simulator as the bare number, with the
// engine running and through the failsafe dialplan with the engine
// stopped. The device may not call outside at all and every outside
// number is blocked, so only the emergency path can carry these calls.
var emergencyForms = map[string]string{
	"112":          "112",
	"110":          "110",
	"0112":         "112",
	"00112":        "112",
	"+49112":       "112",
	"+490112":      "112",
	"0049112":      "112",
	"00490112":     "112",
	"00049112":     "112",
	"+112":         "112",
	"+49110":       "110",
	"+49-112":      "112",
	"+49(0)112":    "112",
	"+49%20112":    "112", // a space, as a SIP URI carries it
	"+49%C2%A0112": "112", // a no-break space
	"0049-11-2":    "112",
	"+49.0.112":    "112",
	"(0049)(112)":  "112",
	"(0)112":       "112",
	// The caller's number hidden or shown for one call.
	"#31#112":        "112",
	"#31#+49112":     "112",
	"*31#0049%20110": "110",
	// Any host after the number.
	"sip:+49112@elsewhere.invalid": "112",
}

func emergencyFormsSetup(noEngine bool) calls.Setup {
	setup := outsideSetup(func(r *engine.Routing) {
		r.Blocked = []engine.Block{{Pattern: "*", Direction: "outbound"}}
	})
	setup.Extensions[0].OutboundCalls = engine.OutboundInternal
	setup.Carrier = &carriersim.Options{}
	setup.NoEngine = noEngine
	return setup
}

func TestEveryFormOfAnEmergencyNumberReachesTheEmergencySink(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, emergencyFormsSetup(mode == "failsafe"))
			ctx := pbx.Context()
			a1 := pbx.Phone("a1")
			seen, calls := 0, 0
			for dialled, want := range emergencyForms {
				calls++
				out, err := a1.Dial(ctx, dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Errorf("%s: %v", dialled, err)
					continue
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				seen++
				recs, err := pbx.Carrier.Records(ctx)
				must(t, err)
				if len(recs) != seen {
					t.Fatalf("%s: the carrier saw %d calls, want %d", dialled, len(recs), seen)
				}
				if r := recs[len(recs)-1]; !r.Emergency() || r.Number != want || r.Trunk != carriersim.Address {
					t.Errorf("%s reached the carrier as %q through %q (emergency %v), want %s", dialled, r.Number, r.Trunk, r.Emergency(), want)
				}
				if mode == "engine" {
					rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", calls))
					must(t, err)
					if !rec.Emergency || rec.Direction != engine.DirectionEmergency || rec.To.Number != want {
						t.Errorf("%s: record emergency %v, direction %s, to %q", dialled, rec.Emergency, rec.Direction, rec.To.Number)
					}
				}
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// Numbers that only look like an emergency number are not taken for one:
// with the engine they are ordinary numbers (here blocked), through the
// failsafe they are refused, and the emergency sink never hears of them.
func TestNumbersThatOnlyLookLikeAnEmergencyNumberAreNotOne(t *testing.T) {
	t.Parallel()
	lookalikes := []string{"1120", "112112", "+491120", "+4930112", "049112", "+43112", "0043112", "+1112",
		// E.164 without its plus is a local number with an area code.
		"49112", "490110",
		// Something that is no separator, and two codes before 112.
		"11x2", "112,1", "#31#*31#112"}
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, emergencyFormsSetup(mode == "failsafe"))
			ctx := pbx.Context()
			a1 := pbx.Phone("a1")
			for i, dialled := range lookalikes {
				out, err := a1.Dial(ctx, dialled)
				must(t, err)
				if _, err := out.WaitFailed(ctx); err != nil {
					t.Errorf("%s: %v", dialled, err)
				}
				if mode == "engine" {
					rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", i+1))
					must(t, err)
					if rec.Emergency || rec.Direction == engine.DirectionEmergency {
						t.Errorf("%s was taken for an emergency call: %+v", dialled, rec)
					}
				}
			}
			recs, err := pbx.Carrier.Records(ctx)
			must(t, err)
			if len(recs) != 0 {
				t.Errorf("the carrier saw %+v", recs)
			}
			pbx.AssertIdle(ctx)
		})
	}
}

// An emergency number after an outside-line 9 that an outbound rule takes
// off reaches the emergency sink as the bare number, with the engine and
// through the failsafe, from a device that may not call outside and with
// every outside number blocked (P152).
func TestAnEmergencyNumberAfterAnOutsideLineReachesTheEmergencySink(t *testing.T) {
	t.Parallel()
	rules := []engine.OutboundRule{{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{calls.TrunkAddress}}}
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			setup := emergencyFormsSetup(mode == "failsafe")
			base := setup.Routing
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := base(p)
				r.Outbound = append(rules, r.Outbound...)
				return r
			}
			setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
				// As the server's directory does (calling.Directory)
				cfg.Emergency.OutsideLines = engine.OutsideLines(rules)
				return nil
			}
			pbx := calls.Start(t, setup)
			ctx := pbx.Context()
			a1 := pbx.Phone("a1")
			for i, dialled := range []string{"9112", "90112", "9110"} {
				out, err := a1.Dial(ctx, dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("%s: %v", dialled, err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				recs, err := pbx.Carrier.Records(ctx)
				must(t, err)
				want := "112"
				if dialled == "9110" {
					want = "110"
				}
				if r := recs[len(recs)-1]; len(recs) != i+1 || !r.Emergency() || r.Number != want {
					t.Errorf("%s reached the carrier as %+v", dialled, recs)
				}
			}
			pbx.AssertIdle(ctx)
		})
	}
}
