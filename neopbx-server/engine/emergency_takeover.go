package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// recheckTimer is the timer of a dial whose ringing leg a takeover kept
// without being able to read its channel: OutboundDial asks again.
const recheckTimer = "recheck"

// recheckEvery is how often that dial asks.
const recheckEvery = 3 * time.Second

// resumeEmergencyDial takes over an emergency call that was dialling its
// lines when the engine started (#2358): the dial goes on where it was,
// so a failure of the ringing hop, the line's other server and the next
// lines go as without the restart. It reports false for an emergency call
// that rang something else (a phone the emergency service was handed on
// to): that one keeps the plain ringing takeover (adoptedRing).
//
// The route is built again from the routing, as Decide built it
// (emergencyDecision), for whom it was built (the caller, or who
// transferred the call to the number), and the lines the call already
// reached are left out:
//
//   - a snapshot with the dial's place (adoptDial) leaves out every line it
//     names, and keeps the ringing line's other server when there is one
//     to try;
//   - an older snapshot, or emergency channels paired without one, leaves
//     out the lines up to the ringing leg's line in the route built again
//     (a line that moved before it while the engine was down is taken for
//     tried, one that moved after it is tried again), or that line alone
//     when the route no longer has it, or none when no line is known.
//
// Before anything is dialled, every live line channel of the call that
// Asterisk has is taken over, also one the snapshot does not name (a
// snapshot written before the last hop's leg reached it): a hop that
// still rings is never dialled again, and a leg the engine did not start
// itself is never left to the orphan clean-up. A leg Asterisk could not
// tell about is kept and asked about again. Only when no line leg is
// left does the next hop go out at once.
//
// The ringing hop keeps the rest of its ring time; a hop the snapshot did
// not name gets the whole ring time from now, and a snapshot without the
// place sets none, as before. The call ends only when no hop is left.
func (e *Engine) resumeEmergencyDial(c *Call, s adoptSnapshot, legs []*Leg, app asterisk.Application) bool {
	// The hop's line and number as the snapshot has them: the first leg
	// after the caller (the snapshot names the caller first, also an
	// emergency service a transfer left as the caller) that rings
	var hopLeg *adoptLeg
	for i := 1; i < len(s.Legs); i++ {
		if s.Legs[i].Role == RoleCallee && s.Legs[i].State != LegUp {
			hopLeg = &s.Legs[i]
			break
		}
	}
	if s.Dial == nil && (hopLeg == nil || hopLeg.Trunk == "") {
		// Not dialling its lines: the call rang a phone or a group (the
		// emergency service handed on to someone), as before
		return false
	}
	c.state = CallRinging
	var ringing *Leg
	for _, l := range legs[1:] {
		if l.Role == RoleCallee && l.Trunk != "" && ringing == nil {
			ringing = l
		}
	}
	line, number := "", ""
	if hopLeg != nil {
		line, number = hopLeg.Trunk, hopLeg.E164
		if number == "" {
			number = hopLeg.Number
		}
	}
	if s.Dial != nil && s.Dial.Number != "" {
		number = s.Dial.Number
	}
	if number == "" {
		number = c.rec.To.Number
	}
	var order []string
	other, second := "", false
	if s.Dial != nil {
		order = slices.Clone(s.Dial.Reached)
		other, second = s.Dial.Other, s.Dial.Second
	}

	// A live line channel of the call the snapshot does not name: the
	// hop that rang when the engine stopped
	fresh := false
	if found := e.liveLineLeg(c, app); found != nil {
		if ringing != nil {
			c.Logger().Warn("an emergency call has two live line legs at the start; keeping both, the dial follows the later one", "call", c.ID)
		}
		sameLine := found.Trunk == line
		ringing, fresh = found, true
		secondNow := e.legOnSecond(found)
		if !sameLine {
			line = found.Trunk
			order = append(order, line)
			// A new line's first hop: its other server is still to try
			other = "second"
			if secondNow {
				other = "first"
			}
		} else if secondNow != second {
			// The line's other server: both are tried now
			other = ""
		}
		second = secondNow
	} else if ringing != nil && s.Dial == nil {
		// An older snapshot or paired channels: which server rang is in
		// the channel's endpoint
		second = e.legOnSecond(ringing)
		other = "second"
		if second {
			other = "first"
		}
	}

	choices, number, built := e.emergencyChoicesAgain(c, s.Dial, number)
	reached := map[string]bool{}
	switch {
	case s.Dial != nil:
		for _, id := range order {
			reached[id] = true
		}
	case line != "" && slices.ContainsFunc(choices, func(ch TrunkChoice) bool { return ch.TrunkID == line }):
		order = nil
		for _, ch := range choices {
			reached[ch.TrunkID] = true
			order = append(order, ch.TrunkID)
			if ch.TrunkID == line {
				break
			}
		}
	case line != "":
		order = []string{line}
	}
	if line != "" {
		reached[line] = true
	}
	var rest []TrunkChoice
	for _, ch := range choices {
		if !reached[ch.TrunkID] {
			rest = append(rest, ch)
		}
	}
	o := newEmergencyDial(Decision{Kind: DecideEmergency, Number: number, Trunks: rest}, built.ext, built.dev)
	o.reached = order
	// The ringing hop's choice, and its line's other server still to try
	var hop TrunkChoice
	inRoute := false
	for _, ch := range choices {
		if ch.TrunkID == line {
			hop, inRoute = ch, true
		}
	}
	if !inRoute && line != "" {
		// A line removed while the engine was down: only its place counts,
		// it is never dialled
		hop = TrunkChoice{TrunkID: line, Number: number, E164: number, Emergency: true}
	}
	hop.Second = second
	// The line's other server: the first is always there; a second only
	// while the line still has one
	if inRoute && (other == "first" || other == "second" && e.hasSecond(line)) {
		next := hop
		next.Second = other == "second"
		if next.Second != hop.Second {
			o.second = &next
		}
	}
	o.choice = hop
	c.app = o
	c.Logger().Info("took over an emergency call that rang at the start", "line", line, "second_server", second,
		"lines_left", len(rest), "other_server", o.second != nil, "leg", ringing != nil, "leg_not_in_snapshot", fresh)

	if ringing == nil {
		// No line leg is left: the next hop now, the caller still ringing
		if !c.bridgeMOH {
			caller := c.caller.Channel
			c.Do("ring caller", func(ctx context.Context, p asterisk.Port) error { return p.Ring(ctx, caller) })
		}
		o.tryNext(c)
		return true
	}
	o.leg = ringing
	if ringing.unread {
		c.After(recheckTimer, recheckEvery)
	} else if ringing.State == LegUp {
		c.Connect(ringing)
		return true
	}
	switch {
	case fresh:
		o.ends = e.now().Add(e.cfg.OutboundRingTimeout)
		c.After("outbound", e.cfg.OutboundRingTimeout)
	case s.Dial != nil && !s.Dial.Ends.IsZero():
		o.ends = s.Dial.Ends
		c.After("outbound", max(0, s.Dial.Ends.Sub(e.now())))
	}
	return true
}

// liveLineLeg finds a live line channel of the call in Asterisk that no
// call has yet, from the emergency marks, and takes it over as the call's
// leg; nil when there is none.
func (e *Engine) liveLineLeg(c *Call, app asterisk.Application) *Leg {
	for _, id := range app.Channels {
		if !e.unknownChannel(id) {
			continue
		}
		call, role, ok := e.emergencyMarkOf(id)
		if !ok || call != c.ID || role != RoleCallee {
			continue
		}
		ctx, cancel := e.command()
		ch, err := e.port.Channel(ctx, id)
		cancel()
		if err != nil {
			continue
		}
		trunk := trunkOfEndpoint(ch.Endpoint())
		if trunk == "" {
			continue
		}
		sl := adoptLeg{Channel: string(id), Role: RoleCallee, Index: len(c.legs), Trunk: trunk, State: LegRinging,
			Started: e.now(), Emergency: true, OnTrunk: true}
		l, why := e.adoptLegOf(sl, adoptRinging)
		if why != "" {
			continue
		}
		l.call = c
		c.legs = append(c.legs, l)
		e.legs[l.Channel] = l
		c.syncLeg(l)
		l.busyChanged()
		return l
	}
	return nil
}

// trunkOfEndpoint is the line of a channel's endpoint ("PJSIP/trk-5",
// "PJSIP/trk-5-2", "PJSIP/112@trk-5"); "" for none.
func trunkOfEndpoint(ep string) string {
	ep = strings.TrimPrefix(ep, "PJSIP/")
	if _, trunk, ok := strings.Cut(ep, "@"+TrunkEndpointPrefix); ok {
		return strings.TrimSuffix(trunk, SecondServerSuffix)
	}
	if strings.HasPrefix(ep, TrunkEndpointPrefix) {
		return strings.TrimSuffix(strings.TrimPrefix(ep, TrunkEndpointPrefix), SecondServerSuffix)
	}
	return ""
}

// legOnSecond reports whether a line leg rings at its line's second
// server, from its channel's endpoint.
func (e *Engine) legOnSecond(l *Leg) bool {
	ctx, cancel := e.command()
	ch, err := e.port.Channel(ctx, l.Channel)
	cancel()
	return err == nil && strings.HasSuffix(strings.TrimPrefix(ch.Endpoint(), "PJSIP/"), SecondServerSuffix)
}

// builtFor is whom an emergency route was built for.
type builtFor struct {
	ext Extension
	dev Device
}

// emergencyChoicesAgain builds the emergency route again, as Decide did:
// for the extension and device the dial's place names (who dialled, or
// who transferred the call to the number), else the call's caller, and
// the emergency number. Without the number (channels paired without a
// snapshot) it reads again what the caller dialled, as at the start. A
// device that is gone leaves the extension; an extension that is gone
// takes the route of calls without a department of their own.
func (e *Engine) emergencyChoicesAgain(c *Call, place *adoptDial, number string) ([]TrunkChoice, string, builtFor) {
	ctx, cancel := e.command()
	defer cancel()
	var b builtFor
	routing, err := e.routing(ctx)
	if err != nil || routing == nil {
		c.Logger().Error("no routing to go on with an emergency call after the start", "err", err)
		return nil, number, b
	}
	extID, devID := c.rec.From.ExtensionID, c.rec.From.DeviceID
	if place != nil && (place.Extension != "" || place.Device != "") {
		extID, devID = place.Extension, place.Device
	}
	if extID != "" {
		b.ext, _ = c.Directory().Extension(ctx, extID)
	}
	if devID != "" {
		if dev, err := c.Directory().DeviceByResource(ctx, EndpointPrefix+devID); err == nil {
			b.dev = dev
			if b.ext.ID == "" {
				b.ext, _ = c.Directory().Extension(ctx, dev.ExtensionID)
			}
		}
	}
	if number == "" {
		if ch, err := e.port.Channel(ctx, c.caller.Channel); err == nil {
			if d, err := Decide(ctx, c.Directory(), routing, b.ext, b.dev, ch.Dialplan.Extension, false); err == nil && d.Kind == DecideEmergency {
				return d.Trunks, d.Number, b
			}
		}
		c.Logger().Error("an emergency call taken over at the start has no number to go on with")
		return nil, number, b
	}
	return emergencyDecision(routing, b.ext, b.dev, Decision{}, number).Trunks, number, b
}

// recheck asks Asterisk again about a ringing leg a takeover could not
// read: gone, the dial goes on; still there, its events follow; no
// answer, ask again later.
func (o *OutboundDial) recheck(c *Call) {
	l := o.leg
	if l == nil || !l.unread || l.Gone {
		return
	}
	ctx, cancel := c.e.command()
	ch, err := c.e.port.Channel(ctx, l.Channel)
	cancel()
	switch {
	case errors.Is(err, asterisk.ErrNotFound):
		l.unread = false
		l.Result = LegUnavailable
		l.gone(c.e.now())
		l.Destroyed = true
		c.syncLeg(l)
		c.Logger().Info("the ringing line of an emergency call taken over at the start is gone", "line", l.Trunk)
		o.leg = nil
		c.e.noteTrunkFailure(l.Trunk, "gone_at_start")
		o.tryNext(c)
	case err != nil:
		c.After(recheckTimer, recheckEvery)
	default:
		l.unread = false
		if ch.State == asterisk.StateUp && l.State != LegUp {
			l.State, l.AnsweredAt = LegUp, c.e.now()
			c.syncLeg(l)
			c.Connect(l)
		}
	}
}
