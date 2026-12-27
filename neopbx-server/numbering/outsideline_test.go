package numbering

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// outsideLineFile lists every emergency form that also reads as an
// outside-line 0 followed by a number of the plan's country of a length the
// plan allows ("0049112" is 0 + "049112", +49 49112). The emergency reading
// wins (P138a's rule for two readings): such a form stays an emergency
// call, and that number cannot be dialled after an outside-line 0 in this
// form (it can in any other). #1286 found none of them assigned: for
// France, Arcep's MAJNUM list of 4 December 2026 has no block under 0330;
// for Italy, AGCOM's Allegato A to 8/15/CIR, art. 7 (3), gives geographic
// numbers 10 or 11 digits. #1858 found none for Ireland: ComReg 15/136R3,
// Appendix 9, has no area code that begins with 03. A form that is new on this list needs the same
// check against its regulator's list before it goes in.
const outsideLineFile = "testdata/emergency_outside_line.json"

// outsideLineReadings is the list as the plans make it today: country to
// form to the number it would also be.
func outsideLineReadings(t *testing.T) map[string]map[string]string {
	t.Helper()
	all := map[string]map[string]string{}
	for _, c := range Countries() {
		p := plan(t, c)
		for f := range p.EmergencyForms() {
			key, _ := EmergencyKey(f)
			if rest, ok := p.StripAnonymous(key); ok {
				key = rest
			}
			for _, pre := range []string{"#31#", "*31#"} {
				key = strings.TrimPrefix(key, pre)
			}
			rest, ok := strings.CutPrefix(key, "0")
			if !ok {
				continue
			}
			e, err := p.Dialled(rest, "")
			if err != nil || !p.Domestic(e) {
				continue
			}
			if n := len(e) - 1 - len(p.CountryCode); n < p.NationalMin || n > p.NationalMax {
				continue
			}
			if all[c] == nil {
				all[c] = map[string]string{}
			}
			all[c][key] = e
		}
	}
	return all
}

// Every emergency form that also reads as an outside-line 0 and a number
// is on the reviewed list, and the list has nothing else.
// NEOPBX_UPDATE_FORMS=1 writes it anew, for a review of what changed.
func TestEmergencyFormsAfterAnOutsideLineZeroAreReviewed(t *testing.T) {
	b, err := json.MarshalIndent(outsideLineReadings(t), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	if os.Getenv("NEOPBX_UPDATE_FORMS") == "1" {
		if err := os.WriteFile(outsideLineFile, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	have, err := os.ReadFile(outsideLineFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, b) {
		t.Fatalf("%s is not what the plans make; review each new form (see the comment above) and run NEOPBX_UPDATE_FORMS=1 go test ./numbering:\n%s", outsideLineFile, b)
	}
}

func TestEmergencyNumbersOfEveryCountryAreRead(t *testing.T) {
	for _, n := range []string{"112", "110", "911", "999", "0112", "+49112", "0049112", "112#", "#31#112"} {
		if !EmergencyAnywhere(n) {
			t.Errorf("%q is no emergency number", n)
		}
	}
	for _, n := range []string{"", "203", "1120", "49112", "+493023125112", "030112"} {
		if EmergencyAnywhere(n) {
			t.Errorf("%q is an emergency number", n)
		}
	}
}
