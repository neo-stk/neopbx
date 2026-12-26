package engine

import "testing"

// A leg to a line is the line's whichever of its endpoints it took: the first
// or second server's, or the one of a call that shows its caller (#3188).
func TestTrunkOfEndpoint(t *testing.T) {
	for ep, want := range map[string]string{
		"PJSIP/trk-5": "5", "PJSIP/trk-5-2": "5", "PJSIP/112@trk-5": "5", "PJSIP/+4940@trk-2-2": "2", "PJSIP/trk-2": "2",
		"PJSIP/fwd-5": "5", "PJSIP/+4940@fwd-5": "5", "PJSIP/+4940@fwd-5-2": "5", "PJSIP/trk-b3": "b3",
		"PJSIP/dev-5": "", "Local/5": "",
	} {
		if got := trunkOfEndpoint(ep); got != want {
			t.Errorf("%s is on line %q, want %q", ep, got, want)
		}
	}
}
