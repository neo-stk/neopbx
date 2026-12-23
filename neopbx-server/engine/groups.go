package engine

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// Helpers for applications that ring or page many devices of many users
// at once: ring groups, paging groups and intercom (package ringgroups).
// They run in the engine's loop like every other method of Call.

// DeviceInCall reports whether a device takes part in another call that
// goes on: it called and has not hung up, or it answered a call. A
// device that only rings for another call is not in a call.
func (c *Call) DeviceInCall(deviceID string) bool {
	if deviceID == "" {
		return false
	}
	for _, other := range c.e.calls {
		if other == c || other.ended {
			continue
		}
		for _, l := range other.legs {
			if l.Gone || l.Device.ID != deviceID {
				continue
			}
			if l.Role == RoleCaller || l.State == LegUp {
				return true
			}
		}
	}
	return false
}

// ExtensionInEmergencyCall reports whether one of the extension's devices
// takes part in an emergency call that goes on, or its person does with an
// extension they had when it began (#2838). Paging and intercom never
// reach such an extension, whatever their settings say, nor does any
// other call (package forwarding).
func (c *Call) ExtensionInEmergencyCall(extensionID string) bool {
	if extensionID == "" {
		return false
	}
	var who Person
	asked := false
	for _, other := range c.e.calls {
		if other == c || other.ended || !other.rec.Emergency {
			continue
		}
		if !asked {
			asked = true
			ctx, cancel := c.e.command()
			if x, err := c.Directory().Extension(ctx, extensionID); err == nil {
				who = x.Person
			}
			cancel()
		}
		for _, l := range other.legs {
			if !l.Gone && (l.Device.ExtensionID == extensionID || who.Had(l.Device.ExtensionID, l.began())) {
				return true
			}
		}
	}
	return false
}

// Join answers the caller if needed and adds a leg to the call's mixing
// bridge, which it makes on first use. A listen-only leg hears the bridge
// but its own audio stays out of it, as a paged phone's microphone does.
// Unlike Connect, the application stays in charge and the bridge may hold
// any number of legs. The bridge Join makes sends its audio through
// Asterisk's core: in a native bridge of two, Asterisk would pass a
// listen-only leg's audio on (#142). The legs' tones reach the engine and
// nobody in the bridge: a paged door station opens on none (#1197).
func (c *Call) Join(leg *Leg, listenOnly bool) error {
	if err := c.Answer(); err != nil {
		return err
	}
	if err := c.ensureBridgeWith(true); err != nil {
		return err
	}
	id, quiet := leg.Channel, c.seatedQuietly(c.bridge)
	return c.Do("add to bridge", func(ctx context.Context, p asterisk.Port) error {
		return p.AddToBridge(ctx, c.bridge, id, asterisk.BridgeOptions{Mute: listenOnly, AbsorbDTMF: true, KeepNames: quiet})
	})
}

// MarkAnswered records that leg answered the call, when nobody did
// before: the answer time, who answered, the state talking, the live event
// call.answered and a journal segment of the kind given ("talk", or
// "page" for a page). Connect does the same for a call of two.
func (c *Call) MarkAnswered(leg *Leg, segment string) {
	if c.ended || !c.rec.AnsweredAt.IsZero() {
		return
	}
	if leg.Result == "" {
		leg.Result = LegAnswered
		c.syncLeg(leg)
	}
	c.closeSegment("answered")
	c.rec.AnsweredAt = c.e.now()
	c.rec.AnsweredBy = &Party{ExtensionID: leg.Device.ExtensionID, DeviceID: leg.Device.ID}
	if leg.Device.ExtensionID != "" {
		ctx, cancel := c.e.command()
		u, err := c.Directory().Extension(ctx, leg.Device.ExtensionID)
		cancel()
		if err == nil {
			c.rec.AnsweredBy.Extension = u.Number
			c.rec.AnsweredBy.Name = u.Name
		}
	}
	c.state = CallTalking
	c.openSegment(segment, leg.Device.ExtensionID, leg.Device.ID)
	c.dirty = true
	c.publish(LiveCallAnswered)
}

// PublishChanged tells the sink the call's state now (LiveCallChanged), for
// an application that rings devices without the call ringing: a queue
// offering its caller to an agent.
func (c *Call) PublishChanged() { c.publish(LiveCallChanged) }

// AppendSegment adds a finished stretch to the journal record, such as
// one member of a ring group that rang and did not answer. It leaves the
// open segment alone.
func (c *Call) AppendSegment(s Segment) {
	c.rec.Segments = append(c.rec.Segments, s)
	c.dirty = true
}

// NameCallee gives the called side of the record a name when it has
// none, such as the name of the ring group a number belongs to.
func (c *Call) NameCallee(name string) {
	if c.rec.To.Name == "" && name != "" {
		c.rec.To.Name = name
		c.dirty = true
	}
}

// From returns the calling side of the record: the extension and device
// for a call from a device, the number for a call from outside.
func (c *Call) From() Party { return c.rec.From }

// EndRinging closes the open journal segment with a result and leaves
// the ringing state, so the application the call enters next opens its
// own segments: a ring group hands an unanswered call to its no-answer
// destination this way.
func (c *Call) EndRinging(result string) {
	c.closeSegment(result)
	if c.state == CallRinging {
		c.state = CallRouting
	}
}
