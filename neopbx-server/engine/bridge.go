package engine

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// A bridge is a trunk to another phone system, most often a second
// NeoPBX server (docs/bridges.md). People dial the other side's internal
// numbers with the bridge's prefix in front; calls from the other side
// reach the internal numbers the bridge exposes, and their caller's
// number gets the prefix, so it can be called back.

// BridgeLink makes a trunk a bridge.
type BridgeLink struct {
	// Prefix is what people dial before a number of the other side. It
	// is taken off before the number goes across, and put before the
	// caller's number of calls from there.
	Prefix string
	// SendPrepend goes before the number that goes across, for another
	// side whose numbers need a lead digit.
	SendPrepend string
	// Exposed lists the internal numbers calls from the other side may
	// reach ("200-299,301"); "" is the numbers of the kinds in
	// bridgeReaches.
	Exposed string
	// LocalID is this server's id. Every call across carries the ids of
	// the servers it passed (BridgePathHeader), so a call that comes back
	// is refused.
	LocalID string
	// Outside lets the other side place calls to outside numbers over this
	// server's lines (#443): off unless an administrator turned it on.
	Outside bool
	// OutsideLimits are the calls at once and the daily minutes of those
	// calls (#2641).
	OutsideLimits CallerLimits
	// MaxHops is how many servers a call may have passed before it is
	// refused; 0 means DefaultBridgeHops.
	MaxHops int
}

// bridgeReaches are the kinds a bridge reaches without a list of
// exposed numbers: the ones people are called at. Paging, intercom,
// voicemail, conference rooms, parking, fax and every kind not listed
// here, also one added later, need their number exposed (#472, #2229).
var bridgeReaches = map[DestinationKind]bool{
	DestinationExtension: true,
	"ring_group":         true,
	"queue":              true,
	"ivr_menu":           true,
	"call_flow":          true,
}

// BridgePathHeader carries the ids of the servers a call passed on its
// way across bridges, oldest first, comma separated.
const BridgePathHeader = "X-NeoPBX-Path"

// DefaultBridgeHops is how many servers a call may pass by default.
const DefaultBridgeHops = 4

// BridgeCallerPrefix starts the key the outside calls from the other side
// of a bridge count under for the limits against toll fraud,
// "bridge:<trunk id>": the bridge counts as one caller of its department.
const BridgeCallerPrefix = "bridge:"

// causeRoutingError is Q.850 cause 25 (exchange routing error), which
// Asterisk sends as 483 Too Many Hops: the answer to a call that went in
// a circle.
const causeRoutingError asterisk.Cause = 25

var (
	reBridgeNumber = regexp.MustCompile(`^[0-9*#]{1,20}$`)
	reServerID     = regexp.MustCompile(`^[a-z0-9]{1,32}$`)
)

// decideBridge routes a number that starts with a bridge's prefix across
// that bridge: the longest prefix wins. ok is false when no bridge's
// prefix fits.
func decideBridge(r *Routing, u Extension, d Decision) (Decision, bool) {
	if r == nil {
		return d, false
	}
	var ids []string
	for id, t := range r.Trunks {
		if t.Bridge != nil && t.Bridge.Prefix != "" && strings.HasPrefix(d.Dialled, t.Bridge.Prefix) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return d, false
	}
	sort.Slice(ids, func(i, j int) bool {
		pi, pj := r.Trunks[ids[i]].Bridge.Prefix, r.Trunks[ids[j]].Bridge.Prefix
		if len(pi) != len(pj) {
			return len(pi) > len(pj)
		}
		return ids[i] < ids[j]
	})
	t := r.Trunks[ids[0]]
	rest := strings.TrimPrefix(d.Dialled, t.Bridge.Prefix)
	if !reBridgeNumber.MatchString(rest) {
		return d, false
	}
	d.Number = t.Bridge.SendPrepend + rest
	c := TrunkChoice{TrunkID: t.ID}
	switch {
	case !t.Enabled:
		c.Skipped = SkipDisabled
	case !t.Outbound:
		c.Skipped = SkipOutboundOff
	case !r.usable(t, u.DepartmentID):
		c.Skipped = SkipNotAssigned
	default:
		// The other side shows the extension's own number with its
		// prefix for this server, so the call can be returned.
		c.Number, c.CallerID, c.CallerIDE164 = d.Number, u.Number, u.Number
	}
	d.Trunks = []TrunkChoice{c}
	d.Kind = DecideNoRoute
	if c.Skipped == "" {
		d.Kind = DecideOutbound
	}
	return d, true
}

// parseBridgePath reads the header's server ids; anything that is no id
// is left out.
func parseBridgePath(v string) []string {
	var out []string
	for _, id := range strings.Split(v, ",") {
		if id = strings.TrimSpace(id); reServerID.MatchString(id) {
			out = append(out, id)
		}
	}
	return out
}

// bridgePathOut is the header a call carries across a bridge: the
// servers it passed and this one.
func (c *Call) bridgePathOut(localID string) string {
	path := append(slices.Clone(c.bridgePath), localID)
	return strings.Join(path, ",")
}

// routeBridgeCall handles a call that came in over a bridge: it refuses
// a call that went in a circle or passed too many servers, a call over
// the limit and a number the bridge does not expose, and sends the call
// to the internal number it is for. The caller's number gets the
// bridge's prefix, so devices show a number they can dial back.
func (e *Engine) routeBridgeCall(c *Call, ch asterisk.Channel, from outsideCaller, t Trunk, routing *Routing) {
	b := t.Bridge
	c.caller.Trunk = t.ID
	c.rec.TrunkID = t.ID
	caller := from.Number
	if from.Hidden {
		caller = "anonymous"
	}
	c.rec.CallerIDReceived = caller
	shown, e164 := "anonymous", ""
	switch {
	case caller == "" || caller == "anonymous":
	case reBridgeNumber.MatchString(caller):
		shown = b.Prefix + caller
	case strings.HasPrefix(caller, "+") && routing.Plan != nil:
		// An outside caller the other side passed on: the form people
		// here dial back through their own trunks.
		if n, ok := routing.Plan.Received(caller, numbering.FormatE164); ok {
			shown, e164 = routing.Plan.Display(n), n
		}
	}
	// sent is an outside caller's number the other side passed on that is no
	// full number
	sent, isSent := "", false
	// The number of an emergency service shows as before, hidden: it may be
	// the service calling back
	service := false
	if n, ok := numbering.SentNumber(from.Number); shown == "anonymous" && routing != nil && routing.Plan != nil && ok {
		if service = routing.emergencySent(n); !service {
			sent, isSent = c.takeSentNumber(from, t, routing)
		}
	}
	c.rec.Anonymous = shown == "anonymous" && !isSent
	if c.rec.Anonymous && caller != "" && caller != "anonymous" {
		// What the other side sent is no number this server can read
		c.hideUnreadableCaller()
	}
	if !isSent {
		c.rec.From = Party{Number: shown, Name: from.Name, TrunkID: t.ID}
		if c.rec.Anonymous {
			c.rec.From.Number = ""
		}
		c.caller.Number = c.rec.From.Number
		c.caller.anonymous = c.rec.Anonymous
		c.caller.e164 = e164
		c.shownNumber = shown
	}
	if !c.rec.Anonymous && !isSent {
		c.Do("set caller id", func(ctx context.Context, p asterisk.Port) error {
			return p.SetVariable(ctx, ch.ID, "CALLERID(num)", shown)
		})
	}
	c.syncLeg(c.caller)

	called, _ := e.calledNumber(c, ch, t)
	c.rec.To = Party{Number: called}
	var raw string
	c.Do("read header", func(ctx context.Context, p asterisk.Port) error {
		var err error
		raw, err = p.Variable(ctx, ch.ID, "PJSIP_HEADER(read,"+BridgePathHeader+")")
		return err
	})
	c.bridgePath = parseBridgePath(raw)
	c.bridgeTrunk = t.ID
	// The other side asks for an outside number in E.164. Every refusal of
	// this server then says "no route", which the other server answers with
	// its next line (Leg.Failover).
	outside := strings.HasPrefix(called, "+")
	stays := outside && routing.staysOffBridges(called)
	if stays {
		// Before anything is published: no live event names it (P86)
		c.helpLineFor(Decision{HelpLine: true})
		c.rec.To = Party{}
	}
	c.publish(LiveCallStarted)

	if !t.Enabled || !t.Inbound {
		c.End(OutcomeNoRoute, EndedBySystem, asterisk.CauseUnallocated)
		return
	}
	if stays {
		// It must leave from where the caller is, over a line there: never
		// from here, also not when outside calls are on
		c.Logger().Error("call over a bridge refused: an emergency number or a help line never comes in over a bridge", "trunk", t.ID)
		c.End(OutcomeBridgeRefused, EndedBySystem, asterisk.CauseNoRoute)
		return
	}
	max := b.MaxHops
	if max <= 0 {
		max = DefaultBridgeHops
	}
	if slices.Contains(c.bridgePath, b.LocalID) || len(c.bridgePath) >= max {
		e.log.Warn("call over a bridge refused: it went in a circle or passed too many servers", "call", c.ID, "trunk", t.ID, "path", raw)
		e.noteTrunkFailure(t.ID, "loop")
		cause := causeRoutingError
		if outside {
			cause = asterisk.CauseNoRoute
		}
		c.End(OutcomeNoRoute, EndedBySystem, cause)
		return
	}
	if t.CallLimit > 0 && e.trunkCalls(t.ID, "") >= t.CallLimit {
		e.noteTrunkFailure(t.ID, "call_limit")
		cause := asterisk.CauseBusy
		if outside {
			// Busy would say the outside number is
			cause = asterisk.CauseCongestion
		}
		c.End(OutcomeBusy, EndedBySystem, cause)
		return
	}
	if outside && b.Outside {
		e.placeForBridge(c, t, routing, caller, from.Withheld, called)
		return
	}
	ctx, cancel := e.command()
	dest, err := e.cfg.Directory.ResolveNumber(ctx, called)
	cancel()
	if err != nil {
		c.End(OutcomeUnknownNumber, EndedBySystem, asterisk.CauseUnallocated)
		return
	}
	// The department of whatever the number reaches: an extension, a ring
	// group, a queue, a menu, a flow (#472)
	dept := ""
	if dest.Kind == DestinationExtension {
		dept = dest.Extension.DepartmentID
	} else if routing != nil {
		dept = routing.Departments[Ref{Kind: dest.Kind, ID: dest.ID}]
	}
	// A bridge limited to departments reaches only their numbers, and
	// any bridge without a list of exposed numbers only the kinds people
	// are called at.
	if !t.reaches(dest.Kind, called, dept) {
		// The other side hears the same as for a number nobody has; the
		// reason stays in this server's call log and log
		c.Logger().Warn("call over a bridge refused: the bridge does not reach this number; add it to the numbers the other side reaches, or check the bridge's departments",
			"trunk", t.ID, "number", e.loggable(called), "kind", dest.Kind, "department", dept)
		c.End(OutcomeBridgeRefused, EndedBySystem, asterisk.CauseUnallocated)
		return
	}
	c.rec.DepartmentID = dept
	c.caller.countOnTrunk(dept)
	c.Trace(TraceIncomingLine, trunkRef(t.ID), TraceTaken)
	mayBeEmergency := (from.Hidden || from.Number == "" || service) && c.emergencyCallBack()
	blocked := isSent && routing.sentBlocked(sent, dept) || !isSent && !from.Unsure && routing.bridgeCallerBlocked(caller, dept)
	if !mayBeEmergency && (blocked || routing.withheldBlockedOverBridge(from.Withheld, dept)) {
		c.Trace(TraceCallerBlock, Ref{}, string(DecideBlocked))
		c.End(OutcomeBlocked, EndedBySystem, asterisk.CauseRejected)
		return
	}
	c.sendTo(Ref{Kind: dest.Kind, ID: dest.ID})
}

// bridgeCallerBlocked reports whether a caller of the other side is
// blocked for a department. An outside caller the other side passed on
// (+...) is read as a number, with anything after it dropped; an internal
// number of the other server is matched as it came, never read as a
// national number ("115" is no short number here) (#1944).
func (r *Routing) bridgeCallerBlocked(caller, dept string) bool {
	if strings.HasPrefix(caller, "+") {
		return r.callerBlocked(caller, caller, numbering.FormatE164, dept)
	}
	if caller == "anonymous" {
		caller = ""
	}
	return r.blocked(caller, "inbound", dept)
}

// withheldBlockedOverBridge is numberBlocked for a caller of the other side
// (bridgeCallerBlocked).
func (r *Routing) withheldBlockedOverBridge(number, dept string) bool {
	if number == "" || strings.HasPrefix(number, "+") {
		return r.numberBlocked(number, numbering.FormatE164, dept)
	}
	return r.blocked(number, "inbound", dept)
}

// staysOffBridges reports whether an outside number never crosses a
// bridge, in either direction: an emergency number or a help line of the
// server's country or of a site's own. The other side would send it to the
// service of its own place.
func (r *Routing) staysOffBridges(e164 string) bool {
	if r == nil || r.Plan == nil {
		return false
	}
	for _, p := range r.plansInUse() {
		if _, ok := p.Emergency(e164); ok {
			return true
		}
		if _, ok := p.HelpLine(e164); ok {
			return true
		}
	}
	return false
}

// withoutBridges is the routing data with every bridge closed for outgoing
// calls, so rules that name one go on to their next line.
func (r *Routing) withoutBridges() *Routing {
	if r == nil {
		return nil
	}
	out := *r
	out.Trunks = maps.Clone(r.Trunks)
	for id, t := range out.Trunks {
		if t.Bridge != nil {
			t.Outbound = false
			out.Trunks[id] = t
		}
	}
	return &out
}

// errOverBridges is dialTrunk's error for an outside call that came in over a
// bridge and would leave over one.
var errOverBridges = errors.New("engine: an outside call over a bridge does not leave over a bridge")

// chainsBridges reports whether the choice would send a call that came in over
// a bridge to an outside number over a bridge again (#2641): the other
// side's calls use this server's lines at most, also when somebody here
// forwards them. An internal number of another server stays reachable, with
// the hop limit.
func (c *Call) chainsBridges(r *Routing, choice TrunkChoice) bool {
	return r != nil && c.caller != nil && c.caller.Trunk != "" && strings.HasPrefix(choice.E164, "+") &&
		r.Trunks[choice.TrunkID].Bridge != nil && r.Trunks[c.caller.Trunk].Bridge != nil
}

// placeForBridge places an outside call the other side of the bridge t asks
// for, over this server's lines (#443), as a call of the bridge's
// department: the outbound rules, block lists, refused ranges, allowed
// countries and the limits against toll fraud apply here, whatever the
// other server allowed, and the call shows a number of this server's line.
// The bridge counts as one caller for the limits and has its own number of
// calls at once and daily minutes. The call never leaves over a bridge.
func (e *Engine) placeForBridge(c *Call, t Trunk, routing *Routing, caller, withheld, called string) {
	limits := t.Bridge.OutsideLimits
	u := Extension{ID: BridgeCallerPrefix + t.ID, Limits: &limits}
	for dept := range t.Departments {
		u.DepartmentID = dept
	}
	c.rec.DepartmentID = u.DepartmentID
	c.caller.countOnTrunk(u.DepartmentID)
	if routing.bridgeCallerBlocked(caller, u.DepartmentID) || routing.withheldBlockedOverBridge(withheld, u.DepartmentID) {
		c.End(OutcomeBlocked, EndedBySystem, asterisk.CauseNoRoute)
		return
	}
	ctx, cancel := e.command()
	d, err := Decide(ctx, e.cfg.Directory, routing.withoutBridges(), u, Device{}, called, c.rec.Anonymous)
	cancel()
	if err != nil {
		e.log.Error("directory failed", "call", c.ID, "number", e.loggable(called), "err", err)
		c.End(OutcomeNoRoute, EndedBySystem, asterisk.CauseNoRoute)
		return
	}
	outcome := OutcomeNoRoute
	switch d.Kind {
	case DecideOutbound:
		if d.HelpLine {
			c.helpLineFor(d)
			c.rec.To = Party{}
			c.End(OutcomeBridgeRefused, EndedBySystem, asterisk.CauseNoRoute)
			return
		}
		c.rec.OutboundRuleID, c.rec.To = d.RuleID, Party{Number: d.Number}
		if reason := c.AdmitOutside(u, d.Number); reason != "" {
			c.Logger().Warn("outside call over a bridge refused by a call limit", "trunk", t.ID, "reason", reason)
			c.traceDecision(d)
			c.Trace(TraceCallLimit, Ref{}, "")
			c.End(OutcomeLimited, EndedBySystem, asterisk.CauseNoRoute)
			return
		}
		c.save()
		c.Enter(newOutboundDial(d, false))
		return
	case DecideBlocked, DecideRefused, DecideCountry:
		outcome = OutcomeBlocked
	case DecideBarred:
		outcome = OutcomeBarred
	case DecideCannotHide:
		outcome = OutcomeCannotHide
	case DecideEmergency, DecideInternal:
		outcome = OutcomeBridgeRefused
	}
	c.rec.OutboundRuleID = d.RuleID
	c.traceDecision(d)
	c.Logger().Warn("outside call over a bridge refused", "trunk", t.ID, "number", e.loggable(called), "why", string(d.Kind))
	c.End(outcome, EndedBySystem, asterisk.CauseNoRoute)
}

// reaches reports whether a call over the bridge t may reach the number
// of a destination of the kind in the department: a number the bridge
// exposes, or without such a list one of the kinds people are called at,
// and in a department the bridge is limited to, when it is.
func (t Trunk) reaches(kind DestinationKind, number, dept string) bool {
	if t.Bridge == nil {
		return true
	}
	if t.Bridge.Exposed != "" && !inExtensions(t.Bridge.Exposed, number) {
		return false
	}
	if t.Bridge.Exposed == "" && !bridgeReaches[kind] {
		return false
	}
	_, inDept := t.Departments[dept]
	return len(t.Departments) == 0 || inDept
}

// ReachesExtension reports whether calls over the bridge t reach the
// extension with the number in the department.
func (t Trunk) ReachesExtension(number, dept string) bool {
	return t.Bridge != nil && t.reaches(DestinationExtension, number, dept)
}

// BridgeReaches reports whether the call may reach the extension with the
// number in the department by dialling it on its way, as in a menu's
// direct dialling (#2529): a call that came in over a bridge reaches only
// what the bridge reaches (routeBridgeCall). A call that came in otherwise
// reaches it. A bridge gone from routing reaches nothing. A call taken
// over after a restart knows its bridge by its caller's trunk.
func (c *Call) BridgeReaches(routing *Routing, number, dept string) bool {
	return c.BridgeReachesKind(routing, DestinationExtension, number, dept)
}

// BridgeReachesKind is BridgeReaches for a number that leads to a
// destination of any kind, such as a call flow's transfer to a number the
// caller typed (#2559): the number must be one the bridge exposes, or of a
// kind people are called at, in a department the bridge is limited to. An
// outside number is no such kind.
func (c *Call) BridgeReachesKind(routing *Routing, kind DestinationKind, number, dept string) bool {
	id := c.bridgeTrunk
	if id == "" && c.caller != nil && c.caller.Trunk != "" && routing != nil {
		if t, ok := routing.Trunks[c.caller.Trunk]; ok && t.Bridge != nil {
			id = t.ID
		}
	}
	if id == "" {
		return true
	}
	if routing == nil {
		return false
	}
	t, ok := routing.Trunks[id]
	if !ok {
		return false
	}
	return t.reaches(kind, number, dept)
}
