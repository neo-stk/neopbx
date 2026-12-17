package forwarding

import (
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// QueueMobile answers a queue whether its offer to an agent rings the
// agent's mobile number too (#313): only while the agent's current status
// rings the mobile ("Ring my mobile", not do not disturb) and a mobile
// number is set. The decision dials it as "my mobile" does, over the
// agent's outbound route with its rights. The agent's forward rules are
// never followed: a queue keeps its caller.
func QueueMobile(src Source) func(c *engine.Call, extensionID string) (engine.Decision, bool) {
	return func(c *engine.Call, extensionID string) (engine.Decision, bool) {
		if src == nil {
			return engine.Decision{}, false
		}
		ctx, cancel := lookupContext()
		defer cancel()
		st, err := src.State(ctx, extensionID)
		if err != nil {
			return engine.Decision{}, false
		}
		now := c.Now()
		if st.Current(now) == DND || !st.Now(now).RingMobile || st.MobileNumber == "" {
			return engine.Decision{}, false
		}
		ext, err := c.Directory().Extension(ctx, extensionID)
		if err != nil {
			return engine.Decision{}, false
		}
		d, why := decideOutside(c, ext, st.MobileNumber)
		if why != "" {
			c.Logger().Info("the queue does not ring the agent's mobile", "extension", extensionID, "reason", why)
			return engine.Decision{}, false
		}
		for i := range d.Trunks {
			d.Trunks[i].MobileOf = ext
		}
		return d, true
	}
}
