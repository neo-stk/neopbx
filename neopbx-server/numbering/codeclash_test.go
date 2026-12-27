package numbering

import "testing"

// A dial code clashes with an emergency number when it is a form of one,
// the start of one for a code that takes digits after it, or a code that
// hides or shows the caller's number; the default codes clash in no
// country.
func TestCodeClash(t *testing.T) {
	de, err := Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		code   string
		digits bool
	}{{"*31#112", false}, {"#31#110", false}, {"*31#1", true}, {"*31#11", true}, {"*3", true}, {"#31#", false}, {"*31#", false}, {"*31#5", false}, {"#31#5", true}, {"*31#+4", true}, {"#3", false}, {"#31", false}, {"#31#", true}, {"*31#", true},
		// *67 before an emergency number (P158e (1)): *6 and *67 with an extension after them, and any code
		// that goes on after *67
		{"*6", true}, {"*67", true}, {"*671", true}, {"*6711", true}, {"*671", false}, {"*67112", false}, {"*67#", false}} {
		if !de.CodeClash(c.code, c.digits) {
			t.Errorf("%q (digits %v) does not clash in Germany", c.code, c.digits)
		}
	}
	for _, c := range []struct {
		code   string
		digits bool
	}{{"*31", false}, {"*3", false}, {"*20*", true}, {"#5", true}, {"*31*", true}, {"#5", false}, {"#30", false},
		// A finished *6 or *67 starts no emergency number
		{"*6", false}, {"*67", false}, {"*68", true}} {
		if de.CodeClash(c.code, c.digits) {
			t.Errorf("%q (digits %v) clashes in Germany", c.code, c.digits)
		}
	}
	ch, err := Get("CH")
	if err != nil {
		t.Fatal(err)
	}
	if !ch.CodeClash("*31#117", false) || de.CodeClash("*31*117", false) {
		t.Error("*31#117 is Switzerland's police after the code that shows the number")
	}
	nl, err := Get("NL")
	if err != nil {
		t.Fatal(err)
	}
	// *31* before an emergency number on a Dutch server (#2687)
	if !nl.CodeClash("*31*", true) || !nl.CodeClash("*31*5", false) || nl.CodeClash("*31", false) {
		t.Error("the Dutch *31* does not clash with a code that goes on after it, or clashes with *31")
	}
	defaults := map[string]bool{"*20*": true, "*30": false, "*31": false, "*32": false, "*33": false, "*34": false, "*35": false,
		"*97": false, "*4": true, "*00*": true, "*10*": true, "*77*": true, "*80": true, "*81": true, "*82": true,
		"*21*": true, "#21": false, "*61*": true, "#61": false, "*68*": true, "#68": false}
	for _, country := range Countries() {
		p, err := Get(country)
		if err != nil {
			t.Fatal(err)
		}
		for code, digits := range defaults {
			if p.CodeClash(code, digits) {
				t.Errorf("%s: the default code %q clashes", country, code)
			}
		}
	}
}
