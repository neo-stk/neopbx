package calling

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// POST /api/calls (the command line's calls make) and a blind transfer
// take every emergency form of the plans as typed, also with a space or a
// no-break space between all its characters: the engine decides about it,
// not the length check (P84, #1325).
func TestEveryEmergencyFormFitsACallAndATransfer(t *testing.T) {
	for _, c := range numbering.Countries() {
		p, err := numbering.Get(c)
		if err != nil {
			t.Fatal(err)
		}
		for form := range p.EmergencyForms() {
			for _, sep := range []string{" ", "\u00a0"} {
				if spaced := strings.Join(strings.Split(form, ""), sep); !numberFits(spaced) {
					t.Errorf("%s: %q (%d bytes) does not fit", c, spaced, len(spaced))
				}
			}
		}
	}
	if numberFits(strings.Repeat("1", maxNumber+1)) {
		t.Error("a number longer than maxNumber fits")
	}
}
