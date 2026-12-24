//go:build calls

package calls_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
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
	// Tones after the number, URI parameters and a phone's send key
	// (#1234).
	"112,1":                 "112",
	"0049112,,5":            "112",
	"112x5":                 "112",
	"112;phone-context=+49": "112",
	"112%23":                "112",
	"*31#110%23":            "110",
	"112X5":                 "112",
	"112%23x5":              "112",
	"112x":                  "112",
	"112,p":                 "112",
	"112x5p":                "112",
	// A run of # is the send key too (P157b): apps, softphones and
	// phones that do not send on # pass every # on.
	"112##":         "112",
	"112###":        "112",
	"#31#112##":     "112",
	"0112##":        "112",
	"112%23%23":     "112",
	"*31#110%23%23": "110",
	// A pause, a wait or "ext" ends the number, and any number of codes
	// may come before it (P158).
	"112p4":         "112",
	"112P4":         "112",
	"112w5":         "112",
	"112ext5":       "112",
	"112%20EXT%205": "112",
	"#31#*31#112":   "112",
	"#31##31#110":   "110",
	"*31##31#112":   "112",
	// Separators Asterisk may skip while it matches an extension: the
	// failsafe sends the number it read, never the string (P158a)
	"11-2":   "112",
	"1-1-2":  "112",
	"11%202": "112",
	"11.2":   "112",
	"(112)":  "112",
	"1-1-0":  "110",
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
			a1 := pbx.Phone("a1")
			seen, calls := 0, 0
			for dialled, want := range emergencyForms {
				// Each call has its own time budget: all forms in one
				// would not fit (#1877 review).
				ctx := pbx.Context()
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
				recs := waitRecords(t, pbx, answeredEmergencies(seen))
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
			pbx.AssertIdle(pbx.Context())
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
		// Something that is no separator, a pause or "ext" inside the
		// number (it ends there), a digit too many.
		"11x2", "11,2", "112a", "11##2", "##112", "11p2", "1125", "112e5", "11ext2",
		// With an outside-line 9: two lines, a pause before the number.
		"99112", "9p112"}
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
			a1 := pbx.Phone("a1")
			if mode == "failsafe" {
				// Each waits for the server a few seconds before the
				// refusal (#2357): all at once
				var outs []*phonefarm.Call
				for _, dialled := range lookalikes {
					out, err := a1.Dial(ctx, dialled)
					must(t, err)
					outs = append(outs, out)
				}
				for i, out := range outs {
					if _, err := out.WaitFailed(ctx); err != nil {
						t.Errorf("%s: %v", lookalikes[i], err)
					}
				}
			} else {
				for i, dialled := range lookalikes {
					ctx := pbx.Context()
					out, err := a1.Dial(ctx, dialled)
					must(t, err)
					if _, err := out.WaitFailed(ctx); err != nil {
						t.Errorf("%s: %v", dialled, err)
					}
					rec, err := pbx.WaitEnded(ctx, fmt.Sprintf("c%d", i+1))
					must(t, err)
					if rec.Emergency || rec.Direction == engine.DirectionEmergency {
						t.Errorf("%s was taken for an emergency call: %+v", dialled, rec)
					}
				}
			}
			recs, err := pbx.Carrier.Records(pbx.Context())
			must(t, err)
			if len(recs) != 0 {
				t.Errorf("the carrier saw %+v", recs)
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}

// A phone at a site in Austria on a German server (P156): Austria's
// emergency numbers in their forms reach the emergency sink as the bare
// number with the engine and through the failsafe, and so do the server's
// own 110 and 112. A phone of the head office that dials 133 makes an
// ordinary call with the engine (here blocked); through the failsafe,
// which reads the numbers of every country in use for every phone, it
// reaches the emergency sink too.
func TestASitesOwnEmergencyNumbersReachTheEmergencySink(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			setup := emergencyFormsSetup(mode == "failsafe")
			setup.Extensions[0].Devices[0].Country = "AT"
			setup.Carrier = &carriersim.Options{EmergencyNumbers: []string{"110", "112", "122", "133", "144"}}
			setup.Configure = func(_ *calls.PBX, cfg *astconf.Config) error {
				cfg.Emergency.Countries = append(cfg.Emergency.Countries, "AT")
				return nil
			}
			pbx := calls.Start(t, setup)
			a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
			seen := 0
			for _, c := range []struct{ dialled, want string }{
				{"133", "133"}, {"+43133", "133"}, {"0043133", "133"}, {"#31#144", "144"}, {"122", "122"}, {"112", "112"}, {"110", "110"},
			} {
				ctx := pbx.Context()
				out, err := a1.Dial(ctx, c.dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("%s from the site: %v", c.dialled, err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				seen++
				recs := waitRecords(t, pbx, answeredEmergencies(seen))
				if r := recs[len(recs)-1]; len(recs) != seen || !r.Emergency() || r.Number != c.want {
					t.Errorf("%s from the site reached the carrier as %+v", c.dialled, recs)
				}
			}
			ctx := pbx.Context()
			out, err := b1.Dial(ctx, "133")
			must(t, err)
			if mode == "engine" {
				if _, err := out.WaitFailed(ctx); err != nil {
					t.Fatalf("133 from the head office: %v", err)
				}
			} else {
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("133 from the head office through the failsafe: %v", err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				seen++
			}
			recs := waitRecords(t, pbx, answeredEmergencies(seen))
			if len(recs) != seen {
				t.Errorf("the carrier saw %d calls, want %d: %+v", len(recs), seen, recs)
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}

// With sites in Switzerland and France on a German server, an outside
// line 9 and a line that takes two digits off (in that order of the
// failsafe's steps after the two-digit one), 9117 reads in the device's
// own country first (P156a): 117 (Swiss police) from a Swiss phone, 17
// (French police) from a French one, with the engine and through the
// failsafe. A phone whose country the failsafe does not know (Italy), and
// one without the variable, read every country as before and still reach
// the emergency sink.
func TestTheDevicesOwnCountryReadsFirst(t *testing.T) {
	t.Parallel()
	rules := []engine.OutboundRule{
		{ID: "r2", MinLength: 12, StripDigits: 2, TrunkIDs: []string{calls.TrunkAddress}},
		{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{calls.TrunkAddress}},
	}
	for _, c := range []struct {
		mode         string
		alice, bob   string
		wantA, wantB []string
	}{
		{"engine", "CH", "FR", []string{"117"}, []string{"17"}},
		{"failsafe", "CH", "FR", []string{"117"}, []string{"17"}},
		{"failsafe", "IT", "", []string{"117", "17"}, []string{"117", "17"}},
	} {
		t.Run(c.mode+"-"+c.alice+c.bob, func(t *testing.T) {
			t.Parallel()
			setup := emergencyFormsSetup(c.mode == "failsafe")
			setup.Extensions[0].Devices[0].Country = c.alice
			setup.Extensions[1].Devices[0].Country = c.bob
			setup.Carrier = &carriersim.Options{EmergencyNumbers: []string{"110", "112", "117", "118", "144", "15", "17", "18"}}
			base := setup.Routing
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := base(p)
				r.Outbound = append(append([]engine.OutboundRule(nil), rules...), r.Outbound...)
				return r
			}
			setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
				cfg.Emergency.Countries = []string{"DE", "CH", "FR"}
				cfg.Emergency.OutsideLines = engine.AllOutsideLines(rules)
				for i := range cfg.Devices {
					switch cfg.Devices[i].ID {
					case "a1":
						cfg.Devices[i].EmergencyCountry = c.alice
					case "b1":
						cfg.Devices[i].EmergencyCountry = c.bob
					}
				}
				return nil
			}
			pbx := calls.Start(t, setup)
			for i, d := range []struct {
				phone string
				want  []string
			}{{"a1", c.wantA}, {"b1", c.wantB}} {
				ctx := pbx.Context()
				out, err := pbx.Phone(d.phone).Dial(ctx, "9117")
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("9117 from %s: %v", d.phone, err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				recs := waitRecords(t, pbx, answeredEmergencies(i+1))
				if r := recs[len(recs)-1]; len(recs) != i+1 || !r.Emergency() || !slices.Contains(d.want, r.Number) {
					t.Errorf("9117 from %s reached the carrier as %+v, want %v", d.phone, recs, d.want)
				}
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}

// A string that is no form of the phone's own country is read again over
// every country (P156a): a Swiss phone reaches 110, the server's police
// number, directly and after the outside line 9, and 17 of the French
// site; a head office phone (variable DE) reaches the Swiss 117 and 9117.
// With the engine the Swiss phone's 110 and 9110 reach too; the engine
// reads no other site's numbers for a head office phone (P156).
func TestAFormTheOwnCountryLacksIsReadOverEveryCountry(t *testing.T) {
	t.Parallel()
	rules := []engine.OutboundRule{
		{ID: "r2", MinLength: 12, StripDigits: 2, TrunkIDs: []string{calls.TrunkAddress}},
		{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{calls.TrunkAddress}},
	}
	type dial struct {
		phone, dialled string
		want           []string
	}
	swiss := []dial{{"a1", "110", []string{"110"}}, {"a1", "9110", []string{"110"}}, {"a1", "112", []string{"112"}}}
	for _, c := range []struct {
		mode  string
		dials []dial
	}{
		{"engine", swiss},
		{"failsafe", append(append([]dial(nil), swiss...),
			dial{"a1", "17", []string{"17"}},
			dial{"b1", "117", []string{"117"}},
			dial{"b1", "9117", []string{"117", "17"}})},
	} {
		t.Run(c.mode, func(t *testing.T) {
			t.Parallel()
			setup := emergencyFormsSetup(c.mode == "failsafe")
			setup.Extensions[0].Devices[0].Country = "CH"
			setup.Extensions[1].Devices[0].Country = "DE"
			setup.Carrier = &carriersim.Options{EmergencyNumbers: []string{"110", "112", "117", "118", "144", "15", "17", "18"}}
			base := setup.Routing
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := base(p)
				r.Outbound = append(append([]engine.OutboundRule(nil), rules...), r.Outbound...)
				return r
			}
			setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
				cfg.Emergency.Countries = []string{"DE", "CH", "FR"}
				cfg.Emergency.OutsideLines = engine.AllOutsideLines(rules)
				for i := range cfg.Devices {
					switch cfg.Devices[i].ID {
					case "a1":
						cfg.Devices[i].EmergencyCountry = "CH"
					case "b1":
						cfg.Devices[i].EmergencyCountry = "DE"
					}
				}
				return nil
			}
			pbx := calls.Start(t, setup)
			for i, d := range c.dials {
				ctx := pbx.Context()
				out, err := pbx.Phone(d.phone).Dial(ctx, d.dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("%s from %s: %v", d.dialled, d.phone, err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				recs := waitRecords(t, pbx, answeredEmergencies(i+1))
				if r := recs[len(recs)-1]; len(recs) != i+1 || !r.Emergency() || !slices.Contains(d.want, r.Number) {
					t.Errorf("%s from %s reached the carrier as %+v, want %v", d.dialled, d.phone, recs, d.want)
				}
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}

// A rule whose prefix runs into France's code 3651 (a rule for 365 on a
// French server) loses no emergency number (P158a): the outside lines are
// read first, then the codes, in the engine and in the failsafe.
func TestALineThatRunsIntoACodeLosesNoEmergencyNumber(t *testing.T) {
	t.Parallel()
	rules := []engine.OutboundRule{{ID: "r365", Prefix: "365", StripDigits: 3, TrunkIDs: []string{calls.TrunkAddress}}}
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			setup := emergencyFormsSetup(mode == "failsafe")
			setup.Country = "FR"
			setup.Carrier = &carriersim.Options{EmergencyNumbers: []string{"112", "15", "17", "18", "114", "115", "119", "191", "196", "197", "116000", "116117"}}
			base := setup.Routing
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := base(p)
				r.Outbound = append(append([]engine.OutboundRule(nil), rules...), r.Outbound...)
				return r
			}
			setup.Configure = outsideLineConfig(rules)
			pbx := calls.Start(t, setup)
			a1 := pbx.Phone("a1")
			for i, d := range []struct{ dialled, want string }{
				{"365112", "112"}, {"36515", "15"}, {"365112#", "112"}, {"3651112", "112"}, {"3651365115", "15"},
			} {
				ctx := pbx.Context()
				out, err := a1.Dial(ctx, d.dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("%s: %v", d.dialled, err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				recs := waitRecords(t, pbx, answeredEmergencies(i+1))
				if r := recs[len(recs)-1]; len(recs) != i+1 || !r.Emergency() || r.Number != d.want {
					t.Errorf("%s reached the carrier as %+v, want %s", d.dialled, recs, d.want)
				}
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}

// outsideLineConfig gives the failsafe the outside lines of every
// company's rules, as the server's directory does (calling.Directory).
func outsideLineConfig(rules []engine.OutboundRule) func(*calls.PBX, *astconf.Config) error {
	return func(p *calls.PBX, cfg *astconf.Config) error {
		cfg.Emergency.OutsideLines = engine.AllOutsideLines(rules)
		return nil
	}
}

// An emergency number after an outside line that an outbound rule takes
// off reaches the emergency sink as the bare number, with the engine and
// through the failsafe, from a device that may not call outside and with
// every outside number blocked (P152, P153): after a 9, after an 8 the
// rule would replace with an area code, after a code that hides the
// number, and after two digits of any value that a rule of Alice's
// department takes off (the failsafe reads every company's lines).
func TestAnEmergencyNumberAfterAnOutsideLineReachesTheEmergencySink(t *testing.T) {
	t.Parallel()
	rules := []engine.OutboundRule{
		{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{calls.TrunkAddress}},
		{ID: "r8", Prefix: "8", StripDigits: 1, Prepend: "030", TrunkIDs: []string{calls.TrunkAddress}},
		{ID: "rd", DepartmentID: "d1", MinLength: 12, StripDigits: 2, TrunkIDs: []string{calls.TrunkAddress}},
	}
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
			a1 := pbx.Phone("a1")
			// With the endings a phone or a link adds (#1233): the
			// failsafe cleans them off before it reads the outside lines.
			for i, dialled := range []string{"9112", "90112", "9110", "8112", "#31#9112", "47112",
				"9112#", "9112,5", "9112x5", "#31#9112#", "*31#9112,5", "9112##", "#31#9112###",
				"9112" + strings.Repeat("#", 20),
				// Any number of codes before and after the line, a pause
				// after the number (P158)
				"#31#*31#9112", "9#31#*31#112", "#31##31#9112", "9112p4", "9112%20ext%205"} {
				ctx := pbx.Context()
				out, err := a1.Dial(ctx, dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("%s: %v", dialled, err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				recs := waitRecords(t, pbx, answeredEmergencies(i+1))
				want := "112"
				if dialled == "9110" {
					want = "110"
				}
				if r := recs[len(recs)-1]; len(recs) != i+1 || !r.Emergency() || r.Number != want {
					t.Errorf("%s reached the carrier as %+v", dialled, recs)
				}
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}

// The Dutch *31* before and after an outside line leads to the emergency
// sink too, with the engine and through the failsafe (#2687).
func TestTheDutchCodeWithAnOutsideLineReachesTheEmergencySink(t *testing.T) {
	t.Parallel()
	rules := []engine.OutboundRule{{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{calls.TrunkAddress}}}
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			setup := emergencyFormsSetup(mode == "failsafe")
			setup.Country = "NL"
			base := setup.Routing
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := base(p)
				r.Outbound = append(slices.Clone(rules), r.Outbound...)
				return r
			}
			setup.Configure = outsideLineConfig(rules)
			pbx := calls.Start(t, setup)
			for i, dialled := range []string{"*31*9112", "9*31*112", "*31*90112", "9*31*112#", "*31*#31#9112"} {
				ctx := pbx.Context()
				out, err := pbx.Phone("a1").Dial(ctx, dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("%s: %v", dialled, err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				recs := waitRecords(t, pbx, answeredEmergencies(i+1))
				if r := recs[len(recs)-1]; len(recs) != i+1 || !r.Emergency() || r.Number != "112" {
					t.Errorf("%s reached the carrier as %+v", dialled, recs)
				}
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}

// The failsafe of the plan with the most emergency forms (France) with the
// cap of 32 different outside lines boots and reloads on Asterisk in
// seconds, well inside the server's reload wait over ARI: it holds the
// forms once and one step per line (P153a). Through the failsafe 47112
// (a line that takes two digits off) and 912317 (9 and three digits) reach
// the emergency sink, and with a line of two digits before the 9, 9115 is
// 15, as in the engine.
func TestTheFailsafeWithTheCapOfOutsideLinesLoadsInSeconds(t *testing.T) {
	t.Parallel()
	rules := []engine.OutboundRule{
		{ID: "r2", MinLength: 12, StripDigits: 2, TrunkIDs: []string{calls.TrunkAddress}},
		{ID: "r9", DepartmentID: "d1", Prefix: "9", StripDigits: 4, TrunkIDs: []string{calls.TrunkAddress}},
	}
	for i := 0; len(engine.AllOutsideLines(rules)) < astconf.MaxOutsideLines; i++ {
		rules = append(rules, engine.OutboundRule{ID: fmt.Sprint("x", i), Prefix: fmt.Sprint(600 + i), StripDigits: 3 + i%3, Prepend: "0",
			TrunkIDs: []string{calls.TrunkAddress}})
	}
	setup := emergencyFormsSetup(true)
	setup.Country = "FR"
	setup.Carrier = &carriersim.Options{EmergencyNumbers: []string{"112", "15", "17"}}
	setup.Configure = outsideLineConfig(rules)
	started := time.Now()
	pbx := calls.Start(t, setup)
	t.Logf("the farm started with the French failsafe and %d outside lines in %s", astconf.MaxOutsideLines, time.Since(started).Round(time.Millisecond))
	ctx := pbx.Context()
	at := time.Now()
	if _, err := pbx.Asterisk.CLI(ctx, "module reload pbx_config.so"); err != nil {
		t.Fatal(err)
	}
	out, err := pbx.Asterisk.CLI(ctx, "dialplan show "+astconf.FailsafeLinesContext)
	must(t, err)
	reload := time.Since(at)
	t.Logf("reload and show in %s", reload.Round(time.Millisecond))
	if reload > 5*time.Second || !strings.Contains(out, "NPBX_LINE_NEXT=codes") {
		t.Fatalf("reload took %s; the context of lines:\n%.2000s", reload, out)
	}
	a1 := pbx.Phone("a1")
	for i, c := range []struct{ dialled, want string }{{"47112", "112"}, {"912317", "17"}, {"9115", "15"}} {
		ctx := pbx.Context()
		call, err := a1.Dial(ctx, c.dialled)
		must(t, err)
		if err := call.WaitAnswered(ctx); err != nil {
			t.Fatalf("%s: %v", c.dialled, err)
		}
		must(t, call.HearsOnly(ctx, carriersim.EmergencyTone))
		must(t, call.Hangup(ctx))
		recs := waitRecords(t, pbx, answeredEmergencies(i+1))
		if r := recs[len(recs)-1]; len(recs) != i+1 || !r.Emergency() || r.Number != c.want {
			t.Errorf("%s reached the carrier as %+v, want %s", c.dialled, recs, c.want)
		}
	}
	pbx.AssertIdle(pbx.Context())
}

// The server reads what the phone app reads before an emergency number:
// North America's *67 on every server (P158c (4), #1916), through the
// engine and through the failsafe alike, and the dashes and spaces text
// carries. A phone sends those percent-encoded in the request line, and
// Asterisk hands the dialplan the decoded bytes; raw in the request line
// they get no answer at all, before any dialplan.
func TestTheServerReadsStarSixtySevenBeforeAnEmergencyNumber(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, emergencyFormsSetup(mode == "failsafe"))
			a1 := pbx.Phone("a1")
			for i, d := range []struct{ dialled, want string }{
				{"*67112", "112"}, {"#31#*67110", "110"}, {"*670112", "112"},
				// An en dash between the digits, a thin space after them, a soft hyphen inside
				{"1%E2%80%931%E2%80%932", "112"}, {"112%E2%80%89", "112"}, {"1%C2%AD10", "110"},
			} {
				ctx := pbx.Context()
				out, err := a1.Dial(ctx, d.dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("%q: %v", d.dialled, err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
				recs := waitRecords(t, pbx, answeredEmergencies(i+1))
				if r := recs[len(recs)-1]; len(recs) != i+1 || !r.Emergency() || r.Number != d.want {
					t.Errorf("%q reached the carrier as %+v, want %s", d.dialled, recs, d.want)
				}
			}
			pbx.AssertIdle(pbx.Context())
		})
	}
}
