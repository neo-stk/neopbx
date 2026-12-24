//go:build calls

package calls_test

import (
	"fmt"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// A server in Austria, Switzerland, France, Italy, Luxembourg, the United
// Kingdom or the Netherlands sends its
// country's emergency numbers, in the forms its number plan gives, to the
// emergency trunk, with
// the engine running and through the failsafe with the engine stopped, and
// the carrier's emergency sink hears the bare number. Numbers that only
// look like one (a digit more, another country's code, Germany's 110) are
// not taken for one. The simulator stands in for the carrier; no call
// leaves the sandbox. Every form of every number is checked against the
// plan without Asterisk in engine.TestEveryFormOfACountrysEmergencyNumberIsAnEmergencyCall
// and astconf.TestFailsafeTakesExactlyTheEnginesEmergencyNumbers.
func TestEmergencyNumbersOfOtherCountriesReachTheEmergencySink(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		country    string
		forms      map[string]string
		lookalikes []string
	}{
		{"AT", map[string]string{
			"133":         "133",
			"0144":        "144",
			"+43122":      "122",
			"0043-128":    "128",
			"+43(0)140":   "140",
			"#31#141":     "141",
			"*31#0043147": "147",
		}, []string{"1330", "1450", "110", "+41144", "+431420"}},
		{"CH", map[string]string{
			"144":        "144",
			"1414":       "1414",
			"01415":      "1415",
			"+41117":     "117",
			"0041%20118": "118",
			"+41(0)145":  "145",
			"#31#+41143": "143",
		}, []string{"14140", "1416", "110", "+43133", "+411440"}},
		// France's two-digit numbers, and 3651 before them.
		{"FR", map[string]string{
			"15":          "15",
			"017":         "17",
			"+3318":       "18",
			"365115":      "15",
			"36510033112": "112",
			"#31#114":     "114",
			"116117":      "116117",
		}, []string{"150", "1700", "0150", "110", "+4915"}},
		// Italy and Luxembourg have no national prefix.
		{"IT", map[string]string{
			"113":     "113",
			"0118":    "118",
			"+39115":  "115",
			"1530":    "1530",
			"#31#112": "112",
		}, []string{"1131", "117", "1522", "+390113"}},
		{"LU", map[string]string{
			"113":     "113",
			"0112":    "112",
			"+352113": "113",
		}, []string{"1130", "15", "+3520113"}},
		// The United Kingdom hides the caller's number with 141 (#1858).
		{"GB", map[string]string{
			"999":          "999",
			"0112":         "112",
			"+44999":       "999",
			"0044(0)112":   "112",
			"141999":       "999",
			"18000":        "18000",
			"#31#+44999":   "999",
			"141+44(0)112": "112",
		}, []string{"9990", "99", "911", "110", "+353999"}},
		// Some Dutch landlines hide the caller's number with *31* (#2687).
		{"NL", map[string]string{
			"0112":        "112",
			"*31*112":     "112",
			"*31*0112":    "112",
			"#31#*31*112": "112",
		}, []string{"1120", "*31*11", "*31*1120", "110"}},
	} {
		for _, mode := range []string{"engine", "failsafe"} {
			t.Run(tc.country+"/"+mode, func(t *testing.T) {
				t.Parallel()
				setup := emergencyFormsSetup(mode == "failsafe")
				setup.Country = tc.country
				pbx := calls.Start(t, setup)
				a1 := pbx.Phone("a1")
				seen, placed := 0, 0
				for dialled, want := range tc.forms {
					placed++
					ctx := pbx.Context()
					out, err := a1.Dial(ctx, dialled)
					must(t, err)
					if err := out.WaitAnswered(ctx); err != nil {
						t.Errorf("%s: %v", dialled, err)
						continue
					}
					must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
					must(t, out.Hangup(ctx))
					seen++
					recs := waitRecords(t, pbx, answeredEmergencies(seen))
					if len(recs) != seen {
						t.Fatalf("%s: the carrier saw %d calls, want %d", dialled, len(recs), seen)
					}
					if r := recs[len(recs)-1]; !r.Emergency() || r.Number != want || r.Trunk != carriersim.Address {
						t.Errorf("%s reached the carrier as %q through %q (emergency %v), want %s", dialled, r.Number, r.Trunk, r.Emergency(), want)
					}
					if mode == "engine" {
						rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", placed))
						must(t, err)
						// A help line of the plan (Austria's 147, the Swiss 143
						// and 145) keeps the emergency route but no number
						// (decision P86); the other emergency numbers show.
						plan, err := numbering.Get(tc.country)
						must(t, err)
						_, help := plan.HelpLine(want)
						wantTo := want
						if help {
							wantTo = ""
						}
						if !rec.Emergency || rec.Direction != engine.DirectionEmergency || rec.To.Number != wantTo || rec.HelpLine != help {
							t.Errorf("%s: record emergency %v, direction %s, to %q, help line %v", dialled, rec.Emergency, rec.Direction, rec.To.Number, rec.HelpLine)
						}
					}
				}
				if mode == "failsafe" {
					// Each waits for the server a few seconds before the
					// refusal (#2357): all at once
					ctx := pbx.Context()
					var outs []*phonefarm.Call
					for _, dialled := range tc.lookalikes {
						out, err := a1.Dial(ctx, dialled)
						must(t, err)
						outs = append(outs, out)
					}
					for i, out := range outs {
						if _, err := out.WaitFailed(ctx); err != nil {
							t.Errorf("%s: %v", tc.lookalikes[i], err)
						}
					}
				} else {
					for _, dialled := range tc.lookalikes {
						placed++
						ctx := pbx.Context()
						out, err := a1.Dial(ctx, dialled)
						must(t, err)
						if _, err := out.WaitFailed(ctx); err != nil {
							t.Errorf("%s: %v", dialled, err)
						}
						rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", placed))
						must(t, err)
						if rec.Emergency || rec.Direction == engine.DirectionEmergency {
							t.Errorf("%s was taken for an emergency call: %+v", dialled, rec)
						}
					}
				}
				recs := waitRecords(t, pbx, answeredEmergencies(seen))
				if len(recs) != seen {
					t.Errorf("the carrier saw %d calls, want %d: %+v", len(recs), seen, recs)
				}
				pbx.AssertIdle(pbx.Context())
			})
		}
	}
}

// People dial 9 for an outside line, and the only outbound rule takes the 9
// off: 9 and a national number reaches it on a US and on a German server,
// with audio both ways, and 9 and the emergency number the sink (#2691).
// Every number is the carrier simulator's.
func TestNineAndANationalNumberGoesOut(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ country, number, dialled, emergency string }{
		{"US", "+12125550123", "92125550123", "9911"},
		{"US", "+12125550123", "912125550123", "9988"},
		{"DE", carriersim.PhoneNumber(1), "9" + carriersim.National(carriersim.PhoneNumber(1)), "9112"},
	} {
		t.Run(tc.country+" "+tc.dialled, func(t *testing.T) {
			t.Parallel()
			setup := outsideSetup(func(r *engine.Routing) {
				r.Outbound = []engine.OutboundRule{{ID: "line", Prefix: "9", StripDigits: 1, TrunkIDs: []string{calls.TrunkAddress}}}
				trunk := r.Trunks[calls.TrunkAddress]
				trunk.DialFormat = numbering.FormatE164
				r.Trunks[calls.TrunkAddress] = trunk
			})
			setup.Country = tc.country
			setup.Carrier.Phones[0].Number = tc.number
			pbx := calls.Start(t, setup)
			ctx := pbx.Context()
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			a1 := pbx.Phone("a1")
			out, err := a1.Dial(ctx, tc.dialled)
			must(t, err)
			in, err := outside.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			must(t, out.WaitAnswered(ctx))
			must(t, out.HearsOnly(ctx, outside.Tone()))
			must(t, in.HearsOnly(ctx, a1.Tone()))
			must(t, out.Hangup(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			if rec.To.Number != tc.number || rec.OutboundRuleID != "line" || rec.Outcome != engine.OutcomeAnswered {
				t.Errorf("record %+v", rec)
			}
			emergency, err := a1.Dial(ctx, tc.emergency)
			must(t, err)
			must(t, emergency.WaitAnswered(ctx))
			must(t, emergency.HearsOnly(ctx, carriersim.EmergencyTone))
			must(t, emergency.Hangup(ctx))
			rec, err = pbx.WaitEnded(ctx, "c2")
			must(t, err)
			if !rec.Emergency {
				t.Errorf("%s was no emergency call: %+v", tc.emergency, rec)
			}
			pbx.AssertIdle(ctx)
		})
	}
}
