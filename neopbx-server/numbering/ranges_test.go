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
// them: the police's number and the one for victims of crime go out and nothing else of 0900 does, a 976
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
		{"NL", "", "0900 0101", false},
		{"NL", "", "0900 0102", true},
		{"NL", "", "0900 01011", true},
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

// A new server puts through every help line of its country.
func TestNoDefaultRangeRefusesAHelpLine(t *testing.T) {
	for _, country := range Countries() {
		p := plan(t, country)
		var ranges, allowed []string
		for _, r := range p.RefusedByDefault {
			ranges = append(ranges, r.Prefix)
		}
		for _, r := range p.AllowedByDefault {
			allowed = append(allowed, r.Prefix)
		}
		for _, h := range p.HelpLines {
			if e, ok := p.HelpLine(h.Number); !ok || p.Refuses(ranges, allowed, e) {
				t.Errorf("%s: the help line %s (%s) is refused", country, h.Number, h.Note)
			}
		}
	}
}
