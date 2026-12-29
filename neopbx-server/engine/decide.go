package engine

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// DecisionKind says what the engine does with a dialled number.
type DecisionKind string

// The kinds of decision.
const (
	// DecideInternal: the number is an internal number.
	DecideInternal DecisionKind = "internal"
	// DecideOutbound: the number goes out through the listed trunks.
	DecideOutbound DecisionKind = "outbound"
	// DecideEmergency: an emergency number; it goes out whatever else
	// holds.
	DecideEmergency DecisionKind = "emergency"
	// DecideBlocked: the number is on a block list.
	DecideBlocked DecisionKind = "blocked"
	// DecideRefused: the number lies in a refused range.
	DecideRefused DecisionKind = "refused"
	// DecideBarred: the extension may not call such numbers.
	DecideBarred DecisionKind = "barred"
	// DecideNoRoute: no outbound rule takes the number, or none of its
	// trunks may be used.
	DecideNoRoute DecisionKind = "no_route"
	// DecideCannotHide: the call is to go out with the number hidden, and
	// no line that would take it has a way to hide it (Trunk.HideMode,
	// P161 (2)).
	DecideCannotHide DecisionKind = "cannot_hide"
	// DecideUnknown: the number is neither internal nor a phone number.
	DecideUnknown DecisionKind = "unknown_number"
)

// The reasons a trunk of a rule is not tried.
const (
	SkipDisabled    = "disabled"
	SkipOutboundOff = "outbound_off"
	SkipNotAssigned = "not_assigned"
	SkipUnknown     = "unknown_trunk"
	// SkipCannotHide: the call is hidden and the line's provider has no
	// way to hide a number (HideNone).
	SkipCannotHide = "cannot_hide"
	// SkipHelpLine: the number is a help line or an emergency number, and
	// the route is a bridge, which takes neither (#1827, #443).
	SkipHelpLine = "help_line"
)

// TrunkChoice is one trunk a call would try, in order.
type TrunkChoice struct {
	TrunkID string
	// Number is the dialled number as this trunk's provider wants it.
	Number string
	// CallerID is the caller's number as presented on this trunk, in
	// the provider's format. An anonymous call carries it too, restricted.
	CallerID string
	// CallerIDE164 is the same number in E.164.
	CallerIDE164 string
	// ShownE164 is the number the call shows in place of the line's, "" for
	// none: the caller's on a forwarded call (Call.ShowCaller). The line's
	// CallerID still goes with it for the provider.
	ShownE164 string
	// Skipped says why the trunk is not tried; "" when it is.
	Skipped string
	// For is the extension the call goes out for, E164 the number in
	// E.164 and Emergency set for an emergency call: Call.DialTrunk asks
	// the call guard with them, so every leg that leaves through a trunk
	// meets the same limits (#461).
	For       Extension
	E164      string
	Emergency bool
	// LastResort marks a trunk of an emergency call that only another
	// company may use (multi-company mode): it is tried after every trunk
	// the caller's company may use, and the emergency service may see its
	// number (decision P71).
	LastResort bool
	// OutgoingOff marks a trunk of an emergency call whose outgoing calls
	// are off and that nobody chose for emergency calls: it is tried only
	// after every trunk with outgoing calls on (#1997).
	OutgoingOff bool
	// MobileOf is the extension whose own mobile the leg rings ("my
	// mobile"): flows, voicemail and webhooks name that extension as the
	// party, never the private number (Call.LineCaller).
	MobileOf Extension
	// Second dials the line's second server (Trunk.Second) instead of its
	// first; OutboundDial and Call.Servers set it.
	Second bool
	// each is set once the line's servers are choices of their own
	// (Call.Servers).
	each bool
	// Location is the civic address the call carries, as Asterisk's
	// geolocation takes it (onsite.Location.CivicAddress), "" for none;
	// OutboundDial sets it on an emergency call. noLocation marks the attempt
	// after one the provider refused with it.
	Location   string
	noLocation bool
	// added marks the leg of a party being added to a call: it counts in
	// the call limits by itself (legOutside), and helpLine keeps its number
	// out of everything while the call is not one to a help line yet.
	// transferred marks the leg of a blind transfer's target: it counts by
	// itself too, from its answer on, so the talk before the transfer stays
	// what it was (#2709).
	added, transferred, helpLine bool
	// last marks the last hop of an emergency call (DialTrunk).
	last bool
	// waited marks a hop of an emergency call that has its turn again after the short
	// first round, with its whole ring time (OutboundDial.owe); silent says that it was
	// dialled in that round and said nothing, not that Asterisk refused it, and turn is
	// its place in the route. rang says that it rang when it was left. byAddress dials the
	// server's address, which Asterisk does not refuse for a check without an answer, and
	// atLast says that this is the call's last resort for the hop. sooner marks one that
	// goes before others for a check that was answered (isSooner).
	waited, silent, rang, byAddress, atLast, sooner bool
	turn                                            int
}

// Decision is what happens to a number one extension dials.
type Decision struct {
	Kind DecisionKind
	// Dialled is the number as dialled, without a code that hides or
	// shows the caller's number, URI parameters, tones or a send key
	// (numbering.SplitDialled).
	Dialled string
	// Tones are sent to the outside number after it answers, each comma
	// a pause ("+49 30 23125000,,5"). An emergency call and a call that
	// stays inside NeoPBX have none.
	Tones string
	// Number is the E.164 number, or the emergency number that goes out.
	Number string
	// Destination is set for an internal number.
	Destination Destination
	// RuleID is the outbound rule that took the number.
	RuleID    string
	Anonymous bool
	// HelpLine is set when the number is a help line of the country
	// (numbering.Plan.HelpLine): the call that goes there keeps the
	// number nowhere (helpline.go).
	HelpLine bool
	// Trunks are tried in order, skipping those with a reason.
	Trunks []TrunkChoice
	// PassedRules are the rules that matched the number before the one
	// named here but could use none of their trunks, each with the reason
	// every trunk was skipped: a hidden call on a rule whose lines cannot
	// hide goes on to a later rule, and the dry run shows that (P161a (2)).
	PassedRules []PassedRule
}

// PassedRule is a matching rule none of whose trunks a call could use.
type PassedRule struct {
	RuleID string
	Trunks []TrunkChoice
}

// Decide works out what happens when u dials a number from dev, for a call
// the phone system places for the extension: a forward, Send elsewhere, a
// transfer's new leg, a queue callback, a flow's call, a fax. anonymous
// asks to hide the caller's number for this call; an anonymous prefix of
// the country or 3GPP's #31# does the same. The extension's own setting
// (Extension.HideNumber) does not apply: such a call shows what it showed
// before (P161 (1)). URI parameters, tones after a comma and a phone's
// send key are read as numbering.SplitDialled reads them. What only shows
// when the call is placed (a trunk's registration, its call limit, a
// provider that fails) is up to the engine.
func Decide(ctx context.Context, dir Directory, r *Routing, u Extension, dev Device, dialled string, anonymous bool) (Decision, error) {
	return decide(ctx, dir, r, u, dev, dialled, anonymous, false)
}

// DecideOwn is Decide for a call the person places themselves: from their
// phone, the apps, the dial pad, their own click to call. An extension
// that hides its number (Extension.HideNumber) hides it on every such
// outside call; *31# shows it for one call unless anonymous asks to hide
// it. The engine routes every such call with it, and the API answers its
// dry run with it, so both agree.
func DecideOwn(ctx context.Context, dir Directory, r *Routing, u Extension, dev Device, dialled string, anonymous bool) (Decision, error) {
	return decide(ctx, dir, r, u, dev, dialled, anonymous, true)
}

func decide(ctx context.Context, dir Directory, r *Routing, u Extension, dev Device, dialled string, anonymous, own bool) (Decision, error) {
	number, tones, tonesOK := numbering.SplitDialled(dialled)
	// Extensions and rules read the number without its separators, as
	// the apps send it: " 202" and "(202" are extension 202, and a rule
	// for 0 takes " 030 23125100" (#1971)
	number = numbering.WithoutSeparators(number)
	d := Decision{Dialled: number, Anonymous: anonymous}
	// shown: *31# asks to show the number on this call
	shown := false
	// site is the plan of the country of the device's site when the number
	// is one of its help lines, siteHelp the help line in E.164 (#2477)
	var site *numbering.Plan
	siteHelp := ""
	if r != nil && r.Plan != nil {
		if rest, hide, ok := r.Plan.StripPresentation(number); ok {
			// A prefix of digits (France's 3651) can also begin an
			// internal number: the internal number wins.
			if _, err := dir.ResolveNumber(ctx, number); err != nil {
				d.Dialled, d.Anonymous = rest, anonymous || hide
				shown = !hide
			}
		}
		_, d.HelpLine = r.Plan.HelpLine(dialled)
		// Where the phone is decides (P156a): a help line of its site's
		// country is one, also where the server's country has the same
		// number
		var ours bool
		site, siteHelp, ours = r.siteHelpLine(d.Dialled, dev, u.DepartmentID)
		d.HelpLine = d.HelpLine || site != nil
		if ours {
			// The server's area code and rules still apply at a site
			// (P156 (1)): digits its plan reads as one of its own numbers
			// reach that number, still kept nowhere as a help line
			site = nil
		}
		// Emergency numbers come first: from any device, in any state,
		// past every rule, block and barring, whatever follows them. The
		// forms include those after a code that hides or shows the
		// caller's number, and after the digits an outbound rule takes off
		// (an outside-line 9, P152); the dialled string is matched as the
		// failsafe matches it.
		if n, ok := r.EmergencyNumber(dialled, u.DepartmentID, dev); ok {
			return emergencyDecision(r, u, dev, d, n), nil
		}
		if d.Dialled != number && siteHelp == "" && r.lineNotCode(ctx, dir, number, d.Dialled, u) {
			d.Dialled, d.Anonymous, shown = number, anonymous, false
		}
	}
	if !tonesOK {
		d.Kind = DecideUnknown
		return d, nil
	}
	dest, err := dir.ResolveNumber(ctx, d.Dialled)
	if (dev.Only != "" || own && u.EmergencyOnly) && (err == nil && dest.Kind != dev.Only || errors.Is(err, ErrUnknown)) {
		d.Kind, d.Number = DecideBarred, d.Dialled
		return d, nil
	}
	switch {
	case err == nil:
		// In multi-company mode another company's numbers are numbers
		// this caller does not know.
		if !r.Reaches(u.DepartmentID, reachRef(dest)) {
			d.Kind = DecideUnknown
			return d, nil
		}
		d.Kind, d.Destination, d.Number = DecideInternal, dest, d.Dialled
		return d, nil
	case !errors.Is(err, ErrUnknown):
		return d, err
	}
	if site != nil {
		return siteHelpLineDecision(r, u, dev, d, site, siteHelp, tones, own && u.HideNumber && !shown), nil
	}
	// The other side of a bridge: its prefix and one of its numbers.
	// A help line never goes across a bridge (#1827): of the server's
	// country or the device's, also after an outside line.
	if !d.HelpLine && !r.helpLineAhead(d.Dialled, dev, u.DepartmentID) {
		if bd, ok := decideBridge(r, u, d); ok {
			return bd, nil
		}
	}
	if r == nil || r.Plan == nil {
		d.Kind = DecideUnknown
		return d, nil
	}
	given := strings.HasPrefix(strings.TrimSpace(d.Dialled), "+")
	e164, err := r.Plan.Dialled(d.Dialled, r.AreaCode)
	// As dialled it is no number of the outside world: a rule that takes
	// digits off (an outside-line 9) may still leave one (#2691)
	lineOnly, unknown := err != nil, d
	unknown.Kind = DecideUnknown
	if lineOnly && given {
		return unknown, nil
	}
	d.Number, d.Tones = e164, tones
	d.Kind = DecideNoRoute
	if !d.HelpLine {
		// The number that goes out decides: a form the plan's list does
		// not name can still reach a help line.
		_, d.HelpLine = r.Plan.HelpLine(e164)
	}
	// Rules are written in the form people dial. A number given in E.164
	// (from the API, or dialled with a plus) also matches in the form
	// it is dialled in the server's country: nationally for its own
	// numbers, with the international prefix for the others. Such a number
	// is the number that goes out; a rule's digits to strip and prepend
	// apply to dialled numbers only.
	forms := []string{d.Dialled}
	if given {
		forms = append(forms, r.Plan.Format(e164, numbering.FormatNational))
	}
	// The first rule that matches and has a trunk the caller may use wins.
	// A matching rule whose trunks are all unusable (off, outbound off,
	// another department's) does not end the search; when no rule has a
	// usable trunk the answer names the first one that matched, with the
	// reason each of its trunks is skipped.
	// The extension's own setting counts for outside calls only (inside
	// the phone system its number always shows), and it is decided before
	// any line is chosen, so a line that cannot hide is skipped for it as
	// for #31# (P161a (3)).
	if own && u.HideNumber && !shown {
		d.Anonymous = true
	}
	var first *Decision
	var passed []PassedRule
	for _, rule := range r.Outbound {
		form := ""
		for _, f := range forms {
			if rule.matches(f, u) {
				form = f
				break
			}
		}
		if form == "" || lineOnly && rule.StripDigits <= 0 {
			continue
		}
		try := d
		try.RuleID = rule.ID
		number := e164
		if !given && (rule.StripDigits > 0 || rule.Prepend != "") {
			rewritten := rule.rewrite(form)
			n, err := r.Plan.Dialled(rewritten, r.AreaCode)
			if err != nil {
				if first == nil && !lineOnly {
					first = &try
				}
				continue
			}
			number = n
			try.Number = n
			if !try.HelpLine {
				// A rule that takes an outside-line 9 off "9116123"
				// dials the help line. Digits that read as a help line as
				// dialled stay hidden also when a rule makes another
				// number of them (P86): 0032 116000 with an outside-line
				// 0 in Belgium.
				_, try.HelpLine = r.Plan.HelpLine(n)
			}
			// Only a help line's forms hold a code that hides the number
			// after the outside line ("9#31#116123"): it hides it too.
			if rest, hide, ok := r.Plan.StripPresentation(rewritten); ok && hide {
				if m, err := r.Plan.Dialled(rest, r.AreaCode); err == nil && m == n {
					try.Anonymous = true
				}
			}
		}
		// Barring, blocks and refused ranges look at the number that goes
		// out: a rule that strips an outside-line 0 or prepends a country
		// must not open what they close.
		if k := r.screen(number, u); k != "" {
			try.Kind = k
			return try, nil
		}
		usable := 0
		try.Trunks = nil
		for _, id := range rule.TrunkIDs {
			c := TrunkChoice{TrunkID: id}
			t, ok := r.Trunks[id]
			switch {
			case !ok:
				c.Skipped = SkipUnknown
			case !t.Enabled:
				c.Skipped = SkipDisabled
			case !t.Outbound:
				c.Skipped = SkipOutboundOff
			case !r.usable(t, u.DepartmentID):
				c.Skipped = SkipNotAssigned
			case t.Bridge != nil && (try.HelpLine || r.staysOffBridges(number)):
				c.Skipped = SkipHelpLine
			case t.Bridge != nil:
				// The other side places the call over its own lines, with
				// one of its numbers: it gets the number in E.164, which
				// reads the same in every country, and the extension's
				// number, as on any call across (#443)
				usable++
				c.For, c.E164, c.Number = u, number, number
				c.CallerID, c.CallerIDE164 = u.Number, u.Number
			case try.Anonymous && t.HideMode == HideNone:
				c.Skipped = SkipCannotHide
			default:
				usable++
				c.For, c.E164 = u, number
				c.Number = r.Plan.Format(number, t.DialFormat)
				// An anonymous call still carries the number for the
				// network, marked as not to be shown (Privacy: id).
				if try.HelpLine {
					// A help line sees what it always saw, never a rule's
					// number (#346)
					c.CallerIDE164 = presentedNumber(t, u)
				} else {
					c.CallerIDE164 = r.shownNumber(rule, t, u)
				}
				c.CallerID = r.Plan.Format(c.CallerIDE164, t.CallerIDFormat)
			}
			try.Trunks = append(try.Trunks, c)
		}
		// The line that owns the extension's own number goes first, so a
		// call shows that number where an account has one line per number
		// (#1076); the others keep the rule's order. A rule that says what
		// its calls show keeps its own order.
		if u.OutboundCallerID != "" && (rule.Shown == ShownExtension || try.HelpLine) {
			slices.SortStableFunc(try.Trunks, func(a, b TrunkChoice) int {
				return ownsNumber(b, u) - ownsNumber(a, u)
			})
		}
		if usable > 0 {
			try.Kind = DecideOutbound
			try.PassedRules = passed
			return try, nil
		}
		if len(try.Trunks) > 0 {
			passed = append(passed, PassedRule{RuleID: rule.ID, Trunks: try.Trunks})
		}
		if first == nil {
			first = &try
		}
	}
	if first != nil {
		for _, p := range passed {
			if p.RuleID != first.RuleID {
				first.PassedRules = append(first.PassedRules, p)
			}
		}
		// Every usable trunk of the first rule only lacks a way to hide
		// the number: say so, so the person learns why.
		if first.Kind == DecideNoRoute && cannotHideOnly(first.Trunks) {
			first.Kind = DecideCannotHide
		}
		return *first, nil
	}
	if lineOnly {
		return unknown, nil
	}
	if k := r.screen(e164, u); k != "" {
		d.Kind = k
	}
	return d, nil
}

// throughLine reads a dialled number after the digits the first outbound
// rule for u takes off it (an outside-line 9), "" when the first rule that
// matches takes none off or none leaves a whole number.
func (r *Routing) throughLine(dialled string, u Extension) string {
	if strings.HasPrefix(dialled, "+") {
		return ""
	}
	for _, rule := range r.Outbound {
		if !rule.matches(dialled, u) {
			continue
		}
		if rule.StripDigits <= 0 {
			return ""
		}
		if n, err := r.Plan.Dialled(rule.rewrite(dialled), ""); err == nil {
			return n
		}
	}
	return ""
}

// lineNotCode reports whether digits that begin like a code that hides
// the caller's number are an outside line and a number instead: Spain's 0
// and 676 123 456, not 067 and 6123456 (#2691). The code wins wherever
// what follows it (rest) reaches anything: an internal number, one across a
// bridge, a number, or one after an outside line.
func (r *Routing) lineNotCode(ctx context.Context, dir Directory, dialled, rest string, u Extension) bool {
	if _, err := r.Plan.Dialled(rest, r.AreaCode); err == nil || r.throughLine(rest, u) != "" || r.throughLine(dialled, u) == "" {
		return false
	}
	if _, ok := decideBridge(r, u, Decision{Dialled: rest}); ok {
		return false
	}
	_, err := dir.ResolveNumber(ctx, rest)
	return errors.Is(err, ErrUnknown)
}

// screen says whether u may call an outside number (E.164): "" when it
// may, else barred, blocked or refused.
func (r *Routing) screen(e164 string, u Extension) DecisionKind {
	switch {
	case u.OutboundCalls == OutboundInternal, u.OutboundCalls == OutboundNational && !r.Plan.Domestic(e164):
		return DecideBarred
	case r.blocked(e164, "outbound", u.DepartmentID):
		return DecideBlocked
	case r.refused(e164):
		return DecideRefused
	case r.Guard != nil && !r.Guard.CountryAllowed(u, e164):
		return DecideCountry
	}
	return ""
}

// presentedNumber is the number an outside call of u presents on t: the
// extension's own outbound caller ID when it is one of the trunk's numbers,
// else the trunk's main number.
// ownsNumber is 1 for a usable trunk that shows the extension's own
// outbound caller ID, else 0.
func ownsNumber(c TrunkChoice, u Extension) int {
	if c.Skipped == "" && c.CallerIDE164 != "" && c.CallerIDE164 == u.OutboundCallerID {
		return 1
	}
	return 0
}

func presentedNumber(t Trunk, u Extension) string {
	if u.OutboundCallerID != "" {
		if u.OutboundCallerID == t.MainNumber {
			return u.OutboundCallerID
		}
		for _, n := range t.Numbers {
			if n == u.OutboundCallerID {
				return n
			}
		}
	}
	return t.MainNumber
}

// emergencyDecision routes an emergency number over the trunks of
// EmergencyOrder, with the emergency caller ID of the device, else the
// extension, else the department, else the server. It is never
// anonymous.
func emergencyDecision(r *Routing, u Extension, dev Device, d Decision, number string) Decision {
	d.Kind, d.Number, d.Anonymous = DecideEmergency, number, false
	d.Trunks = r.EmergencyTrunks(u, dev, number)
	return d
}

// EmergencyCallerID is the number (E.164) an emergency call of u from
// dev shows on every trunk: the device's emergency caller ID, else the
// extension's, else the site's the device is at (#1859), else its
// department's, else the server's; "" when none is set and each trunk
// shows its own main number. A device at a site with its own country
// (P156) never shows the server's: the head office's number would send
// the emergency service to the wrong address, so without a site or
// department number of its own each trunk shows its own.
func (r *Routing) EmergencyCallerID(u Extension, dev Device) string {
	id, _ := r.EmergencyCallerIDSource(u, dev)
	return id
}

// The sources of an emergency caller ID (EmergencyCallerIDSource).
const (
	CallerIDFromDevice     = "device"
	CallerIDFromExtension  = "extension"
	CallerIDFromSite       = "site"
	CallerIDFromDepartment = "department"
	CallerIDFromServer     = "server"
)

// EmergencyCallerIDSource is EmergencyCallerID with where the number
// comes from: one of the CallerIDFrom kinds, "" when no number is set.
func (r *Routing) EmergencyCallerIDSource(u Extension, dev Device) (string, string) {
	if dev.EmergencyCallerID != "" {
		return dev.EmergencyCallerID, CallerIDFromDevice
	}
	if r.siteCountry(dev) {
		// Where the phone is decides (P156a): the extension's number only
		// when it belongs to the site's department, else the site's, else
		// the department's own, else each trunk's.
		dept := r.EmergencyDepartment(u, dev)
		if u.EmergencyCallerID != "" && u.DepartmentID == dept {
			return u.EmergencyCallerID, CallerIDFromExtension
		}
		if dev.AtSite && dev.SiteEmergencyCallerID != "" {
			return dev.SiteEmergencyCallerID, CallerIDFromSite
		}
		return departmentCallerID(r.DepartmentEmergency[dept].CallerID)
	}
	if dev.AtSite && !r.samePlace(u.DepartmentID, dev.EmergencyDepartment) {
		// A site in the server's country (P156b): someone whose
		// department calls from elsewhere (a line or country of its own)
		// shows the site's number, its department's or the server's.
		if dev.SiteEmergencyCallerID != "" {
			return dev.SiteEmergencyCallerID, CallerIDFromSite
		}
		return r.routeCallerID(dev.EmergencyDepartment)
	}
	if u.EmergencyCallerID != "" {
		return u.EmergencyCallerID, CallerIDFromExtension
	}
	if dev.AtSite && dev.SiteEmergencyCallerID != "" {
		return dev.SiteEmergencyCallerID, CallerIDFromSite
	}
	return r.routeCallerID(u.DepartmentID)
}

// routeCallerID is the caller ID of a department's emergency route with
// where it comes from: its own, else the server's.
func (r *Routing) routeCallerID(department string) (string, string) {
	if d, ok := r.DepartmentEmergency[department]; ok && d.CallerID != "" {
		return d.CallerID, CallerIDFromDepartment
	}
	if r.Emergency.CallerID != "" {
		return r.Emergency.CallerID, CallerIDFromServer
	}
	return "", ""
}

func departmentCallerID(id string) (string, string) {
	if id == "" {
		return "", ""
	}
	return id, CallerIDFromDepartment
}

// samePlace reports whether an extension of the department calls from
// the place of a site of the department site ("" for a site of no
// department): the same department, or a department with neither an
// emergency line nor a country of its own at a site of no department,
// whose calls go out as the head office's do anyway.
func (r *Routing) samePlace(department, site string) bool {
	if department == site {
		return true
	}
	return site == "" && r.DepartmentEmergency[department].TrunkID == "" && r.DepartmentCountry[department] == ""
}

// DepartmentDevice is a device of the department at no site: it has the
// department's country, if any (P156a). The Emergency calls page says
// what a department's calls do with it.
func (r *Routing) DepartmentDevice(department string) Device {
	if c := r.DepartmentCountry[department]; c != "" {
		return Device{Country: c, EmergencyDepartment: department}
	}
	return Device{}
}

// siteCountry reports whether the device has another country than the
// server's (P156a).
func (r *Routing) siteCountry(dev Device) bool {
	return dev.Country != "" && r.Plan != nil && dev.Country != r.Plan.Country
}

// EmergencyDepartment is the department whose emergency line an emergency
// call of u from dev takes: at a site the site's department, "" (the
// server's line) for a site of no department, whoever's extension is on
// the device (P156b); at no site the department whose country the device
// has, else the extension's.
func (r *Routing) EmergencyDepartment(u Extension, dev Device) string {
	if dev.AtSite {
		return dev.EmergencyDepartment
	}
	if r.siteCountry(dev) && dev.EmergencyDepartment != "" {
		return dev.EmergencyDepartment
	}
	return u.DepartmentID
}

// EmergencyTrunks is the trunks an emergency call of u from dev to number
// tries, in order, each with the caller ID it shows there. Decide routes
// every emergency call with it, and the Emergency calls page says what
// such a call does with it (package lines), so both agree.
func (r *Routing) EmergencyTrunks(u Extension, dev Device, number string) []TrunkChoice {
	callerID := r.EmergencyCallerID(u, dev)
	dept := r.EmergencyDepartment(u, dev)
	var out []TrunkChoice
	for _, id := range r.EmergencyOrder(dept) {
		t := r.Trunks[id]
		cid := callerID
		if cid == "" {
			cid = t.MainNumber
		}
		c := TrunkChoice{TrunkID: id, Number: number, CallerIDE164: cid, For: u, E164: number, Emergency: true,
			LastResort: r.lastResort(dept, id), OutgoingOff: r.outgoingOff(dept, id)}
		if p := r.EmergencyPlan(dev.Country, dept, id); p != nil {
			c.CallerID = p.Format(cid, t.CallerIDFormat)
		}
		out = append(out, c)
	}
	return out
}

// EmergencyPlan is the number plan the caller ID of an emergency call is written
// with on a trunk: that of the country of the caller's place on the emergency line of
// the department there, a line in that country, as for a help line of the country
// (siteHelpLineDecision, #2525); the server's on every other trunk, also on the
// server's own emergency line when the department chose that one.
func (r *Routing) EmergencyPlan(country, department, trunkID string) *numbering.Plan {
	if r.siteCountry(Device{Country: country}) && trunkID != "" && r.DepartmentEmergency[department].TrunkID == trunkID &&
		trunkID != r.Emergency.TrunkID {
		if p, err := numbering.Get(country); err == nil {
			return p
		}
	}
	return r.Plan
}

// EmergencyOrder is the trunks an emergency call of a department tries,
// in order: the department's emergency trunk, then the server's, then
// every other trunk that is on, those that can carry the caller ID before
// those that cannot (Trunk.HidesCallerID, decision P42). In multi-company
// mode the other trunks come in three groups, each in that order: the
// trunks the department's company may use, the trunks no company is
// assigned to, and last the trunks of other companies (decision P71).
// Trunks with outgoing calls off come after all of those, in the same
// groups, as a last resort (#1997); a chosen emergency trunk keeps its
// place first. Every trunk that is on is in the order once, so an
// emergency call has every way out. A bridge is never one. Department ""
// is the server's route.
func (r *Routing) EmergencyOrder(department string) []string {
	route := r.emergencyRoute(department)
	var out []string
	seen := map[string]bool{}
	add := func(id string) {
		t, ok := r.Trunks[id]
		// A bridge leads to another phone system, which routes emergency
		// calls from its own place; it is never an emergency route.
		if id == "" || seen[id] || !ok || !t.Enabled || t.Bridge != nil {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	add(route.TrunkID)
	add(r.Emergency.TrunkID)
	ids := sortedKeys(r.Trunks)
	groups := []func(Trunk) bool{func(Trunk) bool { return true }}
	if r.MultiCompany {
		groups = []func(Trunk) bool{
			func(t Trunk) bool { return r.usable(t, department) },
			func(t Trunk) bool { return len(t.Departments) == 0 },
			func(Trunk) bool { return true },
		}
	}
	for _, outbound := range []bool{true, false} {
		for _, in := range groups {
			for _, id := range ids {
				if t := r.Trunks[id]; t.Outbound == outbound && in(t) && !t.HidesCallerID {
					add(id)
				}
			}
			for _, id := range ids {
				if t := r.Trunks[id]; t.Outbound == outbound && in(t) {
					add(id)
				}
			}
		}
	}
	return out
}

// EmergencyChosen is the trunks an admin chose for the emergency calls of
// a department: its own emergency trunk and the server's.
func (r *Routing) EmergencyChosen(department string) map[string]bool {
	out := map[string]bool{}
	for _, id := range []string{r.emergencyRoute(department).TrunkID, r.Emergency.TrunkID} {
		if id != "" {
			out[id] = true
		}
	}
	return out
}

// lastResort reports whether an emergency call of a department takes a
// trunk only as a last resort: in multi-company mode, a trunk nobody chose
// for emergency calls that only other companies may use.
func (r *Routing) lastResort(department, trunkID string) bool {
	t := r.Trunks[trunkID]
	if !r.MultiCompany || len(t.Departments) == 0 || r.usable(t, department) {
		return false
	}
	return !r.EmergencyChosen(department)[trunkID]
}

// outgoingOff reports whether an emergency call of a department takes a
// trunk only after every trunk with outgoing calls on: one nobody chose
// for emergency calls whose outgoing calls are off (#1997).
func (r *Routing) outgoingOff(department, trunkID string) bool {
	return !r.Trunks[trunkID].Outbound && !r.EmergencyChosen(department)[trunkID]
}

// cannotHideOnly reports whether every trunk of a rule was skipped and at
// least one of them only because it cannot hide the number.
func cannotHideOnly(trunks []TrunkChoice) bool {
	hide := false
	for _, c := range trunks {
		switch c.Skipped {
		case SkipCannotHide:
			hide = true
		case "":
			return false
		}
	}
	return hide
}

// helpLineAhead reports whether a dialled number reads as a help line of
// the server's country or of the device's, as dialled or after an outside
// line's prefix.
func (r *Routing) helpLineAhead(dialled string, dev Device, department string) bool {
	if r == nil || r.Plan == nil {
		return false
	}
	keys := r.outsideLineKeys(dialled, department)
	for _, p := range r.helpLinePlans(dev) {
		for _, k := range keys {
			if _, ok := p.HelpLine(k); ok {
				return true
			}
		}
	}
	return false
}

// outsideLineKeys are a dialled number as it is and after the prefix of
// each outside line of the department.
func (r *Routing) outsideLineKeys(dialled, department string) []string {
	keys := []string{dialled}
	for _, l := range OutsideLines(r.Outbound, department) {
		if l.Digits == 0 && l.Prefix != "" {
			if rest, ok := strings.CutPrefix(dialled, l.Prefix); ok && rest != "" {
				keys = append(keys, rest)
			}
		}
	}
	return keys
}

// siteHelpLine reads a number dialled from dev as a help line of the
// country of the device's site (#2477): as dialled (without the code of the
// server's plan that hides or shows the number, which the help line's forms
// know too) or after an outside line's prefix. It returns that country's
// plan and the help line in E.164; nil when the device has no other country
// or the number is none of its help lines.
//
// ours reports that the server's plan reads the same digits as a number of
// its own, which then wins, as the server's area code and outbound rules
// still apply at a site (P156 (1)). A help line in international form
// (+33, 0033) is never ours. One in national form is ours when the server
// reads it as another number, national, local or abroad: 0561 777447 is a
// poison centre in France and a Kassel number on a German server, and
// Luxembourg's 2060 1060 a Berlin number. A short code (3919, 116 006) is
// ours only when it is a short service number of the server's country.
func (r *Routing) siteHelpLine(dialled string, dev Device, department string) (p *numbering.Plan, e164 string, ours bool) {
	if !r.siteCountry(dev) {
		return nil, "", false
	}
	p, err := numbering.Get(dev.Country)
	if err != nil {
		return nil, "", false
	}
	for _, k := range r.outsideLineKeys(dialled, department) {
		e, ok := p.HelpLine(k)
		if !ok {
			continue
		}
		if e164 == "" {
			e164 = e
		}
		// A code of the site's country that hides the number (3651 in
		// France) is no digit of the number
		if rest, _, ok := p.StripPresentation(k); ok {
			k = rest
		}
		if p.HelpLineShort(e) {
			ours = ours || r.Plan.ShortNumber(numbering.WithoutSeparators(k))
			continue
		}
		own, err := r.Plan.Dialled(k, r.AreaCode)
		switch {
		case err != nil:
		case own == e:
			// The international form: the site's line
			return p, e, false
		default:
			// Any other number the server's plan reads in these digits,
			// its own or one abroad (00241 482121 is Gabon on a German
			// server)
			ours = true
		}
	}
	if e164 == "" {
		return nil, "", false
	}
	return p, e164, ours
}

// siteHelpLineDecision sends a help line of the country of the device's
// site (e164, of plan p) out as a number of that country, over the line
// that siteHelpLineTrunks names: a line in that country, which reaches its
// short codes (#2477). No outbound rule
// rewrites it, no bridge and no line of the server's country takes it, so
// it never becomes a number of the server's country; without such a line
// there is no route. Barring and the block and refused lists hold as for
// any outside call; the guard's list of countries does not, as the site's
// country is the phone's own.
func siteHelpLineDecision(r *Routing, u Extension, dev Device, d Decision, p *numbering.Plan, e164, tones string, hide bool) Decision {
	d.Kind, d.Number, d.Tones, d.HelpLine = DecideNoRoute, e164, tones, true
	d.Anonymous = d.Anonymous || hide
	// A code of the site's country that hides the number ("3651" in
	// France) hides it on this call too
	if rest, h, ok := p.StripPresentation(d.Dialled); ok {
		d.Dialled, d.Anonymous = rest, d.Anonymous || h
	}
	switch {
	case u.OutboundCalls == OutboundInternal:
		d.Kind = DecideBarred
		return d
	case r.blocked(e164, "outbound", u.DepartmentID):
		d.Kind = DecideBlocked
		return d
	case r.refused(e164):
		d.Kind = DecideRefused
		return d
	}
	usable := 0
	for _, id := range r.siteHelpLineTrunks(u, dev, p) {
		t := r.Trunks[id]
		c := TrunkChoice{TrunkID: id}
		switch {
		case !t.Enabled:
			c.Skipped = SkipDisabled
		case !t.Outbound:
			c.Skipped = SkipOutboundOff
		case d.Anonymous && t.HideMode == HideNone:
			c.Skipped = SkipCannotHide
		default:
			usable++
			c.For, c.E164 = u, e164
			c.Number = p.Format(e164, t.DialFormat)
			c.CallerIDE164 = presentedNumber(t, u)
			c.CallerID = p.Format(c.CallerIDE164, t.CallerIDFormat)
		}
		d.Trunks = append(d.Trunks, c)
	}
	switch {
	case usable > 0:
		d.Kind = DecideOutbound
	case cannotHideOnly(d.Trunks):
		d.Kind = DecideCannotHide
	}
	return d
}

// siteHelpLineTrunks are the lines a help line of the country of dev's site
// (plan p) may take, in order: the one the site's emergency calls take. In
// multi-company mode somebody at a hot desk of another company's site stays on
// their own company's lines in that country (#2526): the one of its emergency
// calls there, then the others whose main number is one of that country. Never
// a bridge.
func (r *Routing) siteHelpLineTrunks(u Extension, dev Device, p *numbering.Plan) []string {
	dept := r.EmergencyDepartment(u, dev)
	var ids, out []string
	if !r.MultiCompany || dept == u.DepartmentID {
		ids = []string{r.DepartmentEmergency[dept].TrunkID}
	} else {
		own := func(id string) bool { t, ok := r.Trunks[id]; return ok && r.usable(t, u.DepartmentID) }
		if id := r.DepartmentEmergency[u.DepartmentID].TrunkID; r.DepartmentCountry[u.DepartmentID] == dev.Country && own(id) {
			ids = append(ids, id)
		}
		for _, id := range sortedKeys(r.Trunks) {
			if own(id) && !slices.Contains(ids, id) && strings.HasPrefix(r.Trunks[id].MainNumber, "+"+p.CountryCode) {
				ids = append(ids, id)
			}
		}
	}
	for _, id := range ids {
		if t, ok := r.Trunks[id]; ok && t.Bridge == nil {
			out = append(out, id)
		}
	}
	return out
}
