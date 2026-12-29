package routeutil

import "testing"

// Without an answer of the directory the server's built-in emergency numbers
// pass, and nothing else.
func TestAnEmergencyNumberIsKnownWithoutTheDirectory(t *testing.T) {
	for number, want := range map[string]bool{"112": true, "911": true, "202": false, "03023125100": false, "": false} {
		if got := emergency(t.Context(), nil, "1", "1", number); got != want {
			t.Errorf("%q: %v, want %v", number, got, want)
		}
	}
}
