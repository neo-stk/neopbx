package engine

import (
	"context"
	"errors"
	"slices"
	"strconv"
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
//     counts as alive. A channel whose mark cannot be read holds the next
//     hop for the pair wait at most, and is never hung up by the engine.
//  3. All are taken over. An answer on any of them connects the caller;
//     the others are ended as answered elsewhere only after that. A leg
//     that cannot be read is asked about again every recheckEvery.
//  4. A live leg rings for its own start plus the ring time: the place's
//     end for the hop it names, the channel's start for one it does not.
//  5. The next hop goes out only when no line leg is alive: the first hop
//     of the route built again for the place's extension, device and
//     number whose line neither the place nor a live leg has reached, the
//     line's other server first when the place or a leg says it is still
//     to try.
//  6. The call ends only when no hop is left, or by the last hop's ring
//     time; a hop with another to go is left at its ring time, and the
//     hops left are dialled again once the route is through (#2264): the
//     snapshot keeps them.
func (e *Engine) resumeEmergencyDial(c *Call, s adoptSnapshot, legs []*Leg, app asterisk.Application) bool {
	if !resumesAsDial(s) {
		return false
	}
	c.state = CallRinging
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
	var rest []TrunkChoice
	for _, ch := range choices {
		if !reached[ch.TrunkID] {
			rest = append(rest, ch)
		}
	}
	o := newEmergencyDial(Decision{Kind: DecideEmergency, Number: number, Trunks: rest}, built.ext, built.dev)
	o.reached = order
	if s.Dial != nil {
		// The hops left at the ring time to go back to (#2264); a snapshot
		// from before has none
		o.left, o.again, o.pass = hopsAgain(s.Dial.Left, choices), hopsAgain(s.Dial.Again, choices), s.Dial.Pass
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
	if inRoute && (other == "first" || other == "second" && e.hasSecond(line)) {
		next := choice
		next.Second = other == "second"
		if next.Second != choice.Second {
			o.second = &next
		}
	}
	o.choice, o.leg, o.others = choice, hop, others
	c.app = o
	c.Logger().Info("took over an emergency call that rang at the start", "line", line, "second_server", second,
		"lines_left", len(rest), "other_server", o.second != nil, "line_legs", len(o.lineLegs()),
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
		case l == hop && !fresh && s.Dial != nil:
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
		c.After(locationTimer, locationSilence)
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
// callee that no snapshot named (rule 2): a channel that cannot be read is
// kept as an unread leg, whose line the recheck fills in. doubtful are the
// channels whose mark could not be read.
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
		var l *Leg
		switch {
		case errors.Is(err, asterisk.ErrNotFound):
			continue
		case err != nil:
			l = legOfSnapshot(adoptLeg{Channel: string(id), Role: RoleCallee, Index: len(c.legs), State: LegRinging,
				Emergency: true, OnTrunk: true})
			l.unread = true
		default:
			trunk := trunkOfEndpoint(ch.Endpoint())
			if trunk == "" {
				continue
			}
			var why string
			l, why = e.adoptLegOf(adoptLeg{Channel: string(id), Role: RoleCallee, Index: len(c.legs), Trunk: trunk,
				State: LegRinging, Started: ch.CreatedAt, Emergency: true, OnTrunk: true}, adoptRinging)
			if why != "" {
				continue
			}
		}
		e.attachLeg(c, l)
		legs = append(legs, l)
	}
	return legs, doubtful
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
	// The suffix after the line's id: line 2's own endpoint, trk-2, is
	// no second server
	return strings.HasSuffix(strings.TrimSuffix(e.legEndpoint(l), LocationSuffix), SecondServerSuffix)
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
		c.Logger().Error("an emergency call taken over at the start has no number to go on with")
		return nil, number, b
	}
	return emergencyDecision(routing, b.ext, b.dev, Decision{}, number).Trunks, number, b
}

// recheck asks Asterisk again about the line legs a takeover could not
// read and the channels whose mark it could not read (rules 2 and 3): a
// leg found gone goes as a hop that failed, one found up connects, one
// still unread is asked again; a channel found to be the call's line leg
// joins it. Once no line leg is alive the next hop goes out, after the
// hold for doubtful channels.
func (o *OutboundDial) recheck(c *Call) {
	if o.winner != nil || c.ended {
		return
	}
	again := false
	for _, l := range o.lineLegs() {
		if !l.unread {
			continue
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
			c.Logger().Info("a line leg of an emergency call taken over at the start is gone", "line", l.Trunk)
			c.e.noteTrunkFailure(l.Trunk, "gone_at_start")
			o.Event(c, l, nil)
		case err != nil:
			again = true
		default:
			l.unread = false
			if l.Trunk == "" {
				l.Trunk = trunkOfEndpoint(ch.Endpoint())
				o.lineLearned(l.Trunk)
				c.syncLeg(l)
			}
			if ch.State == asterisk.StateUp && l.State != LegUp {
				l.State, l.AnsweredAt = LegUp, c.e.now()
				c.syncLeg(l)
				o.Event(c, l, nil)
			}
		}
		if o.winner != nil || c.ended {
			return
		}
	}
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
			c.e.lateLineLeg(c, id)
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

// lateLineLeg takes a live line channel of an emergency call the engine
// has over after the takeover (its mark could be read only now): it joins
// the call's dial, where its answer connects, or, once the caller talks
// to another leg, it is released as answered elsewhere. It reports false
// for a channel that is no line leg of the call.
func (e *Engine) lateLineLeg(c *Call, id asterisk.ChannelID) bool {
	if c.ended || !c.rec.Emergency {
		return false
	}
	ctx, cancel := e.command()
	ch, err := e.port.Channel(ctx, id)
	cancel()
	if err != nil {
		return false
	}
	trunk := trunkOfEndpoint(ch.Endpoint())
	if trunk == "" {
		return false
	}
	l, why := e.adoptLegOf(adoptLeg{Channel: string(id), Role: RoleCallee, Index: len(c.legs), Trunk: trunk,
		State: LegRinging, Started: ch.CreatedAt, Emergency: true, OnTrunk: true}, adoptRinging)
	if why != "" {
		return false
	}
	e.attachLeg(c, l)
	if o, ok := c.app.(*OutboundDial); ok && o.emergency && o.winner == nil {
		c.Logger().Info("a line leg of an emergency call turned up after the start; it joins the dial", "line", trunk)
		o.others = append(o.others, l)
		o.lineLearned(trunk)
		if l.State == LegUp {
			o.answer(c, l)
		}
		return true
	}
	c.Logger().Info("a line leg of an emergency call turned up after the caller was connected; released", "line", trunk)
	c.Hangup(l, asterisk.CauseAnsweredElsewhere, LegAnsweredElsewhere)
	return true
}

// attachLeg makes a leg the takeover found the call's. No snapshot names
// it, so it gets a record of its own after the legs the record has.
func (e *Engine) attachLeg(c *Call, l *Leg) {
	c.addLeg(l)
}

// lineLearned counts a line the dial learned only after the takeover (a
// leg read late, a channel whose mark was read late) as reached (rule 5):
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
