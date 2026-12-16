package parking

import "testing"

// One company: every extension reaches every slot. Several companies: only
// the slots of the extension's own department (#932).
func TestAnExtensionReachesItsCompanysSlots(t *testing.T) {
	for _, tc := range []struct {
		multi     bool
		ext, slot string
		want      bool
	}{
		{false, "1", "1", true},
		{false, "1", "2", true},
		{true, "1", "1", true},
		{true, "1", "2", false},
	} {
		if got := Reaches(tc.multi, tc.ext, tc.slot); got != tc.want {
			t.Errorf("multi %v, extension of %s, slot of %s: %v, want %v", tc.multi, tc.ext, tc.slot, got, tc.want)
		}
	}
}
