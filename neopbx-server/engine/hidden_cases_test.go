package engine

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/engine/hiddencases"
)

// The engine reads each case as the line entry of the dial plan does
// (TestTheLineEntryHidesTheCallersTheEngineHides, on the farm).
func TestTheEngineReadsWhoHidesTheirNumber(t *testing.T) {
	for _, tc := range hiddencases.All {
		h := tc.Headers
		if got := privacyHides(h["Privacy"]) || fromHides(h["From"]) || remotePartyHides(h["Remote-Party-ID"]); got != tc.Hidden {
			t.Errorf("%s: hidden %v, want %v", tc.What, got, tc.Hidden)
		}
	}
}
