package engine

import (
	"cmp"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// What a call an extension forwards to an outside number shows
// (Extension.ForwardedCaller, #3188).
const (
	ForwardedShowsOwn    = "own"
	ForwardedShowsCaller = "caller"
)

// ShowCaller makes a forwarded call show its caller's number on every line of d
// whose provider allows it, when by, who forwards it, or else the server wants
// that. Elsewhere, and for every other caller, the line's own number goes out
// as before, and so it does on a line that has no number to name beside it.
//
// Only a number the provider of an incoming call named counts: never one
// somebody typed or a flow set, none that came over a bridge, none of a caller
// who hides it or of a help line, none that is no subscriber's (an emergency,
// short or premium number), and never on an emergency call.
func (c *Call) ShowCaller(r *Routing, d *Decision, by Extension) {
	if r == nil || d.Kind != DecideOutbound || d.HelpLine || d.Anonymous || c.helpLine || c.rec.Emergency || !r.ShowsCaller(by) {
		return
	}
	// The first leg is the caller's own, not one this server dialled that
	// became the first (a call moved out, a takeover)
	l := c.caller
	if l == nil || len(c.legs) == 0 || l != c.legs[0] || l.Role != RoleCaller || c.rec.Direction != DirectionInbound || c.rec.Anonymous ||
		l.anonymous || !numbering.SubscriberNumber(l.e164) {
		return
	}
	if r.Plan != nil {
		if _, ok := r.Plan.Emergency(r.Plan.Format(l.e164, numbering.FormatNational)); ok {
			return
		}
	}
	if from, ok := r.Trunks[l.Trunk]; !ok || from.Bridge != nil {
		return
	}
	for i := range d.Trunks {
		if ch := &d.Trunks[i]; ch.Skipped == "" && !ch.Emergency && ch.CallerID != "" && r.Trunks[ch.TrunkID].ForeignNumbers {
			ch.ShownE164 = l.e164
		}
	}
}

// DialOwnNumber dials the target of a leg that is gone once more on the same
// line with the line's own number, when the leg showed its caller's and the
// provider refused the call before anything rang (refusedTheCaller): the line's
// switch says that the provider allows other numbers, and it does not. The
// person stays reachable, and the call's trace says what happened.
//
// It happens once for each target of a call, within the ring time of the first
// try, and later calls of the call on that line show our number at once.
func (c *Call) DialOwnNumber(l *Leg) (*Leg, bool) {
	if !l.Gone || l.shown.ShownE164 == "" || l.State != LegNew || l.progress || !refusedTheCaller(l.sipCause) {
		return nil, false
	}
	left := c.e.cfg.OutboundRingTimeout - c.e.now().Sub(l.StartedAt)
	if c.ended || left <= 0 || c.TrunkUnusable(l.Trunk) != "" || !c.ownNumberOnce(l.shown) {
		return nil, false
	}
	again, err := c.DialTrunk(l.shown, false)
	if err != nil {
		return nil, false
	}
	c.After("outbound", left)
	return again, true
}

// ownNumberOnce notes that the line of ch does not take the caller's number, and
// reports whether its target gets a second try: the first time only.
func (c *Call) ownNumberOnce(ch TrunkChoice) bool {
	if c.ownNumber == nil {
		c.ownNumber = map[string]bool{}
	}
	c.ownNumber[ch.TrunkID] = true
	if c.ownNumber[ch.E164] {
		return false
	}
	c.ownNumber[ch.E164] = true
	c.Logger().Warn("the line did not take a forwarded call with its caller's number, tried again with the line's own; switch other numbers off on this line",
		"trunk", ch.TrunkID)
	c.Trace(TraceLine, trunkRef(ch.TrunkID), TraceOwnNumber)
	return true
}

// refusedTheCaller reports whether a provider's answer (its SIP status) to a call
// nothing rang for may be about the number it shows. Not a busy or declined
// phone, nobody there, a number that does not exist, a sign-in or the codecs.
// Without a status nobody refused anything.
func refusedTheCaller(sip int) bool {
	switch sip {
	case 401, 407, // the sign-in
		404, 410, 414, 416, 484, 485, 604, // the number called
		408, 480, 487, 504, // nobody there
		486, 600, // busy
		603, 607, 608, // declined
		415, 488, 606: // the codecs
		return false
	}
	return sip >= 400
}

// presentedOn is the number a leg to a line shows, in E.164.
func (l *Leg) presentedOn() string { return cmp.Or(l.shown.ShownE164, l.shown.CallerIDE164) }
