package numbering

import (
	"strings"
	"testing"
)

func TestRangesTakeAnyDigitForAnX(t *testing.T) {
	for s, want := range map[string]bool{"+49900": true, "+1xxx976": true, "+xx976": false, "+1xxx": false, "+1x*976": false,
		"1xxx976": false, "+0xx976": false, "+1XXX976": false, "": false, "+": false, "+" + strings.Repeat("1", 16): false} {
		if got := ValidRange(s); got != want {
			t.Errorf("ValidRange(%q) = %v", s, got)
		}
	}
}

// The defaults of the Netherlands and the United States as calls meet
// them: the police's number goes out and nothing else of 0900 does, a 976
// number is refused however it is dialled, and only at that place (#2695).
func TestDefaultRangesAndTheirExceptions(t *testing.T) {
	for _, tc := range []struct {
		country, area, dialled string
		refused                bool
	}{
		{"NL", "", "0900 8844", false},
		{"NL", "", "0031 " + "900 8844", false},
		{"NL", "", "0900 8845", true},
		{"NL", "", "0900 88441", true},
		{"NL", "", "0906 8844", true},
		{"US", "212", "9761234", true},
		{"US", "", "1 212 " + "976 1234", true},
		{"US", "", "212 " + "976 1234", true},
		{"US", "", "976 555 0100", false},
		{"US", "", "1 800 " + "976 1234", false},
		{"US", "", "888 " + "976 1234", false},
		{"US", "", "1 822 " + "976 1234", true},
	} {
		p := plan(t, tc.country)
		var ranges, allowed []string
		for _, r := range p.RefusedByDefault {
			ranges = append(ranges, r.Prefix)
		}
		for _, r := range p.AllowedByDefault {
			allowed = append(allowed, r.Prefix)
		}
		e, err := p.Dialled(tc.dialled, tc.area)
		if err != nil {
			t.Errorf("%s: Dialled(%q): %v", tc.country, tc.dialled, err)
		} else if got := p.Refuses(ranges, allowed, e); got != tc.refused {
			t.Errorf("%s: %s (%s) refused: %v", tc.country, tc.dialled, e, got)
		}
	}
}

func TestSpecialRateNamesNumbersThatCostMore(t *testing.T) {
	for number, want := range map[string]bool{
		"+49900012345": true, "+491800123456": true, "+49700123456": true, "+4911833": true, "+881000000000": true, "+979000000000": true, "+80800000000": true,
		"+878000000000000": true, "+870000000000": true, "+882000000000": true, "+883000000000": true, "+88800000000": true,
		"+15005550123": true, "+15255550123": true, "+15385550123": true, "+16005550123": true, "+17005550123": true, "+15305550123": false,
		"+46701740605": false,
		"+43810123456": true, "+447000000000": true, "+33899123": true, "+333639": true, "+19005550123": true,
		"+493023125000": false, "+491713920000": false, "+49800123456": false, "+4932123125000": false,
		"+431012345": false, "+12125550123": false, "+18765550123": false, "+18009765501": false,
	} {
		if got := SpecialRate(number); got != want {
			t.Errorf("%s: %v, want %v", number, got, want)
		}
	}
}

func TestKnownCountryNamesCountriesWithANumberPlan(t *testing.T) {
	for number, want := range map[string]bool{
		"+493023125000": true, "+12125550123": true, "+18009765501": true, "+390612345678": true,
		"+46701740605": false, "+18765550123": false, "+979000000000": false,
	} {
		if got := KnownCountry(number); got != want {
			t.Errorf("%s: %v, want %v", number, got, want)
		}
	}
}
