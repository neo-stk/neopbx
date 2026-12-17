package forwarding

import (
	"testing"
	"time"
)

// Ring groups leave out a member in do not disturb, or whose status has
// "ignore ring group calls" on, and ring them again once that status ends
// (#314).
func TestRingGroupsLeaveOutMembersWhoseStatusRefusesThem(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	src := NewMemorySource()
	g := GroupAvailability{Source: src, Now: func() time.Time { return now }}
	takes := func(ext string, want bool) {
		t.Helper()
		if got := g.TakesGroupCalls(ext); got != want {
			t.Fatalf("%s takes ring group calls: %v, want %v", ext, got, want)
		}
	}
	takes("201", true) // nothing saved: available

	src.SetStatus("202", DND)
	takes("202", false)

	away := DefaultProfile(Away)
	away.IgnoreRingGroupCalls = true
	src.Set(State{ExtensionID: "203", Status: Away, Profiles: map[Status]Profile{Away: away}})
	takes("203", false)
	// Away until 8:00, now back to available: rings again
	src.Set(State{ExtensionID: "203", Status: Away, Until: now.Add(-time.Hour), RevertTo: Available,
		Profiles: map[Status]Profile{Away: away}})
	takes("203", true)

	// Away without the setting still takes them
	src.SetStatus("204", Away)
	takes("204", true)
}
