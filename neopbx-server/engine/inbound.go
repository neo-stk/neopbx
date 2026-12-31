package engine

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

var (
	reSIPUser = regexp.MustCompile(`(?i)sips?:([^@;>]+)@`)
	reTel     = regexp.MustCompile(`(?i)^tel:([^;>,\s]+)((?:;[^>,]*)?)`)
	reContext = regexp.MustCompile(`(?i);phone-context=([^;>,]+)`)
)

// headerNumber reads the user part of a SIP URI in a header value, such as
// "<sip:+493023125000@example.net>;tag=1", or the number of a tel URI
// (RFC 3966), such as "<tel:+49-30-23125000;phone-context=example.net>",
// without its parameters and its visual separators. A local number whose
// phone-context is a global number prefix is that prefix and the number
// ("tel:417;phone-context=+493023125" is +493023125417). RFC 3455 lets
// P-Called-Party-ID carry either (#1346).
func headerNumber(v string) string {
	uri := headerURI(v)
	if m := reSIPUser.FindStringSubmatch(uri); m != nil {
		return m[1]
	}
	if m := reTel.FindStringSubmatch(uri); m != nil {
		plain := strings.NewReplacer("-", "", ".", "", "(", "", ")", "")
		n := plain.Replace(m[1])
		if c := reContext.FindStringSubmatch(m[2]); c != nil && digitsOnly(n) && !strings.HasPrefix(n, "+") {
			if prefix := plain.Replace(c[1]); strings.HasPrefix(prefix, "+") && digitsOnly(prefix) {
				n = prefix + n
			}
		}
		return n
	}
	return strings.TrimSpace(v)
}

// headerURI returns the URI of a header value: what stands in angle
// brackets, else the value without a quoted display name. A display name
// such as "tel:+493023125999" is no number the header names.
func headerURI(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, `"`) {
		for i := 1; i < len(v); i++ {
			if v[i] == '\\' {
				i++
			} else if v[i] == '"' {
				v = v[i+1:]
				break
			}
		}
	}
	if i := strings.IndexByte(v, '<'); i >= 0 {
		v = v[i+1:]
		if j := strings.IndexByte(v, '>'); j >= 0 {
			v = v[:j]
		}
	}
	return strings.TrimSpace(v)
}

// calledNumber reads the number a trunk's call is for, where the provider
// puts it, and notes what each place carried. A call to the registered
// contact ("s", "inbound-calls") names the number in P-Called-Party-ID when
// the provider sends it (RFC 3455), else in To; a trunk's inbound_source
// "to" or "header" is read first. fromContact is set when the number came
// from To because the request named the contact: the provider may put its
// account's name there instead of a number.
func (e *Engine) calledNumber(c *Call, ch asterisk.Channel, t Trunk) (number string, fromContact bool) {
	read := func(name string) string {
		var v string
		c.Do("read header", func(ctx context.Context, p asterisk.Port) error {
			var err error
			v, err = p.Variable(ctx, ch.ID, "PJSIP_HEADER(read,"+name+")")
			return err
		})
		return headerNumber(v)
	}
	pl := CalledPlaces{At: e.now(), Request: ch.Dialplan.Extension, To: read("To"), CalledParty: read(calledPartyHeader)}
	defer func() { e.places.add(t.ID, pl) }()
	switch t.InboundSource {
	case "to":
		if pl.To != "" {
			pl.Used = PlaceTo
			return pl.To, false
		}
	case "header":
		if t.InboundHeader != "" {
			pl.Header = t.InboundHeader
			if strings.EqualFold(t.InboundHeader, calledPartyHeader) {
				pl.HeaderValue = pl.CalledParty
			} else {
				pl.HeaderValue = read(t.InboundHeader)
			}
			if pl.HeaderValue != "" {
				pl.Used = PlaceHeader
				return pl.HeaderValue, false
			}
		}
	}
	n := pl.Request
	if n == "" || n == "s" || !digitsOnly(n) {
		if digitsOnly(pl.CalledParty) {
			pl.Used = PlaceCalledParty
			return pl.CalledParty, false
		}
		if pl.To != "" {
			pl.Used = PlaceTo
			return pl.To, true
		}
	}
	pl.Used = PlaceRequest
	return n, false
}

// digitsOnly reports a number: digits with an optional plus in front.
func digitsOnly(s string) bool {
	d := strings.TrimPrefix(s, "+")
	return d != "" && strings.Trim(d, "0123456789") == ""
}

// routeTrunkCall handles a call that came in from a trunk: it finds the
// DID it is for, refuses blocked callers and calls over the trunk's
// limit, applies the DID's inbound rules and sends the call to its
// destination.
func (e *Engine) routeTrunkCall(c *Call, ch asterisk.Channel) {
	c.rec.Direction = DirectionInbound
	from := c.outsideCaller(ch)
	ctx, cancel := e.command()
	routing, err := e.routing(ctx)
	cancel()
	resource := strings.TrimPrefix(ch.Endpoint(), "PJSIP/")
	id, isTrunk := strings.CutPrefix(resource, TrunkEndpointPrefix)
	if err != nil || routing == nil || routing.Plan == nil || !isTrunk {
		if err != nil {
			e.log.Error("routing data failed", "call", c.ID, "err", err)
		}
		c.End(OutcomeNoRoute, EndedBySystem, asterisk.CauseNoRoute)
		return
	}
	t, ok := routing.Trunks[id]
	if !ok {
		e.log.Warn("call from an unknown trunk", "call", c.ID, "endpoint", ch.Endpoint())
		c.End(OutcomeNoRoute, EndedBySystem, asterisk.CauseNoRoute)
		return
	}
	if t.Bridge != nil {
		e.routeBridgeCall(c, ch, from, t, routing)
		return
	}
	plan := routing.Plan
	c.caller.Trunk = t.ID
	c.rec.TrunkID = t.ID
	c.rec.CallerIDReceived = from.Number
	if from.Hidden {
		c.rec.CallerIDReceived = "anonymous"
	}
	caller, known := plan.Received(from.Number, t.InboundFormat)
	c.rec.Anonymous = !known
	c.rec.From = Party{Number: caller, Name: from.Name, TrunkID: t.ID}
	c.caller.Number = caller
	c.caller.anonymous, c.caller.e164 = !known, caller
	if known {
		c.shownNumber = plan.Display(caller)
		// Devices take the caller's number from this channel: show them
		// the form they can dial back.
		shown := c.shownNumber
		c.Do("set caller id", func(ctx context.Context, p asterisk.Port) error {
			return p.SetVariable(ctx, ch.ID, "CALLERID(num)", shown)
		})
	} else {
		c.shownNumber = "anonymous"
		if from.Number != "" && !strings.EqualFold(from.Number, "anonymous") {
			c.hideUnreadableCaller()
		}
	}
	c.syncLeg(c.caller)

	raw, fromContact := e.calledNumber(c, ch, t)
	called, isNumber := plan.Received(raw, t.InboundFormat)
	if called == "" {
		called = raw
	}
	if fromContact && !isNumber && slices.Contains(t.AccountUsers, raw) {
		// To of a call to the registered contact named the provider
		// account the trunk signs in with: it is no called number to show
		// or to look up. Anything else in To, such as short direct-dial
		// digits, is shown as it came (#1344).
		called = ""
	}
	c.rec.DID = called
	c.rec.To = Party{Number: called}
	did, hasDID := routing.DIDs[called]
	if called == "" {
		did, hasDID = DID{}, false
	}
	if hasDID && did.TrunkID != t.ID {
		// Another trunk's DID counts against that trunk's limits: the call
		// goes to the number's own line below (foreignLine), or, when no
		// call of that one may arrive here, is for a number this trunk
		// does not know.
		did, hasDID = DID{}, false
	}
	// line is whose default destination the call takes, own the one it
	// came in on
	line, own := t, t
	user := ""
	if fromContact {
		user = raw
	}
	// refused says why the call takes no destination: it is another
	// company's, or nothing says whose it is
	refused := ""
	if owner, foreign := routing.foreignLine(t, called, user); foreign {
		of := routing.DIDs[called]
		callBack := e.mayCallBack(routing.companiesOf(owner, of)...)
		if !callBack && !t.SameProvider(owner) {
			// The number's own provider did not send this call (#2708)
			refused = "call for a number another company has at another provider refused"
		} else {
			line = owner
			did, hasDID = of, called != "" && of.TrunkID == owner.ID
			if !hasDID {
				did = DID{}
			}
			e.log.Warn("call for a number of another line goes to that number's own line",
				"call", c.ID, "trunk", t.ID, "number", called, "number_trunk", owner.ID)
			if !isNumber && slices.Contains(owner.AccountUsers, raw) {
				// The account's name is no called number to show, as on its
				// own line
				called = ""
				c.rec.DID, c.rec.To = "", Party{}
			}
			// The emergency service may call back a number the server
			// showed it (#2581): it is never refused, whatever the
			// number's own line takes now. Every other call arrives on
			// that line, with its limits, its switches and its place in
			// the log (#2708)
			if !callBack {
				c.caller.cameOn, t = t.ID, owner
				c.caller.Trunk, c.rec.TrunkID, c.rec.From.TrunkID = t.ID, t.ID, t.ID
				c.syncLeg(c.caller)
			}
		}
	} else if routing.namesNoLine(t, called, raw) && routing.mayBeAnothers(t) && !e.mayCallBack(slices.Collect(maps.Keys(t.Departments))...) {
		// The line's default destination would hand another company's call
		// to this one's (#2708)
		refused = "call for a number and an account no line has refused"
	} else if d, ok := routing.DIDs[called]; ok && called != "" && d.TrunkID != t.ID {
		e.log.Warn("call for a number of another trunk", "call", c.ID, "trunk", t.ID, "number", called, "did_trunk", d.TrunkID)
	}
	c.rec.DepartmentID = did.DepartmentID
	c.lineNames.Number = LineName{Name: did.Name, Show: did.ShowName, DepartmentID: did.DepartmentID}
	// When it came in decides: a call-back that waits in a menu, a queue or
	// a group past the window stays one
	c.caller.calledBack = c.emergencyCallBack()
	if c.caller.calledBack {
		c.lineStays(c.caller)
	}
	if e.emergenciesUnread {
		c.caller.doubted = []string{c.rec.DepartmentID}
	}
	c.publish(LiveCallStarted)

	refuse := t.RefuseCause
	if refuse == 0 {
		refuse = asterisk.CauseUnallocated
	}
	switch {
	case line.ID != own.ID && !routing.anotherCompanys(own, line, did):
		c.Trace(TraceIncomingLine, trunkRef(own.ID), TraceOtherLine)
	case refused != "" || line.ID != t.ID || c.caller.cameOn != "":
		c.Trace(TraceNumber, Ref{}, TraceOtherCompany)
	case hasDID:
		c.Trace(TraceNumber, Ref{}, TraceKnown)
	default:
		c.Trace(TraceNumber, Ref{}, TraceUnknown)
	}
	// The emergency service may call back on a line that takes no other calls, and
	// past the limits below, but not on one that is switched off
	if !t.Enabled || !t.Inbound && !c.caller.calledBack {
		c.Trace(TraceIncomingLine, trunkRef(t.ID), TraceOff)
		c.End(OutcomeNoRoute, EndedBySystem, refuse)
		return
	}
	if refused != "" {
		e.log.Warn(refused, "call", c.ID, "trunk", t.ID, "number", called)
		c.End(OutcomeUnknownNumber, EndedBySystem, refuse)
		return
	}
	if !c.caller.calledBack && t.CallLimit > 0 && e.trunkCalls(t.ID, "") >= t.CallLimit {
		e.noteTrunkFailure(t.ID, "call_limit")
		c.Trace(TraceIncomingLine, trunkRef(t.ID), "call_limit")
		c.End(OutcomeBusy, EndedBySystem, asterisk.CauseBusy)
		return
	}
	if limit := t.Departments[did.DepartmentID]; !c.caller.calledBack && hasDID && limit > 0 && e.trunkCalls(t.ID, did.DepartmentID) >= limit {
		e.noteTrunkFailure(t.ID, "department_call_limit")
		c.Trace(TraceIncomingLine, trunkRef(t.ID), "department_call_limit")
		c.End(OutcomeBusy, EndedBySystem, asterisk.CauseBusy)
		return
	}
	c.caller.countOnTrunk(did.DepartmentID)
	c.Trace(TraceIncomingLine, trunkRef(t.ID), TraceTaken)
	// The emergency service may hide its number when it calls back: neither
	// a block nor the rule for anonymous callers takes that call
	mayBeEmergency := (from.Hidden || from.Number == "") && c.caller.calledBack
	if !mayBeEmergency && (!from.Unsure && routing.callerBlocked(from.Number, caller, t.InboundFormat, did.DepartmentID) ||
		routing.numberBlocked(from.Withheld, t.InboundFormat, did.DepartmentID)) {
		c.Trace(TraceCallerBlock, Ref{}, string(DecideBlocked))
		c.End(OutcomeBlocked, EndedBySystem, asterisk.CauseRejected)
		return
	}
	if known {
		// The name comes in the background; the phones ring meanwhile.
		c.lookUpName(caller, true)
	}
	// A rule's caller pattern reads as a block's does: "030*" and
	// "+4930*" are the same pattern
	dest, rule := routing.inboundDestination(line, did, hasDID, func(pattern string) bool {
		return plan.MatchAnyForm(pattern, caller) && !(mayBeEmergency && pattern == numbering.Anonymous)
	}, c.Hours,
		func(id string) { c.Trace(TraceInboundRule, Ref{Kind: TargetInboundRule, ID: id}, TraceClosedNext) })
	c.rec.InboundRuleID = rule
	if rule != "" {
		c.Trace(TraceInboundRule, Ref{Kind: TargetInboundRule, ID: rule}, TraceUsed)
	}
	if rule == "" && hasDID && did.Destination.IsZero() {
		if x := c.goneExtensionOf(called); x != "" {
			// The number led to the extension the emergency call came from
			// until that was deleted: the person first, then what is left
			next := dest
			dest = Ref{Kind: DestinationExtension, ID: x}
			c.afterGiveUp = func(Outcome) Application {
				if next.IsZero() {
					return nil
				}
				return c.towards(next)
			}
		}
	}
	// A DID listens for fax machines by its own detection; a call for a
	// number no DID knows by the trunk's.
	detect, seconds := line.FaxDetect, line.FaxDetectSeconds
	if hasDID {
		detect, seconds = did.FaxDetect, did.FaxDetectSeconds
	}
	if dest.IsZero() && (hasDID || detect.IsZero()) {
		c.End(OutcomeUnknownNumber, EndedBySystem, refuse)
		return
	}
	if !detect.IsZero() && dest.Kind != DestinationFax {
		// One number for voice and fax: the call is answered, listens for
		// a fax machine and goes to its destination at once, through the
		// same routing as without detection (docs/fax.md). A trunk without
		// a default destination still takes faxes; a call without the tone
		// is then refused once the listening is over.
		if err := c.ListenForFax(detect, seconds); err != nil {
			c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
			return
		}
		c.save()
		if dest.IsZero() {
			c.Enter(&listenOnly{refuse: refuse})
			return
		}
	}
	c.sendTo(dest)
}

// foreignLine is the line a call on line t is for when that is not t: the
// line at t's provider (mateLine) the number (E.164) belongs to, or that signs
// in with the account user, which a call to the registered contact names in
// place of a number. The call goes where that line sends it.
//
// In multi-company mode it is also the line of another company at another
// provider (#2708), whose provider did not send the call: that is refused, and
// never takes t's default destination. A number of t itself, one whose company
// t's default destination belongs to, one of a line of no company and one no
// line has are not foreign there.
func (r *Routing) foreignLine(t Trunk, number, user string) (Trunk, bool) {
	if o, ok := r.mateLine(t, number, user); ok || !r.MultiCompany {
		return o, ok
	}
	if number != "" && !t.HasNumber(number) {
		if d, ok := r.DIDs[number]; ok && d.TrunkID == t.ID {
			return Trunk{}, false
		} else if ok && d.DepartmentID != "" {
			return r.Trunks[d.TrunkID], !r.defaultIsOf(t, map[string]int{d.DepartmentID: 0})
		}
		if o, ok := r.foreignAmong(t, func(o Trunk) bool { return o.HasNumber(number) }); ok {
			return o, true
		}
	}
	if user == "" || slices.Contains(t.AccountUsers, user) {
		return Trunk{}, false
	}
	// Also at a provider that may be t's: the call is refused then, but not
	// when it may be the emergency service calling back
	return r.foreignAmong(t, func(o Trunk) bool {
		return (t.SameProvider(o) || slices.Contains(t.MayBeSame, o.ID)) && slices.Contains(o.AccountUsers, user)
	})
}

// mateLine is the other line at t's provider (Trunk.SameProvider) that has the
// number (E.164), or that signs in with the account user named in its place.
// Asterisk takes such a call for t's by the address both share when it comes
// without the line parameter of the contact registered now: a provider may
// drop that, and when Asterisk ended without signing the line out, the
// provider still calls the old contact until the line has signed in again.
//
// Of several such lines it is the first by its id, in multi-company mode the
// first of t's own company or of none before another company's.
func (r *Routing) mateLine(t Trunk, number, user string) (Trunk, bool) {
	first := func(a, b Trunk) bool {
		if theirs := r.anotherCompanys(t, a, DID{}); theirs != r.anotherCompanys(t, b, DID{}) {
			return !theirs
		}
		return a.ID < b.ID
	}
	mate := func(matches func(Trunk) bool) (found Trunk, ok bool) {
		for id, o := range r.Trunks {
			if id != t.ID && o.Bridge == nil && t.SameProvider(o) && matches(o) && (!ok || first(o, found)) {
				found, ok = o, true
			}
		}
		return found, ok
	}
	if number != "" {
		if d, ok := r.DIDs[number]; ok {
			return mate(func(o Trunk) bool { return o.ID == d.TrunkID && !t.HasNumber(number) })
		}
		if t.HasNumber(number) {
			return Trunk{}, false
		}
		if o, ok := mate(func(o Trunk) bool { return o.HasNumber(number) }); ok {
			return o, true
		}
	}
	if user == "" || slices.Contains(t.AccountUsers, user) {
		return Trunk{}, false
	}
	return mate(func(o Trunk) bool { return slices.Contains(o.AccountUsers, user) })
}

// anotherCompanys reports whether a call for the number did (zero for none
// that is known) of line o is for another company than those of line t.
func (r *Routing) anotherCompanys(t, o Trunk, did DID) bool {
	companies := o.Departments
	if did.DepartmentID != "" {
		companies = map[string]int{did.DepartmentID: 0}
	}
	return r.MultiCompany && len(companies) > 0 && !r.defaultIsOf(t, companies)
}

// namesNoLine reports whether a call on line t names, in multi-company
// mode, neither a number of any line nor the account t or another line at
// its provider signs in with (raw is what stood in place of the number):
// nothing says whose call it is.
func (r *Routing) namesNoLine(t Trunk, number, raw string) bool {
	if !r.MultiCompany || t.HasNumber(number) || slices.Contains(t.AccountUsers, raw) {
		return false
	}
	if _, ok := r.DIDs[number]; ok && number != "" {
		return false
	}
	for _, o := range r.Trunks {
		if o.HasNumber(number) || t.SameProvider(o) && slices.Contains(o.AccountUsers, raw) {
			return false
		}
	}
	return true
}

// mayBeAnothers reports whether a call on line t that names no line may be
// for another company than the one that uses t: several companies share t,
// or one of them has a line at t's provider, so the call may have been
// taken for t's by its address alone. On every other line it is t's own.
func (r *Routing) mayBeAnothers(t Trunk) bool {
	if len(t.Departments) > 1 {
		return true
	}
	for _, o := range r.Trunks {
		if o.ID == t.ID || o.Bridge != nil || !t.SameProvider(o) && !slices.Contains(t.MayBeSame, o.ID) {
			continue
		}
		for d := range o.Departments {
			if _, own := t.Departments[d]; !own {
				return true
			}
		}
	}
	return false
}

// foreignAmong is the line among those that match whose company the call
// on t is for, when t's default destination is none of theirs: the first by
// its id. One line that leaves the call to t is enough to say no.
func (r *Routing) foreignAmong(t Trunk, matches func(Trunk) bool) (Trunk, bool) {
	var found Trunk
	for id, o := range r.Trunks {
		if id == t.ID || !matches(o) {
			continue
		}
		if len(o.Departments) == 0 || r.defaultIsOf(t, o.Departments) {
			return Trunk{}, false
		}
		if found.ID == "" || o.ID < found.ID {
			found = o
		}
	}
	return found, found.ID != ""
}

// defaultIsOf reports whether a call for one of the companies may take
// line t's default destination: t is a line of theirs, and the destination
// is theirs too where it belongs to a company. On a line several companies
// share it may be another one's.
func (r *Routing) defaultIsOf(t Trunk, companies map[string]int) bool {
	shared := false
	for d := range companies {
		if _, ok := t.Departments[d]; ok {
			shared = true
		}
	}
	if to, ok := r.Departments[t.Default]; ok && shared {
		_, shared = companies[to]
	}
	return shared
}

// companiesOf are the companies a number of line o belongs to: its DID's,
// else the line's.
func (r *Routing) companiesOf(o Trunk, did DID) []string {
	if did.DepartmentID != "" {
		return []string{did.DepartmentID}
	}
	return slices.Collect(maps.Keys(o.Departments))
}

// InboundDestination answers where a call from the outside to a number of
// trunk t goes: the DID's inbound rules first (matches says whether the
// caller matches a rule's pattern), then the DID's own destination by its
// office hours, then the trunk's default. hours answers the state of
// office hours and the destination of that state, as Call.Hours does. The
// engine routes every trunk call with it, and the console's incoming
// paths show what it answers (package incoming), so the two never differ.
// A zero Ref means the number refuses the call. rule is the id of the
// inbound rule that picked the destination, "" when none did.
func (r *Routing) InboundDestination(t Trunk, did DID, hasDID bool, matches func(pattern string) bool, hours func(Hours) (HoursState, Ref)) (dest Ref, rule string) {
	return r.inboundDestination(t, did, hasDID, matches, hours, func(string) {})
}

// inboundDestination is InboundDestination; passed hears the id of each rule
// that matched the caller but had no destination for the hours it is.
func (r *Routing) inboundDestination(t Trunk, did DID, hasDID bool, matches func(pattern string) bool, hours func(Hours) (HoursState, Ref), passed func(rule string)) (dest Ref, rule string) {
	dest = t.Default
	if !hasDID {
		return dest, ""
	}
	for _, x := range r.Inbound {
		if x.DID != did.Number || !matches(x.Pattern) {
			continue
		}
		state, other := hours(x.Hours)
		if state == HoursOpen {
			return x.Destination, x.ID
		}
		if !other.IsZero() {
			return other, x.ID
		}
		passed(x.ID)
	}
	if !did.Destination.IsZero() {
		dest = did.Destination
	}
	if _, other := hours(did.Hours); !other.IsZero() {
		dest = other
	}
	return dest, ""
}

// sendTo sends the call to a destination through the registry.
func (c *Call) sendTo(ref Ref) {
	app := c.towards(ref)
	if app == nil {
		c.End(OutcomeNoRoute, EndedBySystem, asterisk.CauseNoRoute)
		return
	}
	c.save()
	c.Enter(app)
}

// towards is the application of a destination the call goes to now, nil when
// it does not resolve.
func (c *Call) towards(ref Ref) Application {
	c.Trace(TraceDestination, ref, "")
	app, err := c.e.dests.Application(c, ref)
	if err != nil || app == nil {
		c.Logger().Warn("destination does not resolve", "kind", ref.Kind, "id", ref.ID, "err", err)
		return nil
	}
	c.dest = Destination{Kind: ref.Kind, ID: ref.ID}
	if ref.Kind == DestinationExtension {
		ctx, cancel := c.e.command()
		if u, err := c.Directory().Extension(ctx, ref.ID); err == nil {
			c.dest.Extension, c.dest.Number = u, u.Number
			c.rec.To.ExtensionID, c.rec.To.Extension, c.rec.To.Name = u.ID, u.Number, u.Name
			if c.rec.DepartmentID == "" {
				c.rec.DepartmentID = u.DepartmentID
			}
		}
		cancel()
	}
	return app
}

// hideUnreadableCaller shows a caller number the engine cannot read as
// anonymous, on the phones and in the call's record and webhooks: a block
// cannot see such a number, so nobody is shown it either (#1944). The
// block check reads the number as it came.
func (c *Call) hideUnreadableCaller() {
	c.rec.CallerIDReceived = "anonymous"
	c.hide(c.caller)
}
