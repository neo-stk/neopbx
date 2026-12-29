package engine

import (
	"context"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// This file holds what features outside the engine package need to
// forward calls (package forwarding: statuses and forwarding rules): call
// values, the forward count with loop protection, the busy check of an
// extension, and exported forms of the engine's own steps.

// MaxForwards is how often one call may be forwarded. A forward past it
// is refused, so forwards of forwards always end.
const MaxForwards = 5

// The segment kind of a forward and the results it can have besides the
// condition that forwarded the call.
const (
	SegmentForward = "forward"
	// ForwardLoop: the forward was refused because the call had been at
	// that destination before.
	ForwardLoop = "loop"
	// ForwardLimit: the forward was refused because the call had been
	// forwarded MaxForwards times.
	ForwardLimit = "limit"
)

// Value returns a value a feature keeps on the call under key, nil when
// there is none. Values live as long as the call.
func (c *Call) Value(key string) any { return c.values[key] }

// SetValue keeps a value on the call under key; nil removes it.
func (c *Call) SetValue(key string, v any) {
	if v == nil {
		delete(c.values, key)
		return
	}
	if c.values == nil {
		c.values = map[string]any{}
	}
	c.values[key] = v
	if key == ValueRecording || key == ValueRecordingAsked {
		// What the caller said about recording holds across a restart
		// from the moment they said it (#2016)
		c.SnapshotChanged()
	}
}

// Forward counts a forward of the call from one destination to another.
// It reports "" when the forward may go ahead, ForwardLoop when the call
// was at the target before (from counts as visited), ForwardLimit when
// the call was forwarded MaxForwards times already, and ForwardRefused
// when the target lies in another company than the call's or than the
// record that forwards it (MayReachVia).
func (c *Call) Forward(from, to Ref) string {
	why := c.countForward(from, to)
	c.Trace(TraceForward, to, why)
	return why
}

func (c *Call) countForward(from, to Ref) string {
	if c.visited == nil {
		c.visited = map[Ref]bool{}
	}
	if !from.IsZero() {
		c.visited[from] = true
	}
	switch {
	case c.visited[to]:
		return ForwardLoop
	case c.forwards >= MaxForwards:
		return ForwardLimit
	case !c.MayReachVia(from, to):
		// The call's own company and the forwarding record's (#1783)
		return ForwardRefused
	}
	c.visited[to] = true
	c.forwards++
	return ""
}

// Forwards returns how often the call was forwarded.
func (c *Call) Forwards() int { return c.forwards }

// ExtensionOnCall reports whether an extension is on another call: one
// of its devices placed a call that goes on, or answered one, or the person
// took one on their mobile.
func (c *Call) ExtensionOnCall(userID string) bool {
	if userID == "" {
		return false
	}
	for _, other := range c.e.order {
		if other == c || other.ended {
			continue
		}
		for _, l := range other.legs {
			if l.Gone {
				continue
			}
			if l.mobileOf.ID == userID && l.State == LegUp && l.Result == LegAnswered {
				// They took the call on their mobile. One that only rings
				// there, or a mailbox that answered it, is no call of theirs
				return true
			}
			if l.Device.ExtensionID != userID {
				continue
			}
			if l == other.caller && !other.precall || l.State == LegUp {
				return true
			}
		}
	}
	return false
}

// EndpointState asks Asterisk about a device's endpoint: known is false
// when Asterisk does not know it (such a device is not dialled), on is
// false when Asterisk reports it offline. See endpointState.
func (c *Call) EndpointState(dev Device) (known, on bool) { return endpointState(c, dev) }

// Dialable reports whether Dial would dial a device that EndpointState just
// found offline: it has a contact Asterisk has not checked yet, or its app is
// not back from the server's restart and the dial waits for it (kept.go).
func (c *Call) Dialable(dev Device) bool {
	return c.e.waitsForQualify(dev.Resource()) || !c.rec.Emergency && c.e.kept[dev.ID] != nil && c.e.refused(dev.Resource())
}

// DropLeg removes the newest leg when its dial failed at once, so a
// device that never rang stays out of the record.
func (c *Call) DropLeg(l *Leg) { c.dropLeg(l) }

// Routing returns the routing data; nil without a RoutingSource.
func (c *Call) Routing() (*Routing, error) {
	ctx, cancel := c.e.command()
	defer cancel()
	return c.e.routing(ctx)
}

// Destinations returns the engine's destination registry.
func (c *Call) Destinations() *Destinations { return c.e.dests }

// LineUnusable says why the call cannot use a line now (its call limit
// or its department's is reached, or the choice's server is not
// registered), "" when it can.
func (c *Call) LineUnusable(choice TrunkChoice) string {
	return c.e.trunkUnusableAt(c, choice.TrunkID, false, nil, choice.Second)
}

// Servers is the lines of a decision with the second server of each line that
// has one right after its first, as OutboundDial tries them (#213). Whoever
// dials a leg to an outside number with a loop of its own goes through it, so
// a line whose first server is down still takes the call. The lines it has
// done stay as they are. An emergency call has rules of its own.
func (c *Call) Servers(lines []TrunkChoice) []TrunkChoice {
	if c.rec.Emergency || !slices.ContainsFunc(lines, func(ch TrunkChoice) bool { return !ch.each }) {
		return lines
	}
	out := make([]TrunkChoice, 0, 2*len(lines))
	for _, ch := range lines {
		split := !ch.each && !ch.Second && ch.Skipped == "" && c.e.hasSecond(ch.TrunkID)
		ch.each = true
		out = append(out, ch)
		if split {
			ch.Second = true
			out = append(out, ch)
		}
	}
	return out
}

// RingCaller lets the caller hear ringing, unless they hear the music of
// a transfer or a parked call's return, which goes on instead.
func (c *Call) RingCaller() {
	if c.bridgeMOH {
		return
	}
	caller := c.caller.Channel
	// A caller who is up already (a call the API made, one a menu
	// answered) hears the tone inside the call: StopRingingCaller ends it.
	c.ringingTone = c.caller.State == LegUp
	c.Do("ring caller", func(ctx context.Context, p asterisk.Port) error { return p.Ring(ctx, caller) })
}

// StopRingingCaller ends the ringing tone RingCaller started inside the
// call. An application that rang this way calls it when it leaves:
// Asterisk would otherwise go on playing the tone over the talk (#2491).
func (c *Call) StopRingingCaller() {
	if !c.ringingTone {
		return
	}
	c.ringingTone = false
	if c.caller.Gone {
		return
	}
	caller := c.caller.Channel
	c.Do("stop ringing caller", func(ctx context.Context, p asterisk.Port) error { return p.StopRing(ctx, caller) })
}

// StartRinging marks the call as ringing an extension: it opens a ring
// segment for it (also when the call rang another extension before) and
// tells the sink which devices ring.
func (c *Call) StartRinging(userID string) {
	c.state = CallRinging
	c.openSegment("ring", userID, "")
	c.publish(LiveCallRinging)
}

// AddSegment adds a segment of its own to the call's record that starts
// and ends now, such as a forward. The open segment ends first, with
// result closing.
func (c *Call) AddSegment(kind, userID, closing, result string) {
	c.closeSegment(closing)
	c.openSegment(kind, userID, "")
	c.closeSegment(result)
}

// CloseSegment ends the open segment with a result.
func (c *Call) CloseSegment(result string) { c.closeSegment(result) }

// OutsideRefusal says why an outside call for u over the lines of d would not
// be placed now: a call limit of u, or no line of d that can take it; "" when it
// would. It counts nothing.
func (c *Call) OutsideRefusal(u Extension, d Decision) string {
	if why := c.outsideRefusal(u, d.Number, nil); why != "" {
		return why
	}
	return c.noUsableTrunk(d, nil)
}

// NewForwardDial returns the application that places a forwarded call to
// an outside number: the trunks of the decision in order, with failover,
// as a dialled call would. It never makes an emergency call.
func NewForwardDial(d Decision) Application { return newOutboundDial(d, false) }

// Screen says whether u may call an outside number (E.164): "" when it
// may, else DecideBarred, DecideBlocked or DecideRefused.
func (r *Routing) Screen(e164 string, u Extension) DecisionKind { return r.screen(e164, u) }
