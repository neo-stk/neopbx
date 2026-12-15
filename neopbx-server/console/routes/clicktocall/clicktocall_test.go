package clicktocall

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The browser extension's calls are cleaned here: every form in which a
// plan takes an emergency number must come through as it was dialled, also
// written with spaces ("3651 +33 17", "#31# +49 112"), or the extension
// refuses an emergency call the server would place (P84, #1325).
func TestCleanNumberKeepsEveryEmergencyForm(t *testing.T) {
	for _, c := range numbering.Countries() {
		p, err := numbering.Get(c)
		if err != nil {
			t.Fatal(err)
		}
		for form := range p.EmergencyForms() {
			if got := CleanNumber(form); got != form {
				t.Errorf("%s: CleanNumber(%q) = %q", c, form, got)
			}
			spaced := strings.Join(strings.Split(form, ""), " ")
			if got := CleanNumber(spaced); got != form {
				t.Errorf("%s: CleanNumber(%q) = %q", c, spaced, got)
			}
		}
	}
}

func TestCleanNumberRefusesAPlusElsewhere(t *testing.T) {
	for _, s := range []string{"", "+", "12+34", "3652+3317", "++4930", "+49+30", "112a", "#31#++49112", ",5", "03023125100,5p", "0302312510a,5"} {
		if got := CleanNumber(s); got != "" {
			t.Errorf("CleanNumber(%q) = %q, want refused", s, got)
		}
	}
	for s, want := range map[string]string{"tel:+49 30 23125 100": "+493023125100", "201": "201", "*31#+33 112": "*31#+33112",
		// URI parameters, tones and a send key (#1234).
		"tel:+49 30 23125 100;ext=5": "+493023125100", "030 23125 100,,5": "03023125100,,5", "030 23125 100 x 5": "03023125100,5",
		"112;phone-context=+49": "112", "*30#": "*30#", "112,1": "112,1"} {
		if got := CleanNumber(s); got != want {
			t.Errorf("CleanNumber(%q) = %q, want %q", s, got, want)
		}
	}
}

// Click to call places phone numbers, never dial codes (P147a), and every
// form of an emergency number is a phone number, also after the code that
// hides or shows the caller's number.
func TestDialCodesAreNoPhoneNumbers(t *testing.T) {
	for _, code := range []string{"*63", "*62700", "*32*7", "#31#*30", "*31#*35", "#", "*"} {
		if !DialCode(code) {
			t.Errorf("DialCode(%q) is false", code)
		}
	}
	for _, c := range numbering.Countries() {
		p, err := numbering.Get(c)
		if err != nil {
			t.Fatal(err)
		}
		for form := range p.EmergencyForms() {
			if DialCode(CleanNumber(form)) {
				t.Errorf("%s: the emergency form %q is taken for a dial code", c, form)
			}
		}
	}
	// Numbers that end with a send key or carry tones after a comma,
	// which the engine reads once a dialled number ends at # or a comma
	// (P150): emergency forms among them, and an ordinary number with a
	// conference PIN.
	for _, n := range []string{"+493023125000", "03023125000", "#31#03023125000", "*31#+493023125000", "201",
		"112#", "110#", "0112#", "00112#", "+49112#", "#31#112#", "*31#112#", "#31#+49112#", "112,#", "112,*1",
		"03023125100,,1234#", "+493023125100,1#", "03023125100,,*5"} {
		if DialCode(n) {
			t.Errorf("DialCode(%q) is true", n)
		}
	}
}
