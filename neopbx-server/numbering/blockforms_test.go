package numbering

import (
	"slices"
	"strings"
	"testing"
)

// The number at the start of what a line sent is the number alone, with
// anything after it dropped (#1944).
func TestTheLeadingNumberDropsWhatFollowsIt(t *testing.T) {
	for in, want := range map[string]string{
		"+493023125100":         "+493023125100",
		"+493023125100x":        "+493023125100",
		"+493023125100x5":       "+493023125100",
		"+493023125100;foo=bar": "+493023125100",
		"+493023125100#":        "+493023125100",
		"+493023125100##":       "+493023125100",
		"+49 30 23125100 ext 5": "+49 30 23125100 ",
		" +49 (30) 23125-100 ":  "+49 (30) 23125-100",
		"+493023125100\xe2\x80": "+493023125100",
		"+493023125100\xff12":   "+493023125100",
		"0049 30 23125100,,5":   "0049 30 23125100",
		"03023125100p1":         "03023125100",
		"anonymous":             "",
		"":                      "",
		"+49+3023125100":        "+49",
		"x+493023125100":        "",
		// A plus after separators only starts the number (#1976)
		"(+493023125100)":  "(+493023125100)",
		"-+493023125100x5": "-+493023125100",
		".+493023125100":   ".+493023125100",
		"(+49+3023125100)": "(+49",
		"0+493023125100":   "0",
		"030+777":          "030",
		"+":                "+",
	} {
		if got := LeadingNumber(in); got != want {
			t.Errorf("LeadingNumber(%q) = %q, want %q", in, got, want)
		}
	}
}

// A pattern written in national or international form is the same
// pattern in E.164; one that is only a prefix, starts with "*" or is
// anonymous stays as written.
func TestABlockPatternInAnyFormIsReadInE164(t *testing.T) {
	de := germany(t)
	for in, want := range map[string]string{
		"+493023125100":    "+493023125100",
		"03023125100":      "+493023125100",
		"00493023125100":   "+493023125100",
		"030231*":          "+4930231*",
		"0049302312*":      "+49302312*",
		"+4930231*":        "+4930231*",
		"*100":             "*100",
		"*231*":            "*231*",
		"0*":               "0*",
		"00*":              "00*",
		"anonymous":        "anonymous",
		"23125100":         "23125100",
		"0302312510000000": "0302312510000000",
	} {
		if got := de.PatternE164(in); got != want {
			t.Errorf("DE PatternE164(%q) = %q, want %q", in, got, want)
		}
	}
	// Open numbering: the national number is written whole, a pattern that
	// starts with "*" stays as written
	it := plan(t, "IT")
	for in, want := range map[string]string{"06*": "+3906*", "*231*": "*231*", "*100": "*100"} {
		if got := it.PatternE164(in); got != want {
			t.Errorf("IT PatternE164(%q) = %q, want %q", in, got, want)
		}
	}
}

// Where the national prefix may be left out (North America), so may it in
// front of a pattern with a star (#2701).
func TestAPatternWithoutTheOptionalPrefixIsReadInE164(t *testing.T) {
	us := plan(t, "US")
	for in, want := range map[string]string{
		"312555*": "+1312555*", "312*": "+1312*", "1312555*": "+1312555*", "3125550188": "+13125550188",
		// Less than an area code may mean another country or the extensions
		"31*": "31*", "2*": "2*", "20*": "20*",
		"01144*": "+44*", "1*": "1*", "0*": "0*", "31255501880*": "31255501880*",
	} {
		if got := us.PatternE164(in); got != want {
			t.Errorf("US PatternE164(%q) = %q, want %q", in, got, want)
		}
	}
	if de := germany(t); de.PatternE164("312*") != "312*" {
		t.Error("312* is read as a national number in Germany, where the 0 may not be left out")
	}
	if !us.MatchAnyForm("312555*", "+13125550188") {
		t.Error("312555* does not match +13125550188")
	}
}

// DropSeparators takes out every separator byte, tabs and line breaks too.
func TestDropSeparatorsLeavesTheDigits(t *testing.T) {
	for in, want := range map[string]string{
		"+49 (30) 23125-100": "+493023125100", "030\t23125\r\n100": "03023125100", "030\v231\f25100": "03023125100",
		"030\u00a023125100": "03023125100", "+493023125100": "+493023125100",
	} {
		if got := DropSeparators(in); got != want {
			t.Errorf("DropSeparators(%q) = %q, want %q", in, got, want)
		}
	}
}

// The forms of a block that can match an E.164 number are valid patterns
// in every plan, also for the longest pattern the console accepts, so
// the failsafe's configuration is never refused for a block; national
// forms, which never match an E.164 number, are left out (#1976).
func TestTheE164FormsOfABlockAreValidPatterns(t *testing.T) {
	long := "123456789012345"
	for _, country := range Countries() {
		p, err := Get(country)
		if err != nil {
			t.Fatal(err)
		}
		for _, pattern := range []string{
			"0" + long[:14] + "*", long + "*", "00" + long[:13] + "*", "+" + long + "*", "+" + long,
			"0" + long[:14], long, "*" + long, "*" + long + "*", "anonymous", "0*", "00*",
		} {
			if !ValidPattern(pattern) {
				t.Fatalf("%q is no pattern the console accepts", pattern)
			}
			for _, f := range p.E164Patterns(pattern) {
				if !ValidPattern(f) || f == "*" {
					t.Errorf("%s: %q gives %q, no valid pattern", country, pattern, f)
				}
				if f != Anonymous && !strings.HasPrefix(f, "+") && !strings.HasPrefix(f, "*") {
					t.Errorf("%s: %q gives %q, which never matches an E.164 number", country, pattern, f)
				}
			}
		}
	}
	de := germany(t)
	for in, want := range map[string][]string{
		"011111111111111*": nil,
		"03023125150":      {"+493023125150"},
		"0302*":            {"+49302*"},
		"+4930*":           {"+4930*"},
		"*150":             {"*150"},
		"anonymous":        {"anonymous"},
		"*":                nil,
	} {
		if got := de.E164Patterns(in); !slices.Equal(got, want) {
			t.Errorf("E164Patterns(%q) = %q, want %q", in, got, want)
		}
	}
}
