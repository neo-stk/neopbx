package numbering

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// The numbers in these tests come from the ranges the Bundesnetzagentur
// reserves for made-up numbers: Berlin (0)30 23125 000 to 999, Hamburg
// (0)40 66969 xxx, the mobile block (0)171 39200 00 to 99 and
// (0)176 040690 00 to 99 (decision P24).

func germany(t *testing.T) *Plan {
	t.Helper()
	p, err := Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGermanDialledNumbersBecomeE164(t *testing.T) {
	p := germany(t)
	for _, tc := range []struct {
		in, area, want string
	}{
		{"+493023125000", "", "+493023125000"},
		{"+49 30 23125001", "", "+493023125001"},
		{"0049 30 23125002", "", "+493023125002"},
		{"030 23125003", "", "+493023125003"},
		{"030/231 25-004", "", "+493023125004"},
		{"(030) 23125005", "", "+493023125005"},
		{"040 66969123", "", "+494066969123"},
		{"0171 3920042", "", "+491713920042"},
		{"0176 04069077", "", "+4917604069077"},
		{"+49 171 3920099", "", "+491713920099"},
		{"0043 1 2345678", "", "+4312345678"},
		{"+44 20 7946 0000", "", "+442079460000"},
		{"23125006", "30", "+493023125006"},
		{"66969007", "40", "+494066969007"},
	} {
		got, err := p.Dialled(tc.in, tc.area)
		if err != nil || got != tc.want {
			t.Errorf("Dialled(%q, %q) = %q, %v; want %q", tc.in, tc.area, got, err, tc.want)
		}
	}
}

func TestGermanDialledNumbersThatAreNotNumbers(t *testing.T) {
	p := germany(t)
	for _, in := range []string{
		"", "201", "23125006", // a local number needs an area code
		"0", "00", "0123", "+0493023125000",
		"+4930231250001234567", "030abc", "*21#", "anonymous",
	} {
		if got, err := p.Dialled(in, ""); err == nil {
			t.Errorf("Dialled(%q) = %q, want an error", in, got)
		}
	}
}

func TestGermanNumbersInEveryProviderFormat(t *testing.T) {
	p := germany(t)
	for _, tc := range []struct {
		e164                            string
		e164v, noPlus, national, intl00 string
	}{
		{"+493023125000", "+493023125000", "493023125000", "03023125000", "00493023125000"},
		{"+491713920042", "+491713920042", "491713920042", "01713920042", "00491713920042"},
		{"+4917604069077", "+4917604069077", "4917604069077", "017604069077", "004917604069077"},
		// Another country's number has no national form here.
		{"+442079460000", "+442079460000", "442079460000", "00442079460000", "00442079460000"},
	} {
		for f, want := range map[Format]string{
			FormatE164: tc.e164v, FormatE164NoPlus: tc.noPlus, FormatNational: tc.national, FormatInternational00: tc.intl00,
		} {
			if got := p.Format(tc.e164, f); got != want {
				t.Errorf("Format(%s, %s) = %q, want %q", tc.e164, f, got, want)
			}
		}
	}
	if got := p.Format("110", FormatE164NoPlus); got != "110" {
		t.Errorf("a short number changed: %q", got)
	}
}

func TestGermanCallerNumbersFromProviders(t *testing.T) {
	p := germany(t)
	for _, tc := range []struct {
		in   string
		as   Format
		want string
	}{
		{"+493023125010", FormatE164, "+493023125010"},
		{"03023125011", FormatNational, "+493023125011"},
		{"00493023125012", FormatInternational00, "+493023125012"},
		{"493023125013", FormatE164NoPlus, "+493023125013"},
		{"03023125014", FormatE164NoPlus, "+493023125014"},
		{"01713920015", FormatE164, "+491713920015"},
		{"0044 20 7946 0001", FormatNational, "+442079460001"},
	} {
		got, ok := p.Received(tc.in, tc.as)
		if !ok || got != tc.want {
			t.Errorf("Received(%q, %s) = %q, %v; want %q", tc.in, tc.as, got, ok, tc.want)
		}
	}
	for _, in := range []string{"", "anonymous", "Anonymous", "493023125013", "sip:x", "+49"} {
		if got, ok := p.Received(in, FormatNational); ok {
			t.Errorf("Received(%q) = %q, want nothing", in, got)
		}
	}
	// Round trip: every format reads back as the same number.
	for _, e := range []string{"+493023125099", "+491713920077", "+4917604069001"} {
		for _, f := range Formats {
			if got, ok := p.Received(p.Format(e, f), f); !ok || got != e {
				t.Errorf("%s written as %s reads back as %q, %v", e, f, got, ok)
			}
		}
	}
}

func TestGermanEmergencyNumbers(t *testing.T) {
	p := germany(t)
	// The forms, written out here from what phones, apps, links and
	// redials send, not from EmergencyForms: the list must be exactly
	// this.
	want := map[string]string{}
	for _, n := range []string{"110", "112"} {
		for _, f := range []string{
			n, "0" + n, // the national or an outside-line 0
			"+" + n, "00" + n, // a plus or 00 before the bare number
			"+49" + n, "+490" + n, "0049" + n, "00490" + n, // international, also with the trunk 0
			"00049" + n, "000490" + n, // an outside-line 0 before the 00 forms
		} {
			for _, pre := range []string{"", "#31#", "*31#"} { // hidden or shown number for one call
				want[pre+f] = n
			}
		}
	}
	if got := p.EmergencyForms(); !maps.Equal(got, want) {
		for f, n := range want {
			if got[f] != n {
				t.Errorf("form %s of %s is missing", f, n)
			}
		}
		for f := range got {
			if _, ok := want[f]; !ok {
				t.Errorf("%s is a form, want none", f)
			}
		}
	}
	for in, want := range map[string]string{
		"110": "110", "112": "112", " 112 ": "112", "\t112\n": "112",
		"+49 112": "112", "+49 (0) 112": "112", "0049 112": "112",
		// As a tel: link or a contact writes it, also with a no-break
		// space.
		"+49-112": "112", "+49.112": "112", "(0)112": "112", "0049/112": "112", "+49\u00a0112": "112",
		"#31# +49 112": "112", "*31#0049-110": "110",
		// Tones after the number, URI parameters and a phone's send key
		// (#1234).
		"112,1": "112", "112,,5": "112", "112:1": "112", "112x5": "112", "112X": "112", "#31#112x": "112",
		"112;phone-context=+49": "112", "+49 112;user=phone": "112", "112#": "112", "112 #": "112",
		"#31#112#": "112", "*31#110#,1": "110",
		// A run of # is the send key too: an app, a softphone or a phone
		// that does not send on # passes every # on (P157b).
		"112##": "112", "112###": "112", "#31#112##": "112", "0112##": "112", "112 # #": "112", "112##,1": "112",
		"112" + strings.Repeat("#", 20): "112", "#31#0112" + strings.Repeat("#", 20): "112",
		// A pause, a wait or "ext" ends the number too, and any number of
		// codes that hide or show it may come before it (P158).
		"112p4": "112", "112P4": "112", "112w4": "112", "112 ext 5": "112", "112EXT5": "112", "112p": "112",
		"#31##31#112": "112", "#31#*31#112": "112", "*31##31#*31#110#": "110", "#31# #31# +49 112": "112",
		// *67 before it, and the dashes and spaces text carries, as the phone
		// app reads them (P158c (4), #1916)
		"*67112": "112", "*67 0112": "112", "#31#*67 110": "110", "1\u20131\u20132": "112", "\u2212112": "112",
		"1\u00ad12": "112", "112\u2009": "112", "1\u202f12": "112", "+49\u2011112": "112",
		// They go before the end of the number is found: a dash inside "ext" still ends it, as in the
		// failsafe (review35 M8)
		"112e\u2013xt5": "112", "110\u2009p\u20094": "110",
	} {
		if got, ok := p.Emergency(in); !ok || got != want {
			t.Errorf("Emergency(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	// Numbers that only look like one, and forms with something that is
	// no separator.
	for _, in := range []string{
		"111", "1120", "1121", "112112", "116117", "11", "",
		"+491120", "+4911", "+49 30 112", "+43112", "0043112", "+1112",
		// E.164 without its plus: a local number with an area code.
		"49112", "490112", "49110", "490110",
		"491123", "4912", "4900112", "+4900112", "0+49112", "049112", "0490112",
		"11x2", "11,2", "1;12", ",112", "x112", "11#2", "11##2", "##112", "112a", "112a,1", "11p2", "1125", "112e", "112 e5",
		"\uff11\uff11\uff12", "*82112", "1\u20ac12",
	} {
		if got, ok := p.Emergency(in); ok {
			t.Errorf("Emergency(%q) = %q, want no emergency number", in, got)
		}
	}
	al := p.EmergencyAliases()
	if _, ok := al["112"]; ok {
		t.Error("an emergency number is its own alias")
	}
	if len(al) != len(want)-2 {
		t.Errorf("%d aliases, want %d", len(al), len(want)-2)
	}
}

func TestGermanAnonymousPrefixAndKinds(t *testing.T) {
	p := germany(t)
	if rest, ok := p.StripAnonymous("#31#03023125000"); !ok || rest != "03023125000" {
		t.Errorf("StripAnonymous = %q, %v", rest, ok)
	}
	if rest, ok := p.StripAnonymous("03023125000"); ok || rest != "03023125000" {
		t.Errorf("StripAnonymous without a prefix = %q, %v", rest, ok)
	}
	if _, ok := p.StripAnonymous("#31#"); ok {
		t.Error("the prefix alone is not an anonymous call")
	}
	if !p.Mobile("+491713920042") || !p.Mobile("+4917604069077") || p.Mobile("+493023125000") || p.Mobile("+4417100000000") {
		t.Error("mobile ranges are wrong")
	}
	if !p.Domestic("+493023125000") || p.Domestic("+442079460000") {
		t.Error("domestic is wrong")
	}
	if p.Display("+493023125000") != "03023125000" || p.Display("+442079460000") != "+442079460000" {
		t.Error("display is wrong")
	}
}

func TestGermanRefusedRangesByDefault(t *testing.T) {
	p := germany(t)
	want := map[string]bool{"+49900": true, "+49137": true, "+49118": true, "+4912": true}
	for _, r := range p.RefusedByDefault {
		delete(want, r.Prefix)
		if !ValidPrefix(r.Prefix) || r.Note == "" {
			t.Errorf("range %+v", r)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing premium ranges: %v", want)
	}
	// 0900 numbers fall into the range in every way they can be dialled.
	for _, in := range []string{"0900 1234567", "0049 900 1234567", "+49 900 1234567"} {
		e, err := p.Dialled(in, "")
		if err != nil || e[:6] != "+49900" {
			t.Errorf("Dialled(%q) = %q, %v", in, e, err)
		}
	}
}

func TestCountryFilesAreChecked(t *testing.T) {
	good := `{"format":1,"country":"XY","name":"X","country_code":"99","international_prefix":"00","national_prefix":"0",
		"national_number_min_digits":4,"national_number_max_digits":12,"mobile_prefixes":[],"emergency":{"numbers":["112"],"dialled_prefixes":[],"basis":{"112":"Law § 1"}},
		"anonymous_prefixes":[],"refused_by_default":[],"sources":[{"url":"https://example.org","read_date":"2026-12-05"}]}`
	if _, err := Parse([]byte(good)); err != nil {
		t.Fatalf("a good file is refused: %v", err)
	}
	for name, bad := range map[string]string{
		"unknown field": `{"format":1,"extra":1}`,
		"no emergency":  `{"format":1,"country":"XY","name":"X","country_code":"99","international_prefix":"00","national_number_min_digits":4,"national_number_max_digits":12,"emergency":{"numbers":[]},"sources":[{"url":"https://example.org","read_date":"x"}]}`,
		"bad prefix":    `{"format":1,"country":"XY","name":"X","country_code":"99","international_prefix":"00","national_number_min_digits":4,"national_number_max_digits":12,"emergency":{"numbers":["112"],"basis":{"112":"x"}},"refused_by_default":[{"prefix":"0900","note":"x"}],"sources":[{"url":"https://example.org","read_date":"x"}]}`,
		"no basis":      `{"format":1,"country":"XY","name":"X","country_code":"99","international_prefix":"00","national_number_min_digits":4,"national_number_max_digits":12,"emergency":{"numbers":["112"],"basis":{"112":" "}},"sources":[{"url":"https://example.org","read_date":"x"}]}`,
		"stray basis":   `{"format":1,"country":"XY","name":"X","country_code":"99","international_prefix":"00","national_number_min_digits":4,"national_number_max_digits":12,"emergency":{"numbers":["112"],"basis":{"112":"x","110":"x"}},"sources":[{"url":"https://example.org","read_date":"x"}]}`,
		"no sources":    `{"format":1,"country":"XY","name":"X","country_code":"99","international_prefix":"00","national_number_min_digits":4,"national_number_max_digits":12,"emergency":{"numbers":["112"]}}`,
		"too long":      `{"format":1,"country":"XY","name":"X","country_code":"999","international_prefix":"00","national_number_min_digits":4,"national_number_max_digits":13,"emergency":{"numbers":["112"],"basis":{"112":"x"}},"sources":[{"url":"https://example.org","read_date":"x"}]}`,
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Get("ZZ"); err == nil {
		t.Error("an unknown country has a plan")
	}
	if got := Countries(); !slices.Contains(got, "DE") || !slices.IsSorted(got) {
		t.Errorf("countries %v", got)
	}
}

func TestNumberPatterns(t *testing.T) {
	for _, tc := range []struct {
		pattern, number string
		want            bool
	}{
		{"+493023125000", "+493023125000", true},
		{"+493023125000", "+493023125001", false},
		{"+4930231250*", "+493023125099", true},
		{"+4930231250*", "+494066969000", false},
		{"*099", "+493023125099", true},
		{"*099", "+493023125098", false},
		{"*", "+493023125000", true},
		{"*", "", true},
		{"anonymous", "", true},
		{"anonymous", "+493023125000", false},
		{"+4930*", "", false},
	} {
		if got := Match(tc.pattern, tc.number); got != tc.want {
			t.Errorf("Match(%q, %q) = %v", tc.pattern, tc.number, got)
		}
	}
	for _, p := range []string{"anonymous", "*", "+4930*", "*123", "0900*", "+493023125000"} {
		if !ValidPattern(p) {
			t.Errorf("%q refused", p)
		}
	}
	for _, p := range []string{"", "**", "+49*30", "abc", "+", "anonym", "1234567890123456"} {
		if ValidPattern(p) {
			t.Errorf("%q accepted", p)
		}
	}
}

// PlusPrefixes holds the codes that hide or show the caller's number and
// every plan's anonymous prefixes; each emergency form with a plus after
// its start begins with one of them.
func TestPlusPrefixesCoverEveryFormWithAPlusInside(t *testing.T) {
	pre := PlusPrefixes()
	for _, want := range []string{"#31#", "*31#", "3651"} {
		if !slices.Contains(pre, want) {
			t.Errorf("PlusPrefixes() = %v, misses %q", pre, want)
		}
	}
	for _, c := range Countries() {
		p, _ := Get(c)
		for form := range p.EmergencyForms() {
			i := strings.LastIndexByte(form, '+')
			if i <= 0 {
				continue
			}
			if !slices.Contains(pre, form[:i]) {
				t.Errorf("%s: %q has a plus after %q, which PlusPrefixes() lacks", c, form, form[:i])
			}
		}
	}
}

// A dialled string splits into the number, the tones for after the answer
// and parameters that are dropped (#1234).
func TestSplitDialled(t *testing.T) {
	for _, c := range []struct {
		in, number, tones string
		ok                bool
	}{
		{"+49 30 23125000", "+49 30 23125000", "", true},
		{"+49 30 23125000,,5", "+49 30 23125000", ",,5", true},
		{"+49 30 23125000,5,1#", "+49 30 23125000", ",5,1#", true},
		{"+49 30 23125000 x 5", "+49 30 23125000 ", ",5", true},
		{"+49 30 23125000, 5-1", "+49 30 23125000", ",51", true},
		{"+4930231250000x5", "+4930231250000", ",5", true},
		{"03023125000:5", "03023125000", ",5", true},
		{"03023125000,a*", "03023125000", ",A*", true},
		{"03023125000;phone-context=+49", "03023125000", "", true},
		{"03023125000,5;user=phone", "03023125000", ",5", true},
		{"03023125000,", "03023125000", "", true},
		{"03023125000,5p", "03023125000", ",5,", true},
		{"030 23125000p5", "030 23125000", ",5", true},
		{"03023125000w5", "03023125000", ",5", true},
		{"03023125000 ext 5", "03023125000 ", ",5", true},
		{"03023125000Ext.5", "03023125000", ",5", true},
		{"03023125000,5q", "03023125000", "", false},
		{"03023125000#", "03023125000", "", true},
		{"030 23125000 # ", "030 23125000", "", true},
		{"03023125000##", "03023125000", "", true},
		{"112###", "112", "", true},
		{"030 23125000 # # ", "030 23125000", "", true},
		{"*30##", "*30", "", true},
		{"*##", "*##", "", true},
		{"112" + strings.Repeat("#", 20), "112", "", true},
		{"03023125000" + strings.Repeat("#", 20) + ",5", "03023125000", ",5", true},
		{"*30#", "*30", "", true},
		{"#31#", "#31", "", true},
		{"*#", "*#", "", true},
		{"#", "#", "", true},
	} {
		number, tones, ok := SplitDialled(c.in)
		if number != c.number || tones != c.tones && c.ok || ok != c.ok {
			t.Errorf("SplitDialled(%q) = %q, %q, %v; want %q, %q, %v", c.in, number, tones, ok, c.number, c.tones, c.ok)
		}
	}
}

// The number SplitDialled leaves is the same emergency number as the
// whole dialled string, in every country and with every ending, so the
// engine reads it as the failsafe does.
func TestSplitDialledKeepsTheEmergencyReading(t *testing.T) {
	endings := []string{"", "#", " #", "##", "###", strings.Repeat("#", 20), " # #", "##,1", ",1", ",,5#", ":1", "x", "X2", ";user=phone", "#;user=phone", ",1;x", "a", ",a", ",p"}
	for _, country := range Countries() {
		p, err := Get(country)
		if err != nil {
			t.Fatal(err)
		}
		for form := range p.EmergencyForms() {
			for _, end := range endings {
				in := form + end
				number, _, _ := SplitDialled(in)
				a, aok := p.Emergency(in)
				b, bok := p.Emergency(number)
				if a != b || aok != bok {
					t.Errorf("%s: %q is %q (%v), its number %q is %q (%v)", country, in, a, aok, number, b, bok)
				}
			}
			if strings.ContainsAny(form, NumberEnds) || strings.HasSuffix(form, "#") {
				t.Errorf("%s: form %q holds a byte that ends a number or ends with #", country, form)
			}
		}
	}
}

// *31# shows the caller's number and #31# hides it in every country; the
// plan's own prefixes hide it too (#1233).
func TestStripPresentation(t *testing.T) {
	p := germany(t)
	for _, c := range []struct {
		in, rest string
		hide, ok bool
	}{
		{"*31#03023125000", "03023125000", false, true},
		{"#31#03023125000", "03023125000", true, true},
		{"*31#", "*31#", false, false},
		{"03023125000", "03023125000", false, false},
		{"*67 03023125000", "*67 03023125000", false, false},
	} {
		rest, hide, ok := p.StripPresentation(c.in)
		if rest != c.rest || hide != c.hide || ok != c.ok {
			t.Errorf("StripPresentation(%q) = %q, %v, %v; want %q, %v, %v", c.in, rest, hide, ok, c.rest, c.hide, c.ok)
		}
	}
	fr, err := Get("fr")
	if err != nil {
		t.Fatal(err)
	}
	if rest, hide, ok := fr.StripPresentation("3651 0199001234"); !ok || !hide || rest != " 0199001234" {
		t.Errorf("France's 3651 = %q, %v, %v", rest, hide, ok)
	}
}
