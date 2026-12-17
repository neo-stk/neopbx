package forwarding

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// GroupAvailability answers ring groups whether a member takes ring group
// calls now (ringgroups.Availability, EXT-15): not in do not disturb, and
// not while their status has "ignore ring group calls" on (#314). It asks
// Source, which answers from memory, so it is quick enough for the
// engine's loop. A ring group never follows a member's forwarding.
type GroupAvailability struct {
	Source Source
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// TakesGroupCalls reports whether the extension takes ring group calls
// now. A state that cannot be read lets the member ring, as before.
func (g GroupAvailability) TakesGroupCalls(extensionID string) bool {
	if g.Source == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	st, err := g.Source.State(ctx, extensionID)
	if err != nil {
		logging.Logf("forwarding", "WARN: status of ring group member %s, which rings: %v", extensionID, err)
		return true
	}
	now := time.Now()
	if g.Now != nil {
		now = g.Now()
	}
	return st.Current(now) != DND && !st.IgnoresRingGroups(now)
}
