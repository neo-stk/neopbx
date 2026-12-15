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
