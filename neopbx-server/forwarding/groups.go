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

// PushOff answers the call engine and the browser pushes whether the
// extension's status leaves its apps without a push for incoming calls now
// (engine.Config.PushOff, EXT-14), whether the call comes to the person, a
// ring group or a queue. A state that cannot be read keeps the push.
func PushOff(src Source, now func() time.Time) func(extensionID string) bool {
	return func(extensionID string) bool {
		if src == nil {
			return false
		}
		ctx, cancel := lookupContext()
		defer cancel()
		st, err := src.State(ctx, extensionID)
		if err != nil {
			logging.Logf("forwarding", "WARN: status of extension %s, whose apps get a push: %v", extensionID, err)
			return false
		}
		return !st.Now(now()).Push
	}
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
