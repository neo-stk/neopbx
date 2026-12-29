package engine

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// recheckTimer is the timer of a dial whose ringing leg a takeover kept
// without being able to read its channel: OutboundDial asks again.
const recheckTimer = "recheck"

// recheckEvery is how often that dial asks.
const recheckEvery = 3 * time.Second

// resumeEmergencyDial takes over an emergency call that was dialling its
// lines when the engine started (#2358), by the rules of docs/engine.md
// ("An emergency call that rings at the start"). It reports false for any
// other emergency call, which keeps the plain ringing takeover
// (adoptedRing):
//
//  1. Only a call whose own emergency dial wrote the place resumes as a
//     dial; for one release also an older snapshot whose ringing callee
//     is a line leg to the emergency number. Channels paired without a
//     snapshot do not.
//  2. Its line legs are every live channel marked as its callee on a line
//     endpoint, named in the snapshot or not; one that cannot be read
//     counts as alive. A channel whose mark cannot be read, or that has
//     the mark and cannot be read itself, holds the next hop for the pair
//     wait at most, and is never hung up by the engine.
//  3. All are taken over. An answer on any of them connects the caller;
//     the others are ended as answered elsewhere only after that. A leg
//     that cannot be read is asked about again every recheckEvery.
//  4. A live leg rings for its own start plus the ring time: the place's
//     end for the hop it names, the channel's start for one it does not.
//     One still unread by then is kept for the pair wait at most.
//  5. The next hop goes out only when no line leg is alive: the first hop
//     of the route built again for the place's extension, device and
//     number whose line neither the place nor a live leg has reached, the
//     line's other server first when the place or a leg says it is still
//     to try. The place's hop counts as left when the former engine may
//     have gone on from it at its ring time without writing that (#3246).
//  6. The call ends only when no hop is left, or by the last hop's ring
//     time; a hop with another to go is left at its ring time, and the
//     hops left are dialled again once the route is through (#2264), and
//     before them those Asterisk refused, after a check (#3224): the
//     snapshot keeps them.
func (e *Engine) resumeEmergencyDial(c *Call, s adoptSnapshot, legs []*Leg, app asterisk.Application) bool {
	if !resumesAsDial(s) {
		return false
	}
	c.state = CallRinging
	if s.cut {
		// As in Call.lineCut: a recording of the talk ends with it
		c.closeSegment("left")
		c.stopBridgeMOH()
		c.ringingTone = c.caller.State == LegUp
		c.state = CallRouting
		c.takeCompanions(s, app)
		if c.notifyCompanions(); c.ended {
			return true
		}
	}
	// The snapshot's ringing hop: its line and number, also when its leg
	// left during the restart
	var snapHop *adoptLeg
	for i := 1; i < len(s.Legs); i++ {
		if sl := s.Legs[i]; sl.Role == RoleCallee && sl.State != LegUp && sl.Trunk != "" {
			snapHop = &s.Legs[i]
			break
		}
	}
	// Rule 2: the call's line legs
	var named []*Leg
	for _, l := range legs[1:] {
		if l.Role == RoleCallee && l.Trunk != "" && !l.Gone {
			named = append(named, l)
		}
	}
	unnamed, doubtful := e.unnamedLineLegs(c, app)
	var hop *Leg
	fresh := false
	if len(named) > 0 {
		hop = named[0]
	} else if len(unnamed) > 0 {
		hop, fresh = newestLeg(c.ID, unnamed), true
	}
	var others []*Leg
	for _, l := range append(named, unnamed...) {
		if l != hop {
			others = append(others, l)
		}
	}

	line, number := "", ""
	if snapHop != nil {
		line, number = snapHop.Trunk, snapHop.E164
		if number == "" {
			number = snapHop.Number
		}
	}
	if s.Dial != nil && s.Dial.Number != "" {
		number = s.Dial.Number
	}
	if number == "" && !c.helpLine {
		number = c.rec.To.Number
	}
	other, second := "", false
	if s.Dial != nil {
		other, second = s.Dial.Other, s.Dial.Second
	}
	// The hops the former engine went on from when a leg rings that the snapshot
	// does not name: the snapshot's own, also when only its try with the location
	// can have failed, and its line's other server
	var was []adoptHop
	if fresh && snapHop != nil {
		left := s.Dial == nil || leftFor(hop, s.Dial.Ends) || !snapHop.HangupAt.IsZero() ||
			// Or for saying nothing, in the short first round
			s.Dial.Pass == 0 && !snapHop.Started.IsZero() && hop.StartedAt.Sub(snapHop.Started) >= e.firstWord(line)
		if left || s.Dial.Location {
			was = append(was, adoptHop{Line: line, Second: second, NoLocation: true})
		}
		if left && s.Dial != nil && other != "" && e.hasSecond(line) {
			was = append(was, adoptHop{Line: line, Second: other == "second"})
		}
	}
	switch {
	case fresh:
		// A hop the snapshot does not name: a new line's first server, or
		// the same line's other one
		secondNow := e.legOnSecond(hop)
		if hop.Trunk != "" && hop.Trunk != line {
			line = hop.Trunk
			other = "second"
			if secondNow {
				other = "first"
			}
		} else if secondNow != second {
			other = ""
		}
		second = secondNow
	case hop != nil && s.Dial == nil:
		// An older snapshot: which server rang is in the channel
		second = e.legOnSecond(hop)
		other = "second"
		if second {
			other = "first"
		}
	case hop == nil && s.Dial == nil:
		other = "second"
	}

	choices, number, built := e.emergencyChoicesAgain(c, s.Dial, number)
	// Rule 5: the lines reached
	var order []string
	reached := map[string]bool{}
	reach := func(id string) {
		if id != "" && !reached[id] {
			reached[id] = true
			order = append(order, id)
		}
	}
	switch {
	case s.Dial != nil:
		for _, id := range s.Dial.Reached {
			reach(id)
		}
	case snapHop != nil && slices.ContainsFunc(choices, func(ch TrunkChoice) bool { return ch.TrunkID == snapHop.Trunk }):
		// An older snapshot: the lines up to its hop in the route built
		// again (one that moved before it while the engine was down counts
		// as tried, one that moved after it is tried again)
		for _, ch := range choices {
			reach(ch.TrunkID)
			if ch.TrunkID == snapHop.Trunk {
				break
			}
		}
	case snapHop != nil:
		reach(snapHop.Trunk)
	}
	for _, l := range append([]*Leg{hop}, others...) {
		if l != nil {
			reach(l.Trunk)
		}
	}
	reach(line)
	o := dialFrom(choices, number, built, s.Dial, order, func(ch TrunkChoice) bool { return hop != nil && ch.at(line, second) })
	if fresh {
		o.wentOn(hopsAgain(was, choices), line, second)
	}
	var choice TrunkChoice
	inRoute := false
	for _, ch := range choices {
		if ch.TrunkID == line {
			choice, inRoute = ch, true
		}
	}
	if !inRoute {
		// A line removed while the engine was down: only its place counts,
		// it is never dialled
		choice = TrunkChoice{TrunkID: line, Number: number, E164: number, Emergency: true}
	}
	choice.Second = second
	// The place says what its hop carried also when Asterisk cannot
	carried := s.Dial != nil && s.Dial.Location && !fresh
	switch {
	case hop != nil && (carried || e.legWithLocation(hop)):
		// Refused with its location, it goes out again without it
		choice.Location = locationSent
	case hop != nil:
		choice.noLocation = true
	case carried && inRoute && (snapHop == nil || snapHop.Ringing.IsZero()):
		// Its leg went while no engine ran and nothing rang: maybe for the
		// location
		plain := choice
		o.plain, o.ends = &plain, s.Dial.Ends
	case carried && inRoute:
		// It rang, and nobody saw whether it failed or was not answered: the
		// call comes back to it without the location after the other lines
		plain := choice
		plain.noLocation = true
		o.comesBack(plain)
	}
	o.choice, o.leg, o.others, o.learnedAt = choice, hop, others, e.now()
	if inRoute {
		o.otherServer(e, other)
	}
	if hop == nil && inRoute && s.Dial != nil && snapHop != nil && !carried && (!snapHop.HangupAt.IsZero() || snapHop.Ringing.IsZero()) && e.now().Before(s.Dial.Ends) {
		// It was left for saying nothing (dropSilent). Without the time of the hang-up it
		// may have been too: that can be out a moment before it is saved
		choice.silent = true
		o.owe(choice)
	} else if hop == nil && inRoute && s.Dial != nil && snapHop != nil {
		o.wentUnseen(c, choice, s.Dial.Ends)
	}
	// A talk nobody saved ended with its line, unless an old hang-up may have ended each
	// line the snapshot has: then the call goes on, as after a saved talk (lineCut)
	cut := s.cut || snapHop != nil && !slices.ContainsFunc(s.Legs[1:], func(l adoptLeg) bool { return !e.mayHaveCut(l.HangupAt) })
	o.talked = !cut && e.wasConnected(c.caller, s.Legs[0].State)
	if most := o.mostTime(c); s.cut || s.Dial == nil || s.Dial.TimeLeft == nil {
		o.until = e.now().Add(most) // new after a talk too
	} else {
		// A call that is taken over gets a line for a ring time at least
		left := time.Duration(*s.Dial.TimeLeft) * time.Second
		o.until = e.now().Add(max(min(left, most), o.emergencyRing(c)))
	}
	if s.cut {
		o.addressed = nil
	}
	c.app = o
	c.After(timeLeftTimer, timeLeftEvery)
	c.Logger().Info("took over an emergency call that rang at the start", "line", line, "second_server", second,
		"lines_left", len(o.d.Trunks), "other_server", o.second != nil, "line_legs", len(o.lineLegs()),
		"not_in_snapshot", len(unnamed), "doubtful", len(doubtful))

	// Rule 4: each live leg's ring time; the dial gives up, or moves on to
	// its next hop, at the latest
	ring := e.cfg.OutboundRingTimeout
	if r := o.lineRing(c); r > 0 {
		ring, o.limited = r, true
	}
	var ends time.Time
	unread := false
	for _, l := range o.lineLegs() {
		var end time.Time
		switch {
		case l == hop && !fresh && s.Dial != nil && !s.Dial.Ends.IsZero():
			end = s.Dial.Ends
		default:
			// A leg the snapshot does not name, or the hop of an older
			// snapshot: its own start, with the emergency ring time while
			// another hop is to go (#2264)
			if !l.StartedAt.IsZero() {
				end = l.StartedAt.Add(ring)
			}
		}
		if end.After(ends) {
			ends = end
		}
		unread = unread || l.unread
	}
	if !ends.IsZero() {
		o.ends = ends
		c.After("outbound", max(0, ends.Sub(e.now())))
	}
	if choice.Location != "" {
		c.After(hearTimer, locationSilence)
	} else if hop != nil && hop.State == LegNew && !hop.unread {
		// The former server may have stopped before Asterisk dialled it: it is left when
		// nothing came back, for the same line too when there is no other (#3216)
		o.noSign, o.undialled = true, hop
		c.After(hearTimer, max(0, hop.StartedAt.Add(e.firstWord(hop.Trunk)).Sub(e.now())))
	}
	if len(doubtful) > 0 {
		o.doubtful, o.holdUntil = doubtful, e.now().Add(emergencyPairWait)
	}
	if unread || len(doubtful) > 0 {
		c.After(recheckTimer, recheckEvery)
	}
	// Rule 3: an answer that came while no engine ran connects
	if l := c.answeredLeg(o.lineLegs()); l != nil {
		o.answer(c, l)
		return true
	}
	if s.unsaved && len(o.lineLegs()) > 0 {
		// Nobody knows whether the caller hears anything yet
		caller := c.caller.Channel
		c.Do("ring caller", func(ctx context.Context, p asterisk.Port) error { return p.Ring(ctx, caller) })
	}
	if len(o.lineLegs()) == 0 {
		// No line leg is left: the next hop, the caller still ringing
		if !c.bridgeMOH {
			caller := c.caller.Channel
			c.Do("ring caller", func(ctx context.Context, p asterisk.Port) error { return p.Ring(ctx, caller) })
		}
		o.tryNext(c)
	}
	return true
}

// dialFrom is the dial of an emergency call that goes on in its route as built now:
// reached are the lines it has been to, place what the snapshot says besides (nil for
// one from before), and rings says which hop has the call.
func dialFrom(choices []TrunkChoice, number string, built builtFor, place *adoptDial, reached []string, rings func(TrunkChoice) bool) *OutboundDial {
	rest := slices.DeleteFunc(slices.Clone(choices), func(ch TrunkChoice) bool { return slices.Contains(reached, ch.TrunkID) })
	o := newEmergencyDial(Decision{Kind: DecideEmergency, Number: number, Trunks: rest}, built.ext, built.dev)
	o.reached = reached
	if place == nil {
		return o
	}
	// The hops left at the ring time to go back to (#2264); a snapshot from before
	// has none
	refused := func(h adoptHop) bool { return h.Refused && !h.Waited }
	o.left = hopsAgain(slices.DeleteFunc(slices.Clone(place.Left), func(h adoptHop) bool { return h.Refused || h.Waited }), choices)
	for _, h := range place.Left {
		if !h.Waited {
			continue
		}
		for _, ch := range hopsAgain([]adoptHop{h}, choices) {
			if !rings(ch) {
				ch.silent = !h.Refused
				o.owe(ch)
			}
		}
	}
	o.again, o.pass = hopsAgain(place.Again, choices), place.Pass
	for _, ch := range hopsAgain(place.Addressed, choices) {
		o.wasAddressed(ch)
	}
	for i, ch := range hopsAgain(slices.DeleteFunc(slices.Clone(place.Left), func(h adoptHop) bool { return !refused(h) }), choices) {
		if !rings(ch) {
			o.refused = append(o.refused, &refusedHop{TrunkChoice: ch, place: i})
		}
		o.places = i + 1
	}
	return o
}

// otherServer has the ringing line's other server, "first" or "second", still to try.
func (o *OutboundDial) otherServer(e *Engine, other string) {
	line := o.choice.TrunkID
	if other != "first" && (other != "second" || !e.hasSecond(line)) {
		return
	}
	next := o.choice
	next.Second = other == "second"
	// One Asterisk refused is among those already (o.refused), and one of the
	// round the ringing hop began has its turn in it (takeUp)
	known := slices.ContainsFunc(o.refused, func(h *refusedHop) bool { return h.at(line, next.Second) }) ||
		slices.ContainsFunc(o.again, func(ch TrunkChoice) bool { return ch.at(line, next.Second) })
	if next.Second != o.choice.Second && !known {
		o.second = &next
	}
}

// leftFor reports whether the former engine may have left the snapshot's hop at
// its ring time, at ends, to dial l, which the snapshot does not name: it stopped
// before it wrote that down (#3246). A leg dialled earlier than that says that the
// hop failed. The second is for the clocks and what they leave out.
func leftFor(l *Leg, ends time.Time) bool {
	return ends.IsZero() || l.StartedAt.IsZero() || !l.StartedAt.Before(ends.Add(-time.Second))
}

// wentOn keeps the hops the former engine left for the one that rings now, at a
// line's second server or its first, to go back to.
func (o *OutboundDial) wentOn(was []TrunkChoice, line string, second bool) {
	if len(was) > 0 && was[0].at(line, second) {
		return // the same hop once more, without the location
	}
	for _, ch := range was {
		if !ch.at(line, second) {
			o.comesBack(ch)
		}
	}
	o.takeUp(line, second)
}

// wentUnseen notes a hop whose leg was gone when the engine first looked. It had
// failed, unless its ring time was over: then the former engine may just have left
// it for the next one, and the call comes back to it. So it does when a leg turns
// up that shows that the former engine went on (snapshotBehind). The last hop is
// tried once more, as while the server stops (staysForNext), unless the caller is up.
func (o *OutboundDial) wentUnseen(c *Call, hop TrunkChoice, ends time.Time) {
	hop.Location, hop.noLocation = "", true
	o.unseen, o.unseenEnds = &hop, ends
	over := !ends.IsZero() && !c.e.now().Before(ends)
	if next := o.hasNextHop(); next && over || !next && o.plain == nil {
		o.comesBack(hop)
	}
}

// snapshotBehind is wentOn for a line leg read only after the takeover.
func (o *OutboundDial) snapshotBehind(l *Leg, endpoint string) {
	was := o.unseen
	if was == nil {
		return
	}
	o.unseen = nil
	if was.at(l.Trunk, endpointOnSecond(endpoint)) {
		if !strings.HasSuffix(endpoint, LocationSuffix) {
			o.plain = nil // it is out already
			if o.choice.at(was.TrunkID, was.Second) {
				o.choice.Location, o.choice.noLocation = "", true
			}
		}
		return
	}
	if o.plain != nil || leftFor(l, o.unseenEnds) {
		o.plain = nil
		o.comesBack(*was)
	}
}

// takeUp takes a hop that rings out of those the dial goes back to, so it is not
// dialled again in the same round. One of the round to come begins that round.
func (o *OutboundDial) takeUp(line string, second bool) (TrunkChoice, bool) {
	at := func(ch TrunkChoice) bool { return ch.at(line, second) }
	if i := slices.IndexFunc(o.again, at); i >= 0 {
		ch := o.again[i]
		o.again = slices.Delete(o.again, i, i+1)
		return ch, true
	}
	i := slices.IndexFunc(o.left, at)
	if i < 0 || slices.ContainsFunc(o.d.Trunks[o.next:], func(ch TrunkChoice) bool { return ch.Skipped == "" }) {
		return TrunkChoice{}, false
	}
	ch := o.left[i]
	o.again, o.left = append(o.again, slices.Delete(o.left, i, i+1)...), nil
	o.pass++
	return ch, true
}

// at reports whether the choice is the hop of a line at its second server or its
// first.
func (ch TrunkChoice) at(line string, second bool) bool {
	return ch.TrunkID == line && ch.Second == second
}

// locationSent stands for the location of a leg a takeover found: only that it
// carries one counts, and the call is never dialled with this.
const locationSent = "sent"

// hopsAgain are a snapshot's hops left at the ring time as choices of the
// route built again; a line no longer in the route is dropped.
func hopsAgain(hops []adoptHop, choices []TrunkChoice) []TrunkChoice {
	var out []TrunkChoice
	for _, h := range hops {
		i := slices.IndexFunc(choices, func(ch TrunkChoice) bool { return ch.TrunkID == h.Line })
		if i < 0 {
			continue
		}
		ch := choices[i]
		ch.Second, ch.noLocation = h.Second, h.NoLocation
		out = append(out, ch)
	}
	return out
}

// resumesAsDial is rule 1: a place the emergency dial wrote, or (an older
// snapshot) a ringing callee that is a line leg to the emergency number.
func resumesAsDial(s adoptSnapshot) bool {
	if s.paired {
		return false
	}
	if s.Dial != nil {
		return s.Dial.EmergencyDial
	}
	for i := 1; i < len(s.Legs); i++ {
		if sl := s.Legs[i]; sl.Role == RoleCallee && sl.State != LegUp && sl.Trunk != "" && sl.Emergency {
			return true
		}
	}
	return false
}

// unnamedLineLegs takes over the live line channels marked as the call's
// callee that no snapshot named (rule 2). doubtful are the channels that could
// not be read, or whose mark could not: they join once they are read.
func (e *Engine) unnamedLineLegs(c *Call, app asterisk.Application) (legs []*Leg, doubtful []asterisk.ChannelID) {
	for _, id := range app.Channels {
		if !e.unknownChannel(id) {
			continue
		}
		call, role, ok := e.emergencyMarkOf(id)
		switch {
		case !ok:
			continue
		case call == "":
			doubtful = append(doubtful, id)
			continue
		case call != c.ID || role != RoleCallee:
			continue
		}
		ctx, cancel := e.command()
		ch, err := e.port.Channel(ctx, id)
		cancel()
		if err != nil {
			if !errors.Is(err, asterisk.ErrNotFound) {
				doubtful = append(doubtful, id)
			}
			continue
		}
		trunk := trunkOfEndpoint(ch.Endpoint())
		if trunk == "" {
			continue
		}
		l, why := e.lineLegOf(c, id, ch, trunk)
		if why != "" {
			continue
		}
		e.attachLeg(c, l)
		legs = append(legs, l)
	}
	return legs, doubtful
}

// lineLegOf is adoptLegOf for a live line channel no snapshot names, which
// Asterisk just told as ch. When it cannot tell a second time, an answer it
// told the first time still counts: no event for it is to come.
func (e *Engine) lineLegOf(c *Call, id asterisk.ChannelID, ch asterisk.Channel, trunk string) (*Leg, string) {
	state := LegRinging
	if ch.State == asterisk.StateDown {
		state = LegNew // nothing rings there, and maybe nobody dialled it
	}
	l, why := e.adoptLegOf(adoptLeg{Channel: string(id), Role: RoleCallee, Index: len(c.legs), Trunk: trunk,
		State: state, Started: ch.CreatedAt, Emergency: true, OnTrunk: true}, adoptRinging, false)
	if why == "" && l.unread && ch.State == asterisk.StateUp {
		l.State, l.AnsweredAt, l.unread = LegUp, e.now(), false
	}
	return l, why
}

// newestLeg is the leg dialled last: the highest sequence in the call's
// channel ids (<call>-<n>), else the latest start.
func newestLeg(call string, legs []*Leg) *Leg {
	seq := func(l *Leg) int {
		n, err := strconv.Atoi(strings.TrimPrefix(string(l.Channel), call+"-"))
		if err != nil {
			return -1
		}
		return n
	}
	best := legs[0]
	for _, l := range legs[1:] {
		if seq(l) > seq(best) || seq(l) == seq(best) && l.StartedAt.After(best.StartedAt) {
			best = l
		}
	}
	return best
}

// trunkOfEndpoint is the line of a channel's endpoint ("PJSIP/trk-5",
// "PJSIP/trk-5-2", "PJSIP/112@trk-5-loc", "PJSIP/fwd-5"); "" for none.
func trunkOfEndpoint(ep string) string {
	ep = strings.TrimPrefix(ep, "PJSIP/")
	if i := strings.LastIndexByte(ep, '@'); i >= 0 {
		ep = ep[i+1:]
	}
	for _, prefix := range []string{TrunkEndpointPrefix, ForeignEndpointPrefix} {
		if id, ok := strings.CutPrefix(ep, prefix); ok {
			return lineOfEndpoint(id)
		}
	}
	return ""
}

// legOnSecond reports whether a line leg rings at its line's second
// server.
func (e *Engine) legOnSecond(l *Leg) bool {
	return endpointOnSecond(TrunkEndpointPrefix + e.legEndpoint(l))
}

// endpointOnSecond reports whether a line's endpoint is that of its second
// server.
func endpointOnSecond(ep string) bool {
	// The suffix after the line's id: line 2's own endpoint, trk-2, is
	// no second server
	line := trunkOfEndpoint(ep)
	return line != "" && strings.Contains(ep, TrunkEndpointPrefix+line+SecondServerSuffix)
}

// legWithLocation reports whether a line leg carries the caller's location.
func (e *Engine) legWithLocation(l *Leg) bool {
	return strings.HasSuffix(e.legEndpoint(l), LocationSuffix)
}

// legEndpoint is the endpoint of a line's leg without TrunkEndpointPrefix,
// from its channel; "" when Asterisk cannot say.
func (e *Engine) legEndpoint(l *Leg) string {
	ctx, cancel := e.command()
	ch, err := e.port.Channel(ctx, l.Channel)
	cancel()
	if err != nil {
		return ""
	}
	ep := strings.TrimPrefix(ch.Endpoint(), "PJSIP/")
	if _, after, ok := strings.Cut(ep, "@"); ok {
		ep = after
	}
	id, ok := strings.CutPrefix(ep, TrunkEndpointPrefix)
	if !ok {
		return ""
	}
	return id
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
	ctx, cancel := e.lookup()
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
		if dev, err := e.deviceOf(ctx, EndpointPrefix+devID); err == nil {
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
		c.Logger().Error("an emergency call has no number to go on with")
		return nil, number, b
	}
	return emergencyDecision(routing, b.ext, b.dev, Decision{}, number).Trunks, number, b
}

// recheck asks Asterisk again about the line legs a takeover could not
// read and the channels it is in doubt about (rules 2 and 3): a
// leg found gone goes as a hop that failed, one found up connects, one
// still unread is asked again; a channel found to be the call's line leg
// joins it. Once no line leg is alive the next hop goes out, after the
// hold for doubtful channels.
func (o *OutboundDial) recheck(c *Call) {
	if o.winner != nil || c.ended {
		return
	}
	c.askAgain(o.lineLegs(), func() bool { return c.app == Application(o) && o.winner == nil }, func(l *Leg) {
		if l.Gone && l == o.leg {
			o.wentUnseen(c, o.choice, o.ends)
		}
		o.Event(c, l, nil)
	}, func(silent bool) {
		o.rechecked(c, silent)
	})
}

// rechecked is the rest of recheck, once Asterisk was asked about the line legs;
// again says that it still told nothing about one.
func (o *OutboundDial) rechecked(c *Call, again bool) {
	var still []asterisk.ChannelID
	for _, id := range o.doubtful {
		if !c.e.unknownChannel(id) {
			continue
		}
		call, role, ok := c.e.emergencyMarkOf(id)
		switch {
		case ok && call == "":
			still = append(still, id)
		case ok && call == c.ID && role == RoleCallee:
			if _, told := c.e.lateLineLeg(c, id); !told {
				still = append(still, id)
			}
		}
	}
	o.doubtful = still
	if o.winner != nil || c.ended {
		return
	}
	if len(o.doubtful) > 0 && !c.e.now().Before(o.holdUntil) {
		// The hold is over; the clean-up keeps asking about them, and never
		// ends them (endUnpaired)
		o.doubtful = nil
	}
	if again || len(o.doubtful) > 0 {
		c.After(recheckTimer, recheckEvery)
	}
	if len(o.lineLegs()) == 0 && o.leg == nil {
		o.tryNext(c)
	}
}

// askAgain asks Asterisk again about those of the legs that a takeover could not
// read, all at once and beside the loop: other calls do not wait for an Asterisk that
// is silent about one. changed gets each that is gone or was answered, and then runs
// with whether there is still no answer about one. Both only while the call goes on
// and goesOn says so.
func (c *Call) askAgain(legs []*Leg, goesOn func() bool, changed func(l *Leg), then func(silent bool)) {
	legs = slices.DeleteFunc(slices.Clone(legs), func(l *Leg) bool { return !l.unread || l.Gone })
	if len(legs) == 0 {
		then(false)
		return
	}
	ids := make([]asterisk.ChannelID, len(legs))
	for i, l := range legs {
		ids[i] = l.Channel
	}
	chans, errs := make([]asterisk.Channel, len(legs)), make([]error, len(legs))
	c.e.beside(func(ctx context.Context, p asterisk.Port) error {
		var asked sync.WaitGroup
		for i, id := range ids {
			asked.Go(func() { chans[i], errs[i] = p.Channel(ctx, id) })
		}
		asked.Wait()
		return nil
	}, func(error) {
		silent := false
		for i, l := range legs {
			if c.ended || !goesOn() {
				return
			}
			if l.Gone || !l.unread {
				continue // an event told it meanwhile
			}
			news, untold := c.legTold(l, chans[i], errs[i])
			silent = silent || untold
			if news {
				changed(l)
			}
		}
		if !c.ended && goesOn() {
			then(silent)
		}
	})
}

// legTold takes what Asterisk said about a leg a takeover could not read. changed
// says that it is gone or was answered, silent that there is still no answer.
func (c *Call) legTold(l *Leg, ch asterisk.Channel, err error) (changed, silent bool) {
	switch {
	case errors.Is(err, asterisk.ErrNotFound):
		l.unread = false
		l.Result = LegUnavailable
		l.gone(c.e.now())
		l.Destroyed = true
		c.syncLeg(l)
		c.Logger().Info("a line leg of an emergency call taken over at the start is gone", "line", l.Trunk)
		c.e.noteTrunkFailure(l.Trunk, "gone_at_start")
		return true, false
	case err != nil:
		return false, true
	}
	l.unread = false
	l.hopRead(ch.Endpoint())
	c.lineTold(l, ch)
	if ch.State == asterisk.StateUp && l.State != LegUp {
		l.State, l.AnsweredAt = LegUp, c.e.now()
		c.syncLeg(l)
		return true, false
	}
	return false, false
}

// lineTold takes the line of a leg that was known by its mark alone from its channel.
func (c *Call) lineTold(l *Leg, ch asterisk.Channel) {
	if l.Trunk != "" || l.Device.ID != "" {
		return
	}
	if l.Trunk = trunkOfEndpoint(ch.Endpoint()); l.Trunk == "" {
		return
	}
	if c.rec.TrunkID == "" {
		c.rec.TrunkID = l.Trunk
	}
	c.dirty = true
	c.syncLeg(l)
	c.lineStays(l)
}

// learnLine asks for the line of such a leg, beside the loop, until Asterisk tells:
// from then on the call counts on the line. Also while the caller talks on it.
func (c *Call) learnLine(l *Leg) {
	if !l.onTrunk || l.Trunk != "" || l.Gone || c.ended {
		return
	}
	id := l.Channel
	var ch asterisk.Channel
	c.e.beside(func(ctx context.Context, p asterisk.Port) (err error) {
		ch, err = p.Channel(ctx, id)
		return err
	}, func(err error) {
		if c.ended || l.Gone || errors.Is(err, asterisk.ErrNotFound) {
			return
		}
		if err != nil {
			c.e.after(recheckEvery, func() { c.learnLine(l) })
			return
		}
		c.lineTold(l, ch)
		if c.dirty {
			c.save()
		}
	})
}

// lateLineLeg takes a live line channel of an emergency call the engine
// has over after the takeover (its mark could be read only now): it joins
// the call's dial, or the ringing of a call taken over from its marks, where its
// answer connects, or, once the caller talks to another leg, it is released as
// answered elsewhere. took is false for a channel that is no line leg of the
// call. told is false when Asterisk could not tell about the channel: it may be
// one, so it is asked about again and neither ended nor dialled past within the
// hold.
func (e *Engine) lateLineLeg(c *Call, id asterisk.ChannelID) (took, told bool) {
	if c.ended || !c.rec.Emergency {
		return false, true
	}
	ctx, cancel := e.command()
	ch, err := e.port.Channel(ctx, id)
	cancel()
	if err != nil {
		return false, errors.Is(err, asterisk.ErrNotFound)
	}
	trunk := trunkOfEndpoint(ch.Endpoint())
	if trunk == "" {
		return e.latePhone(c, id, ch), true
	}
	l, why := e.lineLegOf(c, id, ch, trunk)
	if why != "" {
		return false, true
	}
	e.attachLeg(c, l)
	if o, ok := c.app.(*OutboundDial); ok && o.emergency && o.winner == nil {
		c.Logger().Info("a line leg of an emergency call turned up after the start; it joins the dial", "line", trunk)
		o.others = append(o.others, l)
		o.lineLearned(trunk)
		if strings.HasSuffix(ch.Endpoint(), LocationSuffix) {
			// The line has had the call with the location: when the dial comes
			// to it in the route, it goes out without it
			for i := range o.d.Trunks[o.next:] {
				if t := &o.d.Trunks[o.next+i]; t.TrunkID == trunk {
					t.noLocation = true
				}
			}
		}
		o.snapshotBehind(l, ch.Endpoint())
		o.hopAgainLearned(c, l, ch.Endpoint())
		o.ringsFor(c, l, endpointOnSecond(ch.Endpoint()))
		if l.unread {
			// Its second read failed: it may be up by now
			c.After(recheckTimer, recheckEvery)
		}
		if l.State == LegUp {
			o.answer(c, l)
		}
		return true, true
	}
	if a, ok := c.app.(*adoptedRing); ok && a.winner == nil {
		c.Logger().Info("a line leg of an emergency call turned up after the start; it rings on", "line", trunk)
		if l.unread {
			c.After(recheckTimer, recheckEvery)
		}
		a.Event(c, l, nil)
		return true, true
	}
	c.Logger().Info("a line leg of an emergency call turned up after the caller was connected; released", "line", trunk)
	c.Hangup(l, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
	return true, true
}

// latePhone is lateLineLeg for a phone of a call that was handed on: it rings on for
// one taken over from its marks until somebody answers.
func (e *Engine) latePhone(c *Call, id asterisk.ChannelID, ch asterisk.Channel) bool {
	a, ok := c.app.(*adoptedRing)
	device, phone := strings.CutPrefix(ch.Endpoint(), "PJSIP/"+EndpointPrefix)
	if !ok || a.winner != nil || !phone {
		return false
	}
	l, why := e.adoptLegOf(adoptLeg{Channel: string(id), Role: RoleCallee, Index: len(c.legs), DeviceID: device,
		State: LegRinging, Started: ch.CreatedAt, Emergency: true}, adoptRinging, false)
	if why != "" {
		return false
	}
	c.Logger().Info("a phone of an emergency call turned up after the start; it rings on", "device", device)
	e.attachLeg(c, l)
	a.Event(c, l, nil)
	return true
}

// hopRead notes from a line leg's endpoint which server of the line it is at, and
// whether it carries the caller's location. A leg this server dialled has it all.
func (l *Leg) hopRead(endpoint string) {
	if l.Trunk == "" || l.shown.TrunkID != "" || trunkOfEndpoint(endpoint) != l.Trunk {
		return
	}
	l.shown = TrunkChoice{TrunkID: l.Trunk, Second: endpointOnSecond(endpoint)}
	if strings.HasSuffix(endpoint, LocationSuffix) {
		l.shown.Location = locationSent
	}
}

// hopOf is the hop a line leg rings at, as a choice of the route built again.
func (o *OutboundDial) hopOf(c *Call, l *Leg) TrunkChoice {
	if l.shown.Number != "" {
		return l.shown // dialled by this server
	}
	choices, _, _ := c.e.emergencyChoicesAgain(c, &adoptDial{Extension: o.forExtension, Device: o.forDevice}, o.d.Number)
	ch := TrunkChoice{TrunkID: l.Trunk, Number: o.d.Number, E164: o.d.Number, Emergency: true}
	if i := slices.IndexFunc(choices, func(ch TrunkChoice) bool { return ch.TrunkID == l.Trunk }); i >= 0 {
		ch = choices[i]
	}
	ch.Second, ch.Location, ch.noLocation = l.shown.Second, l.shown.Location, l.shown.Location == ""
	return ch
}

// attachLeg makes a leg the takeover found the call's. No snapshot names
// it, so it gets a record of its own after the legs the record has.
func (e *Engine) attachLeg(c *Call, l *Leg) {
	c.addLeg(l)
}

// ringsFor gives a line leg the dial learned of only after the takeover the
// ring time of rule 4, counted from its own start; beside another live leg
// the later end counts. With a hop to go on a line that does not ring, that is
// the emergency ring time. Otherwise the leg rings as long as the last hop
// does, and then the dial goes back to the hops it keeps (P42), as when
// Asterisk ends the leg. second says that it rings at its line's second server.
func (o *OutboundDial) ringsFor(c *Call, l *Leg, second bool) {
	o.learnedAt = c.e.now()
	if l.StartedAt.IsZero() {
		l.StartedAt = o.learnedAt
	}
	legs := o.lineLegs()
	untried := slices.ContainsFunc(o.d.Trunks[o.next:], func(ch TrunkChoice) bool {
		return ch.Skipped == "" && !slices.ContainsFunc(legs, func(l *Leg) bool { return l.Trunk == ch.TrunkID })
	})
	if o.leg == nil || o.leg == l {
		o.hopLearned(c, l, second, untried)
	}
	ring := c.e.cfg.OutboundRingTimeout
	if untried || o.second != nil || len(o.again)+len(o.refused) > 0 || o.pass == 0 && len(o.left) > 0 {
		if r := o.lineRing(c); r > 0 {
			ring = r
		}
	}
	end := l.StartedAt.Add(ring)
	if len(legs) > 1 && !end.After(o.ends) {
		return
	}
	o.ends, o.limited = end, o.hasNextHop()
	c.After("outbound", max(0, end.Sub(c.e.now())))
}

// hopAgainLearned makes the call's only line leg, read late, the ringing hop when
// it is one Asterisk had refused, which the former engine dialled after its check,
// or one it had gone back to. It is not checked or dialled again.
func (o *OutboundDial) hopAgainLearned(c *Call, l *Leg, endpoint string) {
	if len(o.lineLegs()) > 1 {
		return
	}
	second := endpointOnSecond(endpoint)
	if i := slices.IndexFunc(o.refused, func(h *refusedHop) bool { return h.at(l.Trunk, second) }); i >= 0 {
		o.choice = o.refused[i].TrunkChoice
		o.refused = slices.Delete(o.refused, i, i+1)
	} else if ch, ok := o.takeUp(l.Trunk, second); ok {
		o.choice = ch
	} else {
		return
	}
	o.leg, o.others = l, nil
	if strings.HasSuffix(endpoint, LocationSuffix) {
		o.choice.Location = locationSent
		c.After(hearTimer, locationSilence)
	} else {
		o.choice.noLocation = true
	}
	c.dirty = true
}

// hopLearned makes a leg read late the ringing hop in place of the
// snapshot's, which is over: the former engine went on from it to this one.
// The other server of the leg's line is next, as at the takeover; that of the
// snapshot's line was tried before the leg, and waits behind an untried line.
func (o *OutboundDial) hopLearned(c *Call, l *Leg, second, untried bool) {
	if l.Trunk == o.choice.TrunkID {
		if second != o.choice.Second {
			o.choice.Second, o.second = second, nil
		}
		return
	}
	i := slices.IndexFunc(o.d.Trunks[o.next:], func(ch TrunkChoice) bool { return ch.TrunkID == l.Trunk })
	if i < 0 {
		return
	}
	// The route still has the leg's line: the dial goes back to it there, and
	// not to the line of the snapshot, which failed
	was, other := o.second, o.d.Trunks[o.next+i]
	o.choice = TrunkChoice{Second: second}
	if c.e.hasSecond(l.Trunk) {
		other.Second = !second
		o.second = &other
	} else if untried {
		o.second = nil
	}
	if was != nil && was != o.second {
		o.left = append(o.left, *was)
	}
}

// lineLearned counts a line the dial learned only after the takeover (a
// channel read late, or whose mark was) as reached (rule 5):
// its hops still to try move behind the lines nobody tried yet, a last
// resort, never dropped (P42).
func (o *OutboundDial) lineLearned(trunk string) {
	if trunk == "" {
		return
	}
	if !slices.Contains(o.reached, trunk) {
		o.reached = append(o.reached, trunk)
	}
	var keep, last []TrunkChoice
	for _, ch := range o.d.Trunks[o.next:] {
		if ch.TrunkID == trunk {
			last = append(last, ch)
		} else {
			keep = append(keep, ch)
		}
	}
	if len(last) == 0 {
		return
	}
	o.d.Trunks = append(append(slices.Clone(o.d.Trunks[:o.next]), keep...), last...)
}
