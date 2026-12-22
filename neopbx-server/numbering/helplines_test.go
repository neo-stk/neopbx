package numbering

import (
	"fmt"
	"testing"
)

var sprintf = fmt.Sprintf

// Every form of a help line is one, in each country, and look-alikes are
// not (decision P86).
func TestHelpLinesInEveryForm(t *testing.T) {
	for country, cases := range map[string]map[string]string{
		"DE": {
			"116123": "+49116123", "116 123": "+49116123", "+49 116 123": "+49116123", "0049116123": "+49116123",
			"+49 (0) 116 123": "+49116123", "0116123": "+49116123", "00049116123": "+49116123", "#31#116123": "+49116123",
			"116111": "+49116111", "116006": "+49116006", "116016": "+49116016", "116000": "+49116000", "116117": "+49116117",
			"0800 111 0 111": "+498001110111", "+49 800 1110222": "+498001110222", "0049-800-1110550": "+498001110550",
			"+49 (0)800 22 55 530": "+498002255530", "008001110111": "+498001110111",
			// #1401: poison centres and the family ministry's crisis lines
			"030 192 40": "+493019240", "+49 361 730 730": "+49361730730", "0800 40 40 020": "+498004040020",
			"08000 116 016": "+498000116016", "030 20 17 91 31": "+493020179131",
		},
		"AT": {
			"116123": "+43116123", "+43116006": "+43116006", "116016": "+43116016", "0043 116 111": "+43116111",
			"142": "+43142", "0043 147": "+43147", "141": "+43141", "01 406 43 43": "+4314064343",
		},
		"CH": {
			"143": "+41143", "+41 143": "+41143", "0041143": "+41143", "147": "+41147", "142": "+41142", "145": "+41145",
			"116111": "+41116111", "+41 116 123": "+41116123",
			// #1437
			"044 251 66 66": "+41442516666", "0848 35 45 55": "+41848354555", "+41 800 33 66 55": "+41800336655",
		},
		"FR": {
			"3114": "+333114", "39 19": "+333919", "+33 3133": "+333133", "3977": "+333977", "116111": "+33116111",
			"116 006": "+33116006", "0033 3114": "+333114",
			"115": "+33115", "119": "+33119", "116000": "+33116000", "116117": "+33116117",
			// #1401: the ministry's useful numbers and the poison centres
			"3018": "+333018", "3989": "+333989", "0 800 23 13 13": "+33800231313", "+33 9 80 98 09 30": "+33980980930",
			"04 72 11 69 11": "+33472116911", "01 40 05 48 48": "+33140054848",
		},
		"IT": {
			"1522": "+391522", "+39 1522": "+391522", "116000": "+39116000", "116006": "+39116006", "116111": "+39116111",
			"116117": "+39116117", "116123": "+39116123", "114": "+39114", "+39 114": "+39114",
			// #1437
			"06 6859 3726": "+390668593726", "02 66101029": "+390266101029", "800 186070": "+39800186070",
			"+39 800 558822": "+39800558822",
		},
		"LU": {"116000": "+352116000", "116111": "+352116111", "+352 116 123": "+352116123",
			// #1437
			"45 45 45": "+352454545", "+352 12344": "+35212344", "8002 5500": "+35280025500", "2060 1060": "+35220601060"},
		// #1858
		"BE": {"1733": "+321733", "107": "+32107", "+32 116 000": "+32116000", "1813": "+321813", "070 245 245": "+3270245245", "02 649 95 55": "+3226499555"},
		"CZ": {"116 111": "+420116111", "+420116123": "+420116123"},
		"DK": {"1813": "+451813", "+45 70 201 201": "+4570201201", "116 111": "+45116111"},
		"ES": {"017": "+34017", "028": "+34028", "016": "+34016", "024": "+34024", "+34 024": "+34024", "067 024": "+34024", "116 111": "+34116111"},
		"GB": {"111": "+44111", "116 123": "+44116123", "0800 1111": "+448001111", "141 116 123": "+44116123", "+44 800 1111": "+448001111"},
		"IE": {"116 016": "+353116016", "116 123": "+353116123", "00353116111": "+353116111", "141116000": "+353116000"},
		"LI": {"143": "+423143", "+423 147": "+423147", "116 006": "+423116006"},
		"NL": {"113": "+31113", "0800 0113": "+318000113", "116 111": "+31116111", "+31 116 123": "+31116123"},
		"PL": {"116 111": "+48116111", "0048 116123": "+48116123"},
		"US": {"988": "+1988", "9 988": "+1988", "1 988": "+1988"},
	} {
		p := plan(t, country)
		for in, want := range cases {
			if got, ok := p.HelpLine(in); !ok || got != want {
				t.Errorf("%s: HelpLine(%q) = %q, %v; want %s", country, in, got, ok, want)
			}
		}
	}
	for country, not := range map[string][]string{
		// Emergency numbers stay visible; look-alikes and E.164 without
		// its plus are other numbers.
		"DE": {"112", "110", "0112", "+49112", "116116", "1161230", "11612", "49116123", "+4930116123", "0800111012", "0800111011", "+43116123", "143", "147"},
		// The emergency numbers that call out help to a place stay
		// visible (decision P92): police, fire, ambulance, rescue, 112,
		// their accessible forms and alert lines.
		"AT": {"112", "133", "144", "122", "128", "140", "1420", "43142", "+49116123", "143"},
		// The ministry page's typo for Lyon's poison centre is a stranger's
		// number; the pharmacy and rail alert lines are no help lines
		// (#1401).
		"FR": {"112", "15", "17", "18", "114", "191", "196", "197", "3115", "31144", "0475116911", "3237", "3117"},
		"IT": {"112", "113", "115", "118", "1530", "1140", "15220"},
		"LU": {"112", "113", "116006", "116117"},
		"BE": {"112", "100", "101", "105", "1722"},
		"CZ": {"112", "150", "155", "156", "158"},
		"DK": {"112", "114"},
		"ES": {"112", "061", "062", "080", "085", "088", "091", "092", "1006", "012"},
		"GB": {"999", "112", "18000", "101", "105"},
		"IE": {"999", "112"},
		"LI": {"112", "117", "118", "144", "1414"},
		"NL": {"112", "144"},
		"PL": {"112", "997", "998", "999", "986"},
		"US": {"911", "211", "411"},
		// The university hospital's switchboard is no help line, nor is
		// the pharmacies' paid line (#1437).
		"CH": {"112", "117", "118", "144", "1414", "1415", "1430", "41143", "+43143", "044255111", "090055355"},
	} {
		p := plan(t, country)
		for _, in := range not {
			if got, ok := p.HelpLine(in); ok {
				t.Errorf("%s: HelpLine(%q) = %q, want no help line", country, in, got)
			}
		}
	}
}

// A help line that is a short code goes out as it is: 116 123 is no local
// number after the area code, and its national form has no national
// prefix. Before, 116 123 dialled in Berlin went to +49 30 116123.
func TestHelpLineShortCodesAreNoLocalNumbers(t *testing.T) {
	de := plan(t, "DE")
	e, err := de.Dialled("116 123", "30")
	if err != nil || e != "+49116123" {
		t.Fatalf("Dialled(116 123) = %q, %v", e, err)
	}
	if got := de.Format(e, FormatNational); got != "116123" {
		t.Errorf("national form %q, want 116123", got)
	}
	if got := de.Format(e, FormatE164); got != "+49116123" {
		t.Errorf("E.164 form %q", got)
	}
	if e, err := de.Dialled("0800 111 0 111", "30"); err != nil || e != "+498001110111" || de.Format(e, FormatNational) != "08001110111" {
		t.Errorf("Dialled(0800 111 0 111) = %q, %v", e, err)
	}
	// Other numbers are read as before.
	if e, err := de.Dialled("23125000", "30"); err != nil || e != "+493023125000" {
		t.Errorf("a local number: %q %v", e, err)
	}
	ch := plan(t, "CH")
	if e, err := ch.Dialled("116111", ""); err != nil || e != "+41116111" || ch.Format(e, FormatNational) != "116111" {
		t.Errorf("CH 116111: %q %v", e, err)
	}
	// Short service numbers of four digits (#1283), in a country with a
	// national prefix and in one without.
	fr := plan(t, "FR")
	if e, err := fr.Dialled("3114", ""); err != nil || e != "+333114" || fr.Format(e, FormatNational) != "3114" {
		t.Errorf("FR 3114: %q %v", e, err)
	}
	it := plan(t, "IT")
	if e, err := it.Dialled("1522", ""); err != nil || e != "+391522" || it.Format(e, FormatNational) != "1522" {
		t.Errorf("IT 1522: %q %v", e, err)
	}
}

// A plan's help lines must be digits, named once, with a note.
func TestHelpLineEntriesAreChecked(t *testing.T) {
	base := `{"format": 1, "country": "DE", "name": "Germany", "country_code": "49", "international_prefix": "00",
		"national_prefix": "0", "national_number_min_digits": 4, "national_number_max_digits": 13,
		"emergency": {"numbers": ["112"], "basis": {"112": "x"}}, "sources": [{"url": "https://example.org/", "read_date": "2026-12-10"}], "help_lines": %s}`
	for _, bad := range []string{`[{"number": "11612a", "note": "x"}]`, `[{"number": "116123", "note": ""}]`,
		`[{"number": "116123", "note": "x"}, {"number": "116123", "note": "y"}]`,
		// emergency must agree with the plan's emergency numbers (P92).
		`[{"number": "112", "note": "x"}]`, `[{"number": "116123", "emergency": true, "note": "x"}]`} {
		if _, err := Parse([]byte(sprintf(base, bad))); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	if _, err := Parse([]byte(sprintf(base, `[{"number": "116123", "note": "x"}]`))); err != nil {
		t.Errorf("a good entry: %v", err)
	}
}
