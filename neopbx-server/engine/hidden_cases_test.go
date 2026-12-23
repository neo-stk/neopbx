package engine

import (
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/engine/hiddencases"
)

// The engine reads each case as the line entry of the dial plan does
// (TestTheLineEntryHidesTheCallersTheEngineHides, on the farm).
func TestTheEngineReadsWhoHidesTheirNumber(t *testing.T) {
	for _, tc := range hiddencases.All {
		h := tc.Headers
		// Asterisk takes the caller's number from the identity headers first
		_, number, _ := strings.Cut(headerURI(h["P-Asserted-Identity"]+h["Remote-Party-ID"]), ":")
		number, _, _ = strings.Cut(number, "@")
		if got := numberHides(number) || privacyHides(h["Privacy"]) || fromHides(h["From"]) || remotePartyHides(h["Remote-Party-ID"]); got != tc.Hidden {
			t.Errorf("%s: hidden %v, want %v", tc.What, got, tc.Hidden)
		}
	}
}
