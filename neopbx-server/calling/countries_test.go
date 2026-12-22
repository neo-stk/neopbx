package calling

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Every country a server can choose has emergency numbers in its number
// plan, which is the one list the engine and Asterisk's failsafe both take
// them from, and a tone zone.
func TestEveryCountryHasItsEmergencyNumbersAndTones(t *testing.T) {
	countries := numbering.Countries()
	for _, want := range []string{"AT", "BE", "CH", "CZ", "DE", "DK", "ES", "FR", "GB", "IE", "IT", "LI", "LU", "NL", "PL", "US"} {
		if !slices.Contains(countries, want) {
			t.Errorf("no number plan for %s", want)
		}
	}
	for _, c := range countries {
		if len(astconf.EmergencyNumbersFor(c)) == 0 {
			t.Errorf("Asterisk knows no emergency numbers of %s", c)
		}
		if astconf.ToneZoneForCountry(c) == "" {
			t.Errorf("%s has no tone zone", c)
		}
	}
}

// A server in Austria or Switzerland routes that country's emergency
// numbers in every form its plan gives (with the outside-line 0, +43 or
// 0041 in front, ...) through the failsafe, and not Germany's 110.
func TestAServerAbroadRoutesItsCountrysEmergencyNumbers(t *testing.T) {
	for _, tc := range []struct {
		country, area, callerID string
		numbers                 []string
	}{
		{"AT", "1", "+4310880000", []string{"112", "122", "128", "133", "140", "141", "142", "144", "147"}},
		{"CH", "", "+41510123456", []string{"112", "117", "118", "142", "143", "144", "145", "147", "1414", "1415"}},
		{"FR", "", "+33199001234", []string{"112", "15", "17", "18", "114", "115", "119", "191", "196", "197", "116000", "116117"}},
		{"IT", "", "+390612345678", []string{"112", "113", "114", "115", "118", "1530"}},
		{"LU", "", "+35247961234", []string{"112", "113"}},
		{"BE", "79", "+3279700000", []string{"112", "100", "101", "102", "103", "104", "106", "107", "108", "110", "1813", "1712"}},
		{"CZ", "", "+420780123456", []string{"112", "150", "155", "156", "158"}},
		{"DK", "", "+4520012345", []string{"112"}},
		{"ES", "", "+442079460123", []string{"112", "061", "062", "080", "085", "088", "091", "092", "1006"}},
		{"GB", "20", "+442079460123", []string{"999", "112", "18000"}},
		{"IE", "20", "+353209123456", []string{"112", "999"}},
		{"LI", "", "+4234001234", []string{"112", "117", "118", "143", "144", "145", "147", "1414"}},
		{"NL", "89", "+31891234567", []string{"112"}},
		{"PL", "", "+48901234567", []string{"112", "984", "985", "986", "987", "991", "992", "993", "994", "995", "996", "997", "998", "999"}},
		{"US", "212", "+12125550123", []string{"911", "988"}},
	} {
		t.Run(tc.country, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				f := newFixture(t, db)
				_, _, trunk := seedCalling(f)
				f.tx(func(tx *store.Tx) error {
					return f.s.SetServerEmergency(f.ctx, tx, tc.country, tc.area, idText(trunk), tc.callerID)
				})
				e, err := GetEmergency(f.ctx, db)
				if err != nil || e.Country != tc.country || !slices.Equal(e.Numbers, tc.numbers) {
					t.Fatalf("emergency %+v %v", e, err)
				}
				cfg := astconf.Defaults()
				cfg.System.ARIPassword = "test-only-ari-password"
				cfg.Modules = pbx.Modules()
				m := pbx.Model{Asterisk: cfg}
				if err := f.s.Part().Fill(context.Background(), &m); err != nil {
					t.Fatal(err)
				}
				files, err := astconf.Render(m.Asterisk)
				if err != nil {
					t.Fatal(err)
				}
				ext := string(files[astconf.FileExtensions])
				plan, err := numbering.Get(tc.country)
				if err != nil {
					t.Fatal(err)
				}
				forms := plan.EmergencyForms()
				for _, n := range tc.numbers {
					ip := plan.InternationalPrefix
					want := []string{n, "0" + n, "+" + plan.CountryCode + n, ip + plan.CountryCode + n}
					if plan.NationalPrefix != "" {
						want = append(want, ip+plan.CountryCode+plan.NationalPrefix+n)
					}
					for _, f := range want {
						if forms[f] != n {
							t.Errorf("%s is no form of %s", f, n)
						}
					}
				}
				for f := range forms {
					if !strings.Contains(ext, "exten => "+f+",1,Goto("+astconf.FailsafeEmergencyContext+",") {
						t.Errorf("%s does not reach the emergency context", f)
					}
				}
				for _, f := range []string{"110", "0110", "+49110", "+49112"} {
					if forms[f] != "" {
						continue // Belgium has a 110 of its own
					}
					if strings.Contains(ext, "exten => "+f+",1,Goto("+astconf.FailsafeEmergencyContext) {
						t.Errorf("Germany's %s is an emergency number here", f)
					}
				}
			})
		})
	}
}

// A server whose internal numbers include an emergency number of another
// country keeps its country: the engine would send a call for that
// colleague to the emergency services.
func TestACountryWhoseEmergencyNumbersAreTakenIsRefused(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.extension("145", f.sales)
		wantProblem(t, f.try(func(tx *store.Tx) error {
			return f.s.SetServerEmergency(f.ctx, tx, "CH", "", "", "")
		}), ErrCountryNumbersTaken)
		// Austria has no 145, and saving Austria again changes nothing.
		for range 2 {
			f.tx(func(tx *store.Tx) error { return f.s.SetServerEmergency(f.ctx, tx, "AT", "1", "", "") })
		}
		f.extension("146", f.sales)
		f.tx(func(tx *store.Tx) error { return f.s.SetServerEmergency(f.ctx, tx, "DE", "30", "", "") })
		f.extension("144", f.sales)
		for _, c := range []string{"AT", "CH"} {
			wantProblem(t, f.try(func(tx *store.Tx) error {
				return f.s.SetServerEmergency(f.ctx, tx, c, "", "", "")
			}), ErrCountryNumbersTaken)
		}
		if e, err := GetEmergency(f.ctx, db); err != nil || e.Country != "DE" {
			t.Fatalf("emergency %+v %v", e, err)
		}
	})
}

// France's two-digit 15, 17 and 18, its 3651 forms, and Italy's and
// Luxembourg's 113 as internal numbers keep a server out of the country
// whose emergency numbers they are; Germany is fine with all of them.
func TestFranceItalyAndLuxembourgAreRefusedWhileTheirEmergencyNumbersAreInternal(t *testing.T) {
	for _, tc := range []struct {
		number  string
		refused []string
	}{
		{"15", []string{"FR"}},
		{"17", []string{"FR"}},
		{"18", []string{"FR"}},
		{"365115", []string{"FR"}},
		{"113", []string{"IT", "LU"}},
		{"1530", []string{"IT"}},
		{"118", []string{"IT"}},
	} {
		t.Run(tc.number, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				f := newFixture(t, db)
				f.extension(tc.number, f.sales)
				for _, c := range []string{"FR", "IT", "LU"} {
					err := f.try(func(tx *store.Tx) error {
						return f.s.SetServerEmergency(f.ctx, tx, c, "", "", "")
					})
					if slices.Contains(tc.refused, c) {
						wantProblem(t, err, ErrCountryNumbersTaken)
					} else if err != nil {
						t.Errorf("%s with extension %s: %v", c, tc.number, err)
					} else {
						f.tx(func(tx *store.Tx) error { return f.s.SetServerEmergency(f.ctx, tx, "DE", "30", "", "") })
					}
				}
			})
		})
	}
}

// A change of country that would bring a saved dial code into a clash
// with the new country's emergency numbers is refused; a clash the server
// holds already does not block a change.
func TestACountryChangeBringsNoFeatureCodeIntoAnEmergencyNumber(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		setCode := func(feature, code string) {
			f.tx(func(tx *store.Tx) error {
				_, err := tx.Exec(f.ctx, `UPDATE feature_codes SET code = ? WHERE feature = ?`, code, feature)
				return err
			})
		}
		// No plan today has a form beginning with * or # of its own, so a
		// made-up one, Switzerland with *68 to hide the caller's number
		// (*67 is read before an emergency number on every server).
		ch, err := numbering.Get("CH")
		if err != nil {
			t.Fatal(err)
		}
		hides := *ch
		hides.AnonymousPrefixes = append(slices.Clone(ch.AnonymousPrefixes), "*68")
		setCode("hotdesk", "*68117")
		wantProblem(t, f.try(func(tx *store.Tx) error { return checkCountryChange(f.ctx, tx, &hides) }), ErrCountryFeatureCodes)
		setCode("hotdesk", "*77*")
		if err := f.try(func(tx *store.Tx) error { return checkCountryChange(f.ctx, tx, &hides) }); err != nil {
			t.Fatalf("no clash: %v", err)
		}
		// *31#5 clashes in every country; it was saved before the check
		// and does not keep the server in Germany.
		setCode("status.away", "*31#5")
		f.tx(func(tx *store.Tx) error { return f.s.SetServerEmergency(f.ctx, tx, "CH", "", "", "") })
		clash, err := FeatureCodeClashes(f.ctx, db, ch)
		if err != nil || !slices.Equal(clash, []DialCodeClash{{Feature: "status.away", Code: "*31#5"}}) {
			t.Fatalf("clashes %v %v", clash, err)
		}
	})
}
