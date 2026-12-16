package numbering

import "testing"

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
