package engine

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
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

// OutsideNobody is the one key for every outside call that goes out for no
// extension and no department, such as one from a line's default destination.
// The server's own limits hold for it.
const OutsideNobody = "server"

// outsideKey is who an outside call of u counts for: the extension, else
// its department, else OutsideNobody. It is "" for a call without either on
// which the emergency service may be calling back, whatever department called
// it (callBackToNobody): no limit holds it up.
func (c *Call) outsideKey(u Extension) string {
	switch {
	case u.ID != "":
		return u.ID
	case u.DepartmentID != "":
		return DepartmentPrefix + u.DepartmentID
	case c.MayBeCallBack(), c.callBackToNobody():
		return ""
	}
	return OutsideNobody
}

// legOutside is an outside leg that counts for itself in the call limits,
// next to the call's own outside number (CallRecord.OutsideFor): one a
// party added to the call, brought in with a merge (#2669) or transferred
// the call to without asking first (#2709). A call may hold two outside
// numbers, each of another extension.
type legOutside struct {
	// For is who it counts for (outsideKey), Number the outside number in
	// E.164, "" for a help line.
	For    string `json:"for"`
	Number string `json:"number,omitempty"`
	// Since is when the leg joined the call, zero while it rings, and
	// Emergency the call's talk with an emergency service up to then.
	Since     time.Time     `json:"since,omitzero"`
	Emergency time.Duration `json:"emergency,omitempty"`
	// Talk is how long it was in the call, once it left (Left).
	Talk time.Duration `json:"-"`
	Left bool          `json:"-"`
}

// admitLeg is AdmitOutside for an outside leg beside the parties of the
// call: it counts for u by itself (legOutside), and the call's own outside
// number stays what it is. With self the call's own outside legs count
// against u's calls at once too.
func (c *Call) admitLeg(u Extension, e164 string, self bool) (*legOutside, string) {
	if why := c.outsideRefusalWith(u, e164, nil, self); why != "" {
		return nil, why
	}
	key := c.outsideKey(u)
	if !strings.HasPrefix(e164, "+") || key == "" {
		return nil, ""
	}
	c.limitTo(u)
	return &legOutside{For: key, Number: e164}, ""
}

// limitTo shortens the call's longest duration to the guard's for u.
func (c *Call) limitTo(u Extension) {
	if r, _ := c.Routing(); r != nil && r.Guard != nil {
		if max := r.Guard.MaxDuration(u); max > 0 && (c.limitFor == 0 || max < c.limitFor) {
			c.limitFor = max
		}
	}
}

// startOutside counts leg l's time in the call from now on.
func (c *Call) startOutside(l *Leg, o *legOutside) {
	l.outside = o
	if o == nil {
		return
	}
	o.Since, o.Emergency = c.e.now(), c.emergencySoFar(c.e.now())
	if c.helpLine {
		o.Number = ""
	}
}

// emergencySoFar is how long the call has talked with an emergency service.
func (c *Call) emergencySoFar(now time.Time) time.Duration {
	d := c.rec.EmergencyTime
	if c.rec.Emergency && !c.emergencyFrom.IsZero() && now.After(c.emergencyFrom) {
		d += now.Sub(c.emergencyFrom)
	}
	return d
}

// legTalk is how long the outside leg has been in the call, without the
// talk with an emergency service.
func (c *Call) legTalk(o *legOutside, now time.Time) time.Duration {
	switch {
	case o.Left:
		return o.Talk
	case o.Since.IsZero():
		return 0
	}
	return max(now.Sub(o.Since)-(c.emergencySoFar(now)-o.Emergency), 0)
}

// stopOutside ends the counting of a leg that leaves the call and hands
// its talk to the guard, as outsideEnded does for the call's own.
func (c *Call) stopOutside(l *Leg) {
	o := l.outside
	if o == nil || o.Left || o.Since.IsZero() {
		return
	}
	o.Talk = c.legTalk(o, c.e.now())
	o.Left = true
	c.syncLeg(l)
	if r, _ := c.Routing(); o.Talk > 0 && r != nil && r.Guard != nil {
		r.Guard.OutsideEnded(OutsideLegID(c.ID, l.index), o.For, LiveOutside{Number: o.Number, StartedAt: l.StartedAt, Talk: o.Talk})
	}
}

// OutsideLegID names an outside leg that counts by itself to the call
// guard: the call's id and the leg's position in its record.
func OutsideLegID(callID string, position int) string {
	return callID + "/" + strconv.Itoa(position)
}

// countsOutside reports whether the call is or was an outside call of
// anyone in the call limits.
func (c *Call) countsOutside() bool {
	return c.rec.OutsideFor != "" || slices.ContainsFunc(c.legs, func(l *Leg) bool { return l.outside != nil })
}

// ownOutsideLeft ends the counting of the call's own outside number when
// its leg l leaves and two others talk on (a call of three): its talk so
// far moves to the leg, which holds it as an added one does (#2699). When
// the call ends with it, outsideEnded counts it.
func (c *Call) ownOutsideLeft(l *Leg) {
	if c.ended || c.rec.OutsideFor == "" || c.rec.AnsweredAt.IsZero() || l.Trunk == "" || l.Role == RoleCaller || l.AnsweredAt.IsZero() {
		return
	}
	people := 0
	for _, p := range c.legs {
		if p == l || p.Gone {
			continue
		}
		if p.Trunk != "" && p.Role != RoleCaller && p.outside == nil {
			// Another leg the own number still counts for
			return
		}
		if slices.Contains(c.parties, p) {
			people++
		}
	}
	if people < 2 {
		return
	}
	l.outside = &legOutside{For: c.rec.OutsideFor, Number: c.rec.OutsideNumber, Since: c.rec.AnsweredAt}
	c.rec.OutsideFor, c.rec.OutsideNumber = "", ""
	c.dirty = true
	c.stopOutside(l)
}

// AdmitOutside asks the call guard whether the call may go out to the
// outside number e164 for u now, and counts it for u when it may: the
// call is one of u's outside calls from then on (for the calls at once
// and, through the journal's OutsideFor, the minutes of the day), and an
// answered call ends at the guard's longest duration for u. It returns
// why the guard refuses, or "". An emergency call, a call already
// admitted for the same number (the next trunk after a failover) and a
// call without a guard pass. A forward or a DID that sends a call out
// for a department counts under "department:<id>", one for neither an
// extension nor a department under OutsideNobody.
func (c *Call) AdmitOutside(u Extension, e164 string) string {
	if why := c.outsideRefusal(u, e164, nil); why != "" {
		return why
	}
	key := c.outsideKey(u)
	if c.rec.Emergency || !strings.HasPrefix(e164, "+") || key == "" || (c.rec.OutsideFor == key && c.rec.OutsideNumber == e164) {
		return ""
	}
	c.limitTo(u)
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
// legs count against u's calls at once too, for another one beside them.
func (c *Call) outsideRefusalWith(u Extension, e164 string, except *Call, self bool) string {
	// A call over a bridge to another phone system dials that system's
	// internal number, no number of the phone network: the other system
	// guards its own trunks.
	if c.rec.Emergency || !strings.HasPrefix(e164, "+") {
		return ""
	}
	key := c.outsideKey(u)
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
		if o == c && !self || o == except || o.ended || o.rec.Emergency {
			continue
		}
		if o.rec.OutsideFor == key {
			l := LiveOutside{Number: o.rec.OutsideNumber, StartedAt: o.rec.StartedAt}
			if a := o.rec.AnsweredAt; !a.IsZero() && now.After(a) {
				l.Talk = max(now.Sub(a)-o.rec.EmergencyTime, 0)
			}
			live = append(live, l)
		}
		for _, l := range o.legs {
			if x := l.outside; x != nil && x.For == key && !l.Gone {
				live = append(live, LiveOutside{Number: x.Number, StartedAt: l.StartedAt, Talk: o.legTalk(x, now)})
			}
		}
	}
	who := u
	who.ID = key
	return r.Guard.Admit(who, e164, live)
}

// outsideEnded hands the guard the talk of an outside call that ended, as
// the journal will hold it: without the talk with an emergency service.
func (c *Call) outsideEnded() {
	for _, l := range c.legs {
		c.stopOutside(l)
	}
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
