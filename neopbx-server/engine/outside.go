package engine

import (
	"errors"
	"strings"
)

// This file holds the one admission every call to the outside world
// passes before a leg leaves through a trunk (#461): the call guard's
// limits against toll fraud (CallGuard), counted for the extension the
// call goes out for, whatever path sent it out.

// ErrLimited is what DialTrunk returns when the call guard refuses the
// leg.
var ErrLimited = errors.New("engine: a call limit refuses the outside call")

// The prompts of the guard's refusals (docs/prompts.md).
const (
	// PromptCallLimit: a call limit against toll fraud refused the call.
	PromptCallLimit = "error.call_limit"
	// PromptCountry: the number lies in a country the extension may not
	// call.
	PromptCountry = "error.country_blocked"
)

// DepartmentPrefix starts the key an outside call counts under when no
// extension sends it out: a DID, an inbound rule or a menu key that
// points at an outside number counts for its department,
// "department:<id>".
const DepartmentPrefix = "department:"

// outsideKey is who an outside call of u counts for: the extension, else
// its department, else nobody.
func outsideKey(u Extension) string {
	switch {
	case u.ID != "":
		return u.ID
	case u.DepartmentID != "":
		return DepartmentPrefix + u.DepartmentID
	}
	return ""
}

// AdmitOutside asks the call guard whether the call may go out to the
// outside number e164 for u now, and counts it for u when it may: the
// call is one of u's outside calls from then on (for the calls at once
// and, through the journal's OutsideFor, the minutes of the day), and an
// answered call ends at the guard's longest duration for u. It returns
// why the guard refuses, or "". An emergency call, a call already
// admitted for the same number (the next trunk after a failover) and a
// call without a guard pass. A forward or a DID that sends a call out
// for a department counts under "department:<id>".
func (c *Call) AdmitOutside(u Extension, e164 string) string {
	if why := c.outsideRefusal(u, e164, nil); why != "" {
		return why
	}
	key := outsideKey(u)
	if c.rec.Emergency || !strings.HasPrefix(e164, "+") || key == "" || (c.rec.OutsideFor == key && c.rec.OutsideNumber == e164) {
		return ""
	}
	if r, _ := c.Routing(); r != nil && r.Guard != nil {
		if max := r.Guard.MaxDuration(u); max > 0 && (c.limitFor == 0 || max < c.limitFor) {
			c.limitFor = max
		}
	}
	c.rec.OutsideFor, c.rec.OutsideNumber = key, e164
	if c.helpLine {
		// Counted for whom it went out, never by its number.
		c.rec.OutsideNumber = ""
	}
	c.dirty = true
	return ""
}

// outsideRefusal says why AdmitOutside would refuse the outside call to
// e164 now, or "", and changes nothing. except is a call of u that does
// not count against u's calls at once: the ringing consultation call a
// transfer ends before it dials (#1140).
func (c *Call) outsideRefusal(u Extension, e164 string, except *Call) string {
	return c.outsideRefusalWith(u, e164, except, false)
}

// outsideRefusalWith is outsideRefusal; with self the call's own outside
// leg counts against u's calls at once too, for another one beside it.
func (c *Call) outsideRefusalWith(u Extension, e164 string, except *Call, self bool) string {
	// A call over a bridge to another phone system dials that system's
	// internal number, no number of the phone network: the other system
	// guards its own trunks.
	if c.rec.Emergency || !strings.HasPrefix(e164, "+") {
		return ""
	}
	key := outsideKey(u)
	if key == "" || !self && c.rec.OutsideFor == key && c.rec.OutsideNumber == e164 {
		return ""
	}
	r, err := c.Routing()
	if err != nil {
		return GuardTooManyCalls
	}
	if r == nil || r.Guard == nil {
		return ""
	}
	// An emergency call never counts against the calls at once: an
	// outside call that is an emergency call now (transferred or merged
	// to an emergency number, P138b) keeps its OutsideFor for the record,
	// and counts again once the emergency service has left.
	var live []LiveOutside
	now := c.e.now()
	for _, o := range c.e.order {
		if (o != c || self) && o != except && !o.ended && !o.rec.Emergency && o.rec.OutsideFor == key {
			l := LiveOutside{Number: o.rec.OutsideNumber, StartedAt: o.rec.StartedAt}
			if a := o.rec.AnsweredAt; !a.IsZero() && now.After(a) {
				l.Talk = max(now.Sub(a)-o.rec.EmergencyTime, 0)
			}
			live = append(live, l)
		}
	}
	who := u
	who.ID = key
	return r.Guard.Admit(who, e164, live)
}

// outsideEnded hands the guard the talk of an outside call that ended, as
// the journal will hold it: without the talk with an emergency service.
func (c *Call) outsideEnded() {
	talk := c.rec.TalkDuration() - c.rec.EmergencyTime
	if c.rec.OutsideFor == "" || talk <= 0 {
		return
	}
	if r, _ := c.Routing(); r != nil && r.Guard != nil {
		r.Guard.OutsideEnded(c.ID, c.rec.OutsideFor, LiveOutside{Number: c.rec.OutsideNumber, StartedAt: c.rec.StartedAt, Talk: talk})
	}
}

// dropOutside takes back the admission of AdmitOutside when a phone of
// the phone system answered and no leg the call dialled out through a
// trunk is up: "my mobile" rang next to the desk phones and the desk
// phone took the call. The call then neither counts against the limits
// nor ends at the longest duration of an outside call.
func (c *Call) dropOutside() {
	if c.rec.OutsideFor == "" {
		return
	}
	for _, l := range c.legs {
		if l.Trunk != "" && l.Role != RoleCaller && l.State == LegUp && !l.Gone {
			return
		}
	}
	c.rec.OutsideFor, c.rec.OutsideNumber, c.limitFor = "", "", 0
	c.dirty = true
}
