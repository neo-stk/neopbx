package numbering

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func plan(t *testing.T, country string) *Plan {
	t.Helper()
	p, err := Get(country)
	if err != nil {
		t.Fatalf("Get(%s): %v", country, err)
	}
	return p
}

// Austria's plan follows the KEM-V 2009: 0 and 00 as prefixes, mobile
// numbers in 650 to 699 without 654, 656, 658 and 662 (Salzburg), and the
// nine emergency numbers of § 18.
func TestAustrianNumbers(t *testing.T) {
	p := plan(t, "AT")
	for _, tc := range []struct{ in, area, want string }{
		{"01 1880000", "", "+4311880000"},
		{"0662 1042", "", "+436621042"},
		{"0664 00", "", "+4366400"},
		{"+43 1 1880000", "", "+4311880000"},
		{"0049 30 23125000", "", "+493023125000"},
		{"1880000", "1", "+4311880000"},
	} {
		if got, err := p.Dialled(tc.in, tc.area); err != nil || got != tc.want {
			t.Errorf("Dialled(%q, %q) = %q, %v; want %q", tc.in, tc.area, got, err, tc.want)
		}
	}
	for number, mobile := range map[string]bool{"+4366400": true, "+4365000": true, "+4369900": true,
		"+436621042": false, "+4365400": false, "+4311880000": false, "+491713920042": false} {
		if p.Mobile(number) != mobile {
			t.Errorf("Mobile(%s) = %v", number, !mobile)
		}
	}
	if got := p.Format("+4311880000", FormatNational); got != "011880000" {
		t.Errorf("national form %q", got)
	}
	want := []string{"112", "122", "128", "133", "140", "141", "142", "144", "147"}
	for _, n := range want {
		if got, ok := p.Emergency(n); !ok || got != n {
			t.Errorf("Emergency(%s) = %q, %v", n, got, ok)
		}
		if got, ok := p.Emergency("0" + n); !ok || got != n {
			t.Errorf("Emergency(0%s) = %q, %v", n, got, ok)
		}
	}
	for _, n := range []string{"110", "118", "143", "1330", "1331"} {
		if got, ok := p.Emergency(n); ok {
			t.Errorf("Emergency(%s) = %q, want none", n, got)
		}
	}
	if !slices.Equal(slices.Compact(slices.Sorted(maps.Values(p.EmergencyAliases()))), want) {
		t.Errorf("aliases %v", p.EmergencyAliases())
	}
	if p.Class("+4380000") != ClassFreephone || p.Class("+4382000") != ClassSharedCost || p.Class("+4372000") != ClassNational {
		t.Error("service ranges are not classed")
	}
	for _, r := range []string{"+43900", "+43901", "+43930", "+43931", "+43939"} {
		if !slices.ContainsFunc(p.RefusedByDefault, func(x Range) bool { return x.Prefix == r }) {
			t.Errorf("%s is not refused by default", r)
		}
	}
}

// Switzerland's plan follows BAKOM's numbering plan (edition 8): national
// numbers of 9 digits, mobile ranges 068 to 079 without 070 and 071, and
// the numbers every line must reach directly: the emergency services and
// the help lines of AEFV Art. 28 and 28a (112, 117, 118, 144; 142, 143,
// 145, 147) and the air rescue of Art. 29 (1414, 1415).
func TestSwissNumbers(t *testing.T) {
	p := plan(t, "CH")
	for _, tc := range []struct{ in, area, want string }{
		{"051 012 34 56", "", "+41510123456"},
		{"051 098 76 54", "", "+41510987654"},
		{"+41 51 023 45 67", "", "+41510234567"},
		{"0043 1 1880000", "", "+4311880000"},
	} {
		if got, err := p.Dialled(tc.in, tc.area); err != nil || got != tc.want {
			t.Errorf("Dialled(%q, %q) = %q, %v; want %q", tc.in, tc.area, got, err, tc.want)
		}
	}
	for _, in := range []string{"051 012", "0510123456123456"} {
		if got, err := p.Dialled(in, ""); err == nil {
			t.Errorf("Dialled(%q) = %q, want an error", in, got)
		}
	}
	for number, mobile := range map[string]bool{"+4179000": true, "+4175000": true, "+4168000": true,
		"+41510123456": false, "+4171000": false, "+4158000": false} {
		if p.Mobile(number) != mobile {
			t.Errorf("Mobile(%s) = %v", number, !mobile)
		}
	}
	want := []string{"112", "117", "118", "142", "143", "144", "145", "147", "1414", "1415"}
	for _, n := range want {
		if got, ok := p.Emergency(n); !ok || got != n {
			t.Errorf("Emergency(%s) = %q, %v", n, got, ok)
		}
		if got, ok := p.Emergency("0" + n); !ok || got != n {
			t.Errorf("Emergency(0%s) = %q, %v", n, got, ok)
		}
	}
	for _, n := range []string{"110", "133", "140", "1410", "14140", "1441"} {
		if got, ok := p.Emergency(n); ok {
			t.Errorf("Emergency(%s) = %q, want none", n, got)
		}
	}
	if p.Class("+4180000") != ClassFreephone || p.Class("+4184800") != ClassSharedCost {
		t.Error("service ranges are not classed")
	}
	for _, r := range []string{"+41900", "+41901", "+41906"} {
		if !slices.ContainsFunc(p.RefusedByDefault, func(x Range) bool { return x.Prefix == r }) {
			t.Errorf("%s is not refused by default", r)
		}
	}
}

// France's plan follows Arcep's numbering plan (decision 2018-0881): 0
// and 00 as prefixes, nine-digit national numbers, the emergency numbers
// of decision 02-1179's annex with the two-digit 15, 17 and 18, and 3651
// before a number hides the caller's number for that call.
func TestFrenchNumbers(t *testing.T) {
	p := plan(t, "FR")
	for _, tc := range []struct{ in, want string }{
		{"01 99 00 12 34", "+33199001234"},
		{"06 39 98 12 34", "+33639981234"},
		{"+33 1 99 00 12 34", "+33199001234"},
		{"0033 199001234", "+33199001234"},
	} {
		if got, err := p.Dialled(tc.in, ""); err != nil || got != tc.want {
			t.Errorf("Dialled(%q) = %q, %v, want %s", tc.in, got, err, tc.want)
		}
	}
	for _, in := range []string{"015", "017", "018", "0199", "99001234"} {
		if got, err := p.Dialled(in, ""); err == nil {
			t.Errorf("Dialled(%q) = %q, want no number", in, got)
		}
	}
	if !p.Mobile("+33639981234") || !p.Mobile("+3373900") || p.Mobile("+33199001234") || p.Mobile("+3393900") {
		t.Error("mobile ranges are wrong")
	}
	want := []string{"112", "114", "115", "116000", "116117", "119", "15", "17", "18", "191", "196", "197"}
	if got := slices.Sorted(slices.Values(p.EmergencyPlan.Numbers)); !slices.Equal(got, want) {
		t.Fatalf("emergency numbers %v", got)
	}
	for dialled, n := range map[string]string{"15": "15", "015": "15", "+33 15": "15", "0033 0 17": "17", "3651 18": "18", "365115": "15", "#31#112": "112", "3651 0112": "112"} {
		if got, ok := p.Emergency(dialled); !ok || got != n {
			t.Errorf("Emergency(%q) = %q, %v, want %s", dialled, got, ok, n)
		}
	}
	for _, dialled := range []string{"150", "1700", "0150", "016", "110", "113", "144", "116111", "3651"} {
		if got, ok := p.Emergency(dialled); ok {
			t.Errorf("Emergency(%q) = %q, want none", dialled, got)
		}
	}
	if rest, ok := p.StripAnonymous("3651 0199001234"); !ok || rest != " 0199001234" {
		t.Errorf("StripAnonymous = %q, %v", rest, ok)
	}
	if p.Class("+3380000") != ClassFreephone || p.Class("+3380600") != ClassNational {
		t.Error("classes are wrong")
	}
	refused := map[string]bool{}
	for _, r := range p.RefusedByDefault {
		refused[r.Prefix] = true
	}
	if !refused["+3381"] || !refused["+3382"] || !refused["+3389"] || refused["+3380"] {
		t.Errorf("refused %v", refused)
	}
}

// Italy has open numbering (AGCOM delibera 8/15/CIR): no national prefix,
// the 0 of a geographic number stays part of it in every form, and the six
// emergency numbers of art. 12.
func TestItalianNumbers(t *testing.T) {
	p := plan(t, "IT")
	for _, tc := range []struct{ in, area, want string }{
		{"06 12345678", "", "+390612345678"},
		{"011 1234567", "", "+390111234567"},
		{"333 1234567", "", "+393331234567"},
		{"+39 06 12345678", "", "+390612345678"},
		{"0039 0612345678", "", "+390612345678"},
		// No local numbers to complete: the area code plays no part.
		{"0612345678", "6", "+390612345678"},
	} {
		if got, err := p.Dialled(tc.in, tc.area); err != nil || got != tc.want {
			t.Errorf("Dialled(%q, %q) = %q, %v, want %s", tc.in, tc.area, got, err, tc.want)
		}
	}
	// District codes never start with 0 (Allegato A, art. 7 (3)): "00" is
	// only ever the international prefix.
	for _, in := range []string{"0112", "0113", "1530", "06123", "061234567890", "+39 001530", "+39 0012345678"} {
		if got, err := p.Dialled(in, ""); err == nil {
			t.Errorf("Dialled(%q) = %q, want no number", in, got)
		}
	}
	if p.Format("+390612345678", FormatNational) != "0612345678" || p.Display("+390612345678") != "0612345678" {
		t.Error("the national form loses or doubles the 0")
	}
	if !p.Mobile("+393331234567") || p.Mobile("+390612345678") {
		t.Error("mobile ranges are wrong")
	}
	want := []string{"112", "113", "114", "115", "118", "1530"}
	if got := slices.Sorted(slices.Values(p.EmergencyPlan.Numbers)); !slices.Equal(got, want) {
		t.Fatalf("emergency numbers %v", got)
	}
	forms := p.EmergencyForms()
	// No national prefix, so no "+39 0 112" or "0039 0 113" forms: those
	// would be Turin's numbers (011…) written internationally.
	for f := range forms {
		if strings.HasPrefix(f, "+390") || strings.HasPrefix(f, "00390") {
			t.Errorf("form %q puts a 0 after the country code", f)
		}
	}
	for dialled, n := range map[string]string{"112": "112", "0113": "113", "+39 115": "115", "0039118": "118", "1530": "1530"} {
		if got, ok := p.Emergency(dialled); !ok || got != n {
			t.Errorf("Emergency(%q) = %q, %v, want %s", dialled, got, ok, n)
		}
	}
	for _, dialled := range []string{"0111234567", "01121234", "1131", "117", "1515", "1522", "+390113"} {
		if got, ok := p.Emergency(dialled); ok {
			t.Errorf("Emergency(%q) = %q, want none", dialled, got)
		}
	}
}

// Luxembourg has no national prefix and no area codes (ILR): numbers of
// variable length are dialled whole, and 112 and 113 are the emergency
// numbers.
func TestLuxembourgNumbers(t *testing.T) {
	p := plan(t, "LU")
	for _, tc := range []struct{ in, want string }{
		{"4796 1234", "+35247961234"},
		{"26 12 34 56", "+35226123456"},
		{"621 123 456", "+352621123456"},
		{"+352 621 123 456", "+352621123456"},
		{"00352 4796 1234", "+35247961234"},
	} {
		if got, err := p.Dialled(tc.in, ""); err != nil || got != tc.want {
			t.Errorf("Dialled(%q) = %q, %v, want %s", tc.in, got, err, tc.want)
		}
	}
	// Numbers beginning with 0 are an operator's own: "0112" is no number.
	for _, in := range []string{"0112", "0113", "012345678901"} {
		if got, err := p.Dialled(in, ""); err == nil {
			t.Errorf("Dialled(%q) = %q, want no number", in, got)
		}
	}
	if !p.Mobile("+352621123456") || p.Mobile("+35247961234") {
		t.Error("mobile ranges are wrong")
	}
	if got := slices.Sorted(slices.Values(p.EmergencyPlan.Numbers)); !slices.Equal(got, []string{"112", "113"}) {
		t.Fatalf("emergency numbers %v", got)
	}
	for dialled, n := range map[string]string{"113": "113", "0112": "112", "+352 113": "113", "00352112": "112"} {
		if got, ok := p.Emergency(dialled); !ok || got != n {
			t.Errorf("Emergency(%q) = %q, %v, want %s", dialled, got, ok, n)
		}
	}
	for _, dialled := range []string{"1130", "110", "15", "+3520113"} {
		if got, ok := p.Emergency(dialled); ok {
			t.Errorf("Emergency(%q) = %q, want none", dialled, got)
		}
	}
}

// In every country no form of an emergency number is also a number of the
// country: read as a dialled number it is none of the plan's, so a call
// meant for one can never be taken for the other. ("+112" reads as a
// string of another country code; no country's numbers are that short.)
func TestNoEmergencyFormIsANumber(t *testing.T) {
	for _, c := range Countries() {
		p := plan(t, c)
		for f, n := range p.EmergencyForms() {
			key, _ := EmergencyKey(f)
			if rest, ok := p.StripAnonymous(key); ok {
				key = rest
			}
			for _, pre := range []string{"#31#", "*31#"} {
				key = strings.TrimPrefix(key, pre)
			}
			if e, err := p.Dialled(key, ""); err == nil && p.Domestic(e) {
				t.Errorf("%s: %q, a form of %s, is the number %s", c, f, n, e)
			}
		}
	}
}
