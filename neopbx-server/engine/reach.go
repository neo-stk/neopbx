package engine

import (
	"errors"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// This file holds the one rule for which destinations a call may reach.
// In multi-company mode (decision P14) every department is a company of
// its own, and no call crosses from one to another: not a dialled
// internal number, not a forward, not a ring group, paging group or
// intercom call, not a DID, inbound rule, menu key or queue that points
// at a record that moved to another company. The store refuses such
// references when they are saved; this rule holds at call time, for
// references saved before the mode was switched on and for records that
// moved since.

// ForwardRefused is the segment result of a forward the reach rule
// refused: its target lies in another company.
const ForwardRefused = "refused"

// ErrUnreachable is what Destinations.Application returns for a
// destination the call may not reach (Reaches).
var ErrUnreachable = errors.New("engine: the destination lies in another company")

// Reaches reports whether a call of the department from may reach the
// destination to. Outside multi-company mode, and for a call without a
// department (a call from a trunk to its default destination, which only
// a system role sets), every destination is reachable. Otherwise the
// destination must lie in the same department. A destination of a kind
// Departments knows (DepartmentKinds) whose record it does not list is
// not reachable; a kind it does not know at all (an outside number) is
// not checked here, because calls to the outside world meet the trunks'
// assignments and the outbound rules instead.
func (r *Routing) Reaches(from string, to Ref) bool {
	if r == nil || !r.MultiCompany || from == "" || to.IsZero() {
		return true
	}
	if d, ok := r.Departments[to]; ok {
		return d == from
	}
	return !r.DepartmentKinds[to.Kind]
}

// MayReach reports whether the call may reach a destination: in
// multi-company mode only destinations of the call's own department,
// which is the calling extension's, or for a call from outside the
// department of the DID it came in on. When the routing data cannot be
// read the answer is no.
func (c *Call) MayReach(to Ref) bool {
	if c.e == nil {
		// A call no engine runs (a test's own) has no routing data.
		return true
	}
	r, err := c.Routing()
	if err != nil {
		return false
	}
	return r.Reaches(c.rec.DepartmentID, to)
}

// CompanyOf is the department whose own records alone a call may use at a
// record of department dept, such as the announcements a queue plays: dept
// in multi-company mode, "" outside it, where every department's do. When
// the routing data cannot be read it is dept.
func (c *Call) CompanyOf(dept string) string {
	if c.e == nil {
		return ""
	}
	if r, err := c.Routing(); err == nil && (r == nil || !r.MultiCompany) {
		return ""
	}
	return dept
}

// MayReachFrom reports whether the call may go on to a destination that a
// record of department from hands it to (a queue's overflow, a menu's
// key, a route point's fallback): the call's own rule (MayReach) and the
// company of that record. A call without a department of its own, such as
// one a call flow of another department handed over, so stays in the
// company of whatever hands it on.
func (c *Call) MayReachFrom(from string, to Ref) bool {
	if !c.MayReach(to) {
		return false
	}
	if c.e == nil {
		return true
	}
	r, err := c.Routing()
	if err != nil {
		return false
	}
	return r.Reaches(from, to)
}

// MayReachVia is MayReachFrom for the department of the record via (a
// forwarding extension), as the routing data lists it; a record it does
// not list, or none, adds no rule of its own.
func (c *Call) MayReachVia(via, to Ref) bool {
	if via.IsZero() || c.e == nil {
		return c.MayReach(to)
	}
	r, err := c.Routing()
	if err != nil {
		return false
	}
	if r == nil {
		return c.MayReach(to)
	}
	return c.MayReachFrom(r.Departments[via], to)
}

// SendToFrom is SendTo for a record of department from that hands the call
// on: a destination it may not reach (MayReachFrom) gives the call up as
// one that does not resolve (GiveUp, outcome no_route), so a caller the
// menu or route point answered hears why before the end, as a queue's
// caller does.
func (c *Call) SendToFrom(from string, ref Ref) {
	if !c.MayReachFrom(from, ref) {
		c.Logger().Warn("destination lies in another company", "kind", ref.Kind, "id", ref.ID, "from", from)
		c.GiveUp(OutcomeNoRoute, asterisk.CauseNoRoute)
		return
	}
	c.sendTo(ref)
}

// reachRef is the record a dialled internal number leads to, for the
// reach rule: the extension when there is one (an intercom code names
// the extension it calls), else the destination itself.
func reachRef(d Destination) Ref {
	if d.Extension.ID != "" {
		return Ref{Kind: DestinationExtension, ID: d.Extension.ID}
	}
	return Ref{Kind: d.Kind, ID: d.ID}
}
