package overview

import "testing"

// Recent activity names a thing and never shows a reason's code (#2682).
func TestActivitySummaryNamesTheThingNotTheReason(t *testing.T) {
	for _, tc := range []struct {
		details map[string]any
		want    string
	}{
		{map[string]any{"name": "Yealink T54W", "mac": "80:5e:c0:00:00:01", "reason": "endpoint_changed"}, "Yealink T54W"},
		{map[string]any{"mac": "80:5e:c0:00:00:01", "reason": "endpoint_changed"}, "80:5e:c0:00:00:01"},
		{map[string]any{"reason": "extension_moved"}, ""},
	} {
		if got := activitySummary(tc.details); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.details, got, tc.want)
		}
	}
}
