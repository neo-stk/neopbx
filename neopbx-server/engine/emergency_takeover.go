package engine

import (
	"context"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// resumeEmergencyDial takes over an emergency call that rang at a line
// when the engine started (#2358): the dial goes on where it was, so a
// failure of the ringing hop, the line's other server and the next lines
// go as without the restart. The route is built again from the routing,
// as Decide built it (emergencyDecision), and the lines the call already
// reached are left out:
//
//   - a snapshot with the dial's place (adoptDial) leaves out every line it
//     names, and keeps the ringing line's other server when the line still
//     has one;
//   - an older snapshot, or emergency channels paired without one, leaves
//     out the lines up to the ringing leg's line in the route built again,
//     or that line alone when the route no longer has it, or none when no
//     line is known;
//   - a ringing leg that left during the restart is followed at once by the
//     next hop.
//
// The ringing hop keeps the rest of its time; a call that has none left in
// its snapshot (an older one) has no time limit, as before. Ending the
// call is left to the dial: it ends only when no hop is left.
func (e *Engine) resumeEmergencyDial(c *Call, s adoptSnapshot, legs []*Leg) {
	c.state = CallRinging
	var ringing *Leg
	for _, l := range legs[1:] {
		if l.Role == RoleCallee && ringing == nil {
			ringing = l
		}
	}
	// The hop's line and number, from the snapshot even when the leg left
	line, number := "", ""
	for _, sl := range s.Legs {
		if sl.Role == RoleCallee {
			line, number = sl.Trunk, sl.E164
			if number == "" {
				number = sl.Number
			}
			break
		}
	}
	if number == "" {
		number = c.rec.To.Number
	}

	choices, number := e.emergencyChoicesAgain(c, number)
	reached := map[string]bool{}
	other := ""
	second := false
	switch {
	case s.Dial != nil:
		for _, id := range s.Dial.Reached {
			reached[id] = true
		}
		other, second = s.Dial.Other, s.Dial.Second
	case line != "" && slices.ContainsFunc(choices, func(ch TrunkChoice) bool { return ch.TrunkID == line }):
		for _, ch := range choices {
			reached[ch.TrunkID] = true
			if ch.TrunkID == line {
				break
			}
		}
		// Not known which server rang: the line's second still comes
		// after it when the line has one
		other = "second"
	case line != "":
		reached[line] = true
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
	d := Decision{Kind: DecideEmergency, Number: number, Trunks: rest}
	o := newOutboundDial(d, true)
	o.reached = s.reachedOrder(line)
	// The ringing hop's choice, and its line's other server still to try
	var hop TrunkChoice
	for _, ch := range choices {
		if ch.TrunkID == line {
			hop = ch
		}
	}
	if hop.TrunkID == "" && line != "" {
		hop = TrunkChoice{TrunkID: line, Number: number, E164: number, Emergency: true}
	}
	hop.Second = second
	if line != "" && other != "" && e.lineHasSecond(line) {
		next := hop
		next.Second = other == "second"
		if next.Second != hop.Second {
			o.second = &next
		}
	}
	o.choice = hop
	c.app = o
	c.Logger().Info("took over an emergency call that rang at the start", "line", line, "second_server", second,
		"lines_left", len(rest), "other_server", o.second != nil, "leg", ringing != nil)

	if ringing == nil {
		// The ringing line left during the restart: the next hop now, with
		// the caller still hearing the ringing
		caller := c.caller.Channel
		c.Do("ring caller", func(ctx context.Context, p asterisk.Port) error { return p.Ring(ctx, caller) })
		o.tryNext(c)
		return
	}
	o.leg = ringing
	if ringing.State == LegUp {
		c.Connect(ringing)
		return
	}
	if s.Dial != nil && !s.Dial.Ends.IsZero() {
		o.ends = s.Dial.Ends
		c.After("outbound", max(0, s.Dial.Ends.Sub(e.now())))
	}
}

// emergencyChoicesAgain builds the emergency route of the call's caller
// again, as Decide did: from the caller's extension and device and the
// emergency number. Without the number (channels paired without a
// snapshot) it reads again what the caller dialled, as at the start. A
// caller the directory no longer knows takes the route of calls without
// a department of their own. It returns the route and the number.
func (e *Engine) emergencyChoicesAgain(c *Call, number string) ([]TrunkChoice, string) {
	ctx, cancel := e.command()
	defer cancel()
	routing, err := e.routing(ctx)
	if err != nil || routing == nil {
		c.Logger().Error("no routing to go on with an emergency call after the start", "err", err)
		return nil, number
	}
	var u Extension
	var dev Device
	if id := c.rec.From.ExtensionID; id != "" {
		u, _ = c.Directory().Extension(ctx, id)
	}
	if id := c.rec.From.DeviceID; id != "" {
		if dev, err = c.Directory().DeviceByResource(ctx, EndpointPrefix+id); err == nil && u.ID == "" {
			u, _ = c.Directory().Extension(ctx, dev.ExtensionID)
		}
	}
	if number == "" {
		if ch, err := e.port.Channel(ctx, c.caller.Channel); err == nil {
			if d, err := Decide(ctx, c.Directory(), routing, u, dev, ch.Dialplan.Extension, false); err == nil && d.Kind == DecideEmergency {
				return d.Trunks, d.Number
			}
		}
		c.Logger().Error("an emergency call taken over at the start has no number to go on with")
		return nil, number
	}
	return emergencyDecision(routing, u, dev, Decision{}, number).Trunks, number
}

// lineHasSecond reports whether a line has a second server now.
func (e *Engine) lineHasSecond(trunkID string) bool { return e.hasSecond(trunkID) }

// reachedOrder is the lines the snapshot's dial reached, or the ringing
// line alone for a snapshot without the place.
func (s adoptSnapshot) reachedOrder(line string) []string {
	if s.Dial != nil {
		return slices.Clone(s.Dial.Reached)
	}
	if line == "" {
		return nil
	}
	return []string{line}
}
