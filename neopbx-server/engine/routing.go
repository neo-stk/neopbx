package engine

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Ref is a typed reference to where a call goes, {kind, id}: an
// extension now; ring groups, queues, IVR menus, voicemail, external
// numbers and other rules later. DIDs, inbound rules, a trunk's default
// destination and every later feature point at a destination this way.
type Ref struct {
	Kind DestinationKind
	ID   string
}

// IsZero reports an empty reference.
func (r Ref) IsZero() bool { return r.Kind == "" && r.ID == "" }

// TrunkEndpointPrefix starts the PJSIP endpoint name of every trunk
// (decision P8).
const TrunkEndpointPrefix = "trk-"

// Trunk is a connection to a provider as the engine routes calls over it.
type Trunk struct {
	ID       string
	Name     string
	Enabled  bool
	Inbound  bool
	Outbound bool
	// Connects: calls go to the provider over TCP or TLS, which open a connection
	// first, so its first word may take longer.
	Connects bool
	// Address and SecondAddress are the SIP addresses of the line's servers
	// (astconf.Trunk.Address): an emergency call can go there when Asterisk refuses
	// the line for a check without an answer.
	Address, SecondAddress string
	// CallLimit is how many calls the trunk carries at once, inbound and
	// outbound together; 0 for no limit.
	CallLimit int
	// Departments may use the trunk, each with its own limit (0 for none
	// of its own). In single-company mode a trunk without any department
	// is open to every department.
	Departments map[string]int
	// MainNumber (E.164) is presented when the extension's own number may
	// not be.
	MainNumber string
	// Numbers are the DIDs (E.164) the trunk may present as caller ID.
	Numbers []string
	// Domain is the SIP domain of identity headers the engine writes.
	Domain string
	// Servers are the hosts, addresses and networks the provider's calls
	// come from: its servers, their proxies and the extra addresses.
	Servers []string
	// SameAs are the lines at the same provider under other host names
	// (#2728). MayBeSame are those that were and whose names lead to
	// different addresses now, or to none, and every other line while this
	// one's own names had no answer yet: no call crosses between them, and
	// none that names no line counts as this one's own.
	SameAs, MayBeSame []string
	// NetworkHeader is the header that carries the caller's number for
	// the network: "pai" (Asterisk's send_pai), "ppi" (the engine adds
	// P-Preferred-Identity) or "" (From only).
	NetworkHeader string
	// CallerIDFormat, DialFormat and InboundFormat are how the provider
	// writes the caller's number, dialled numbers and the numbers it
	// sends.
	CallerIDFormat numbering.Format
	DialFormat     numbering.Format
	InboundFormat  numbering.Format
	// InboundSource is where the called number arrives: "request_uri",
	// "to" or "header" (InboundHeader names it).
	InboundSource string
	InboundHeader string
	// HidesCallerID is true when the trunk sets the From user to its own
	// login and sends no P-Asserted-Identity (from_user without send_pai):
	// the provider sees the trunk's number whatever caller ID a call asks
	// for. Emergency calls try such a trunk after the others (decision
	// P42).
	HidesCallerID bool
	// HideMode is how the line's provider takes a call with the number
	// hidden (P161 (2)): HideAnonymousFrom ("", the default) an anonymous
	// From, as Asterisk sends it; HidePrivacy the real number in From with
	// "Privacy: id"; HideNone no way at all, so a hidden call does not use
	// the line.
	HideMode string
	// ForeignNumbers: the provider lets a call show a number that is not the
	// line's (CLIP no screening), so a forwarded call may show its caller's
	// (Call.ShowCaller, #3188). False for a line that signs its calls with a
	// fixed user in From, unless ForeignFrom is set, and for a bridge.
	// ForeignDiversion: such a call also names the line's number in Diversion.
	ForeignNumbers, ForeignDiversion bool
	// ForeignFrom is the user such a call names in From where the provider
	// takes only the line's own there: the number shown then goes in the
	// display name and both identity headers. "" puts it in From itself.
	ForeignFrom string
	// HidesOnPrivacy says the line's template names "Privacy: id" as the
	// provider's way to hide a number. Only then does a hidden call carry
	// the real number in P-Preferred-Identity, marked private; a line
	// whose template says nothing about hiding sends what it always did,
	// an anonymous From and no such header (P161a (1)). P-Asserted-Identity
	// lines get the header and Privacy: id from Asterisk either way.
	HidesOnPrivacy bool
	// Default is where calls to a number of the trunk that no DID knows
	// go; empty refuses them with RefuseCause (default 1, unallocated,
	// which Asterisk sends as 404).
	Default     Ref
	RefuseCause asterisk.Cause
	// AccountUsers are the user names the trunk signs in and registers
	// with (login, digest user, From user, contact user). A provider that
	// calls the registered contact may put one of them in To, where it is
	// no called number.
	AccountUsers []string
	// FaxDetect, when set, listens for a fax machine on the trunk's calls
	// for a number no DID of the trunk knows and sends those to this fax
	// destination, else to Default, for FaxDetectSeconds (zero means
	// five). A DID's own detection is the DID's (docs/fax.md).
	FaxDetect        Ref
	FaxDetectSeconds int
	// Bridge makes the trunk a bridge to another phone system (bridge.go);
	// nil for a provider's trunk.
	Bridge *BridgeLink
	// Second says the line has a second server (#213): an outside call
	// the first server could not take, or one while the first is not
	// registered, goes there before the next line.
	Second bool
	// SendsLocation says the provider takes the caller's address, floor and
	// room with an emergency call (#2696): such a call goes out through the
	// line's own endpoint for it first (LocationSuffix).
	SendsLocation bool
}

// Resource is the trunk's PJSIP endpoint name.
func (t Trunk) Resource() string { return TrunkEndpointPrefix + t.ID }

// ForeignEndpointPrefix starts the name of the endpoint a call takes that shows
// its caller's number on a line with P-Asserted-Identity
// (astconf.ForeignEndpoint).
const ForeignEndpointPrefix = "fwd-"

// SecondServerSuffix ends the PJSIP endpoint and the registration of a
// line's second server: trk-<id>-2 (#213).
const SecondServerSuffix = "-2"

// LocationSuffix ends the PJSIP endpoint an emergency call with a location
// takes: trk-<id>-loc, and trk-<id>-2-loc at the second server. Asterisk drops
// an endpoint that sends locations when its module for them is not loaded, so
// the line's own endpoint never does (#2696).
const LocationSuffix = "-loc"

// lineOfEndpoint is the line's id in the name of one of its endpoints,
// without TrunkEndpointPrefix.
func lineOfEndpoint(name string) string {
	return strings.TrimSuffix(strings.TrimSuffix(name, LocationSuffix), SecondServerSuffix)
}

// SecondResource is the PJSIP endpoint calls out to the line's second
// server take.
func (t Trunk) SecondResource() string { return t.Resource() + SecondServerSuffix }

// DID is a provider's number, owned by a department, pointing at a
// destination.
type DID struct {
	Number       string
	TrunkID      string
	DepartmentID string
	// Name and ShowName are the number's name and where it goes on the
	// devices that ring for it (LineName).
	Name        string
	ShowName    ShowName
	Destination Ref
	// Hours sends calls elsewhere outside office hours.
	Hours Hours
	// FaxDetect, when set, listens for a fax machine on the DID's calls
	// and sends those to this fax destination (FaxDetect, docs/fax.md),
	// for FaxDetectSeconds (zero means five).
	FaxDetect        Ref
	FaxDetectSeconds int
}

// InboundRule sends calls to a DID whose caller matches Pattern
// (numbering.Match) to Destination. Rules of one DID are tried in order.
// A rule with office hours (Hours.Schedule) sends calls to Destination
// while they are open and to the destination of the state otherwise; a
// state without a destination skips the rule.
type InboundRule struct {
	ID          string
	DID         string
	Pattern     string
	Hours       Hours
	Destination Ref
}

// OutboundRule picks the trunks for a dialled number. The first rule that
// matches wins.
type OutboundRule struct {
	ID string
	// DepartmentID limits the rule to calls from that department; ""
	// applies to all.
	DepartmentID string
	// Prefix and the lengths match the number as dialled.
	Prefix    string
	MinLength int
	MaxLength int
	// Extensions limits the rule to these extension numbers: "200-299,301".
	Extensions string
	// StripDigits are taken off the front of the dialled number and
	// Prepend put before it.
	StripDigits int
	Prepend     string
	// TrunkIDs are tried in order.
	TrunkIDs []string
	// Shown is what the calls the rule takes show (#346): ShownExtension,
	// ShownMain or ShownNumber. CallerID is the number (E.164) of
	// ShownNumber.
	Shown    string
	CallerID string
}

// What the calls of an outbound rule show (OutboundRule.Shown). An
// emergency call and a help line never follow it.
const (
	// ShownExtension: the extension's own number where the line has it,
	// else the line's main number, as without a rule.
	ShownExtension = ""
	// ShownMain: the main number of the line that takes the call.
	ShownMain = "main"
	// ShownNumber: the rule's own number on the line that has it, the main
	// number of any other line.
	ShownNumber = "number"
)

// shownNumber is the number (E.164) a call of u that the rule takes shows
// on the line t: always one of the line's own. A number of another
// department or company (ownsNumber) is not shown for a caller it does not
// belong to, except by a server's rule where all departments are one
// company; the line's main number goes out instead.
//
// A fax shows its box's number on a line that has it, whatever the rule says, since
// an answer goes to the number it sees (#2642).
func (r *Routing) shownNumber(rule OutboundRule, t Trunk, u Extension) string {
	if t.HasNumber(u.faxNumber) && (!r.MultiCompany || r.ownsNumber(t, u.faxNumber, u.faxDept)) {
		return u.faxNumber
	}
	switch rule.Shown {
	case ShownMain:
		return t.MainNumber
	case ShownNumber:
		if t.HasNumber(rule.CallerID) && (rule.DepartmentID == "" && !r.MultiCompany || r.ownsNumber(t, rule.CallerID, u.DepartmentID)) {
			return rule.CallerID
		}
		return t.MainNumber
	}
	return presentedNumber(t, u)
}

// HasNumber reports whether n (E.164) is one of the line's own numbers: its
// main number or a DID on it.
func (t Trunk) HasNumber(n string) bool {
	return n != "" && (n == t.MainNumber || slices.Contains(t.Numbers, n))
}

// SameProvider reports whether a call for one of two lines may arrive on
// the other: they have a server or proxy in common, two whose names lead to
// the same addresses, or sign in at the same domain.
func (t Trunk) SameProvider(o Trunk) bool {
	return slices.Contains(t.SameAs, o.ID) || t.Domain != "" && strings.EqualFold(t.Domain, o.Domain) ||
		slices.ContainsFunc(t.Servers, func(s string) bool {
			return slices.ContainsFunc(o.Servers, func(x string) bool { return strings.EqualFold(s, x) })
		})
}

// Block is a blocked number or pattern.
type Block struct {
	Pattern string
	// Direction is "inbound", "outbound" or "both".
	Direction string
	// DepartmentID limits the block to one department; "" blocks for all.
	DepartmentID string
}

// EmergencyRoute is where emergency calls go: a trunk and a caller ID
// (E.164).
type EmergencyRoute struct {
	TrunkID  string
	CallerID string
}

// Routing is the data the engine routes calls to and from the outside
// world with. A RoutingSource gives the current one; the engine asks it
// for every call, so it must answer from memory.
type Routing struct {
	// ForwardedCaller: a forwarded call shows its caller's number where the
	// extension that forwards does not choose (ShowsCaller, #3188).
	ForwardedCaller bool
	Plan            *numbering.Plan
	AreaCode        string
	// MultiCompany limits every trunk to the departments assigned to it.
	MultiCompany bool
	Trunks       map[string]Trunk
	// DIDs by number (E.164).
	DIDs     map[string]DID
	Inbound  []InboundRule
	Outbound []OutboundRule
	Blocked  []Block
	// Refused are ranges no outbound call may reach (numbering.InRange);
	// AlwaysAllowed are whole E.164 numbers they let through all the same.
	Refused       []string
	AlwaysAllowed []string
	// Emergency is the server's emergency route; DepartmentEmergency a
	// department's own, whose empty fields take the server's.
	Emergency           EmergencyRoute
	DepartmentEmergency map[string]EmergencyRoute
	// EmergencyRing is how long an emergency call rings on one line
	// before it moves to the next line of its route (#2264); 0 is
	// DefaultEmergencyRing. The last line is not cut by it.
	EmergencyRing time.Duration
	// DepartmentCountry is the country of each department whose sites
	// have their own (P156a); its devices without a site take it too.
	DepartmentCountry map[string]string
	// Hours answers the state of office hours; nil counts every schedule
	// as open.
	Hours HoursSource
	// Departments names the department of every record a call can reach
	// inside the phone system (extensions, ring groups, queues, menus, ...)
	// and DepartmentKinds the kinds it lists, for the reach rule of
	// multi-company mode (Reaches).
	Departments     map[Ref]string
	DepartmentKinds map[DestinationKind]bool
	// Guard holds the limits against toll fraud (CallGuard); nil allows
	// every call.
	Guard CallGuard
}

// The ways a line's provider takes a hidden call (Trunk.HideMode).
const (
	HideAnonymousFrom = ""
	HidePrivacy       = "privacy"
	HideNone          = "none"
)

// DefaultEmergencyRing is the ring time per line of an emergency call
// when the routing names none (NEOPBX_EMERGENCY_RING_SECONDS).
const DefaultEmergencyRing = 30 * time.Second

// emergencyRing is the routing's ring time per line of an emergency call.
func (r *Routing) emergencyRing() time.Duration {
	if r == nil || r.EmergencyRing <= 0 {
		return DefaultEmergencyRing
	}
	return r.EmergencyRing
}

// RoutingSource gives the current Routing.
type RoutingSource interface {
	Routing(ctx context.Context) (*Routing, error)
}

// StaticRouting is a RoutingSource that always gives the same Routing.
type StaticRouting struct{ R *Routing }

// Routing returns the routing.
func (s StaticRouting) Routing(context.Context) (*Routing, error) { return s.R, nil }

// blocked reports whether a number (E.164, "" for an anonymous caller) is
// blocked in a direction for a department. A pattern matches in the form
// it was written and in E.164, so a block written in national or
// international form holds too (#1944).
func (r *Routing) blocked(number, direction, department string) bool {
	for _, b := range r.Blocked {
		if b.DepartmentID != "" && b.DepartmentID != department {
			continue
		}
		if b.Direction != "both" && b.Direction != direction {
			continue
		}
		if r.Plan.MatchAnyForm(b.Pattern, number) {
			return true
		}
	}
	return false
}

// callerBlocked reports whether an inbound caller is blocked: the number
// as it was read (caller, "" when it was not a number) or the number at
// the start of what the line sent (received), so a blocked number with
// anything after it stays blocked (#1944).
func (r *Routing) callerBlocked(received, caller string, as numbering.Format, department string) bool {
	if r.blocked(caller, "inbound", department) {
		return true
	}
	if r.Plan == nil {
		return false
	}
	lead, ok := r.Plan.Received(numbering.DropSeparators(numbering.LeadingNumber(received)), as)
	return ok && lead != caller && r.blocked(lead, "inbound", department)
}

// numberBlocked reports whether the number a hidden caller withholds is
// blocked, read as callerBlocked reads one. "" and what is no number are not: a
// block for anonymous callers is callerBlocked's.
func (r *Routing) numberBlocked(withheld string, as numbering.Format, department string) bool {
	if withheld == "" || r.Plan == nil {
		return false
	}
	caller, ok := r.Plan.Received(withheld, as)
	if !ok {
		caller, ok = r.Plan.Received(numbering.DropSeparators(numbering.LeadingNumber(withheld)), as)
	}
	if sent, isSent := numbering.SentNumber(withheld); !ok && isSent {
		return r.sentBlocked(sent, department)
	}
	return ok && caller != "" && r.callerBlocked(withheld, caller, as, department)
}

// refused reports whether an E.164 number lies in a refused range and is
// not always allowed.
func (r *Routing) refused(number string) bool {
	return r.Plan.Refuses(r.Refused, r.AlwaysAllowed, number)
}

// usable reports whether a department may use a trunk.
func (r *Routing) usable(t Trunk, department string) bool {
	if _, ok := t.Departments[department]; ok {
		return true
	}
	return !r.MultiCompany && len(t.Departments) == 0
}

// emergencyRoute is the emergency route of a department: its own trunk
// and caller ID where set, else the server's.
func (r *Routing) emergencyRoute(department string) EmergencyRoute {
	e := r.Emergency
	if d, ok := r.DepartmentEmergency[department]; ok {
		if d.TrunkID != "" {
			e.TrunkID = d.TrunkID
		}
		if d.CallerID != "" {
			e.CallerID = d.CallerID
		}
	}
	return e
}

// inExtensions reports whether an extension number lies in a list of
// numbers and ranges such as "200-299,301".
func inExtensions(list, number string) bool {
	for _, part := range strings.Split(list, ",") {
		lo, hi, isRange := strings.Cut(part, "-")
		if !isRange {
			hi = lo
		}
		if len(number) == len(lo) && len(number) == len(hi) && number >= lo && number <= hi {
			return true
		}
	}
	return false
}

// OutsideLines are the rewrites of the outbound rules that apply to the
// callers of a department, for the emergency reading
// (numbering.Plan.EmergencyVia, P152, P153): the rules for every caller and
// the department's own. Whatever such a rule would make an emergency number
// of is one, whatever its extensions or lengths. Another department's rule
// never changes how this department's dialled digits read. A rule that
// takes off more digits than its prefix names takes the rest as digits of
// any value.
func OutsideLines(rules []OutboundRule, department string) []numbering.OutsideLine {
	return outsideLines(rules, func(r OutboundRule) bool { return r.DepartmentID == "" || r.DepartmentID == department })
}

// AllOutsideLines are the rewrites of every outbound rule that takes
// digits off, whatever its department: how a number reads for some caller
// when callers of every department can dial it.
func AllOutsideLines(rules []OutboundRule) []numbering.OutsideLine {
	return outsideLines(rules, func(OutboundRule) bool { return true })
}

func outsideLines(rules []OutboundRule, applies func(OutboundRule) bool) []numbering.OutsideLine {
	var out []numbering.OutsideLine
	seen := map[numbering.OutsideLine]bool{}
	for _, r := range rules {
		if r.StripDigits <= 0 || !applies(r) {
			continue
		}
		l := numbering.OutsideLine{Prefix: r.Prefix, Prepend: r.Prepend}
		if len(r.Prefix) >= r.StripDigits {
			l.Prefix = r.Prefix[:r.StripDigits]
		} else {
			l.Digits = r.StripDigits - len(r.Prefix)
		}
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

// LinesThatCannotHide lists, in rule order and once each, the trunks that
// the outbound rules of an extension use (department and number; with
// number "" those of the department, whatever the rules' extension ranges),
// that are on and take outbound calls, that the department may use, and
// whose provider has no way to hide a number (HideNone). A hidden call
// never uses them, and every other call may; the extension and department
// sheets name them while hiding is on (P161a (5)).
func (r *Routing) LinesThatCannotHide(department, number string) []string {
	return r.linesWhere(department, number, func(t Trunk) bool { return t.HideMode == HideNone })
}

// linesWhere are the lines that are on and take outside calls of an extension
// of the department, by the outbound rules, and for which is holds.
func (r *Routing) linesWhere(department, number string, is func(Trunk) bool) []string {
	var out []string
	for _, rule := range r.Outbound {
		if rule.DepartmentID != "" && rule.DepartmentID != department {
			continue
		}
		if number != "" && rule.Extensions != "" && !inExtensions(rule.Extensions, number) {
			continue
		}
		for _, id := range rule.TrunkIDs {
			if t, ok := r.Trunks[id]; ok && t.Enabled && t.Outbound && r.usable(t, department) &&
				is(t) && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// ShowsCaller reports whether the calls u forwards show their caller's number:
// the extension's own choice, else the server's.
func (r *Routing) ShowsCaller(u Extension) bool {
	switch u.ForwardedCaller {
	case ForwardedShowsCaller:
		return true
	case ForwardedShowsOwn:
		return false
	}
	return r.ForwardedCaller
}

// LinesWithOwnNumberOnly are the lines a call of the extension may take whose
// provider takes no number but the line's, so a forwarded call shows ours there
// whatever the extension chose (#3188).
func (r *Routing) LinesWithOwnNumberOnly(department, number string) []string {
	return r.linesWhere(department, number, func(t Trunk) bool { return t.Bridge == nil && !t.ForeignNumbers })
}

// rewrite is a dialled number as the rule sends it on: without the digits
// it takes off, after those it puts before the rest.
func (o OutboundRule) rewrite(dialled string) string {
	if o.StripDigits >= len(dialled) {
		return o.Prepend
	}
	return o.Prepend + dialled[max(o.StripDigits, 0):]
}

// matches reports whether an outbound rule takes a dialled number from an
// extension.
func (o OutboundRule) matches(dialled string, u Extension) bool {
	if o.DepartmentID != "" && o.DepartmentID != u.DepartmentID {
		return false
	}
	if !strings.HasPrefix(dialled, o.Prefix) {
		return false
	}
	if o.MinLength > 0 && len(dialled) < o.MinLength {
		return false
	}
	if o.MaxLength > 0 && len(dialled) > o.MaxLength {
		return false
	}
	return o.Extensions == "" || inExtensions(o.Extensions, u.Number)
}

// CallerIDs lists the numbers (E.164) an outside call of u may show
// (#402): its own outbound caller ID first, then the main numbers and
// numbers of the enabled outbound trunks its department may use that
// belong to its department or company (ownsNumber), each once.
func (r *Routing) CallerIDs(u Extension) []string {
	var out []string
	add := func(n string) {
		if n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	ids := make([]string, 0, len(r.Trunks))
	for id := range r.Trunks {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var all, own []string
	for _, id := range ids {
		t := r.Trunks[id]
		if !t.Enabled || !t.Outbound || !r.usable(t, u.DepartmentID) {
			continue
		}
		for _, n := range append([]string{t.MainNumber}, t.Numbers...) {
			all = append(all, n)
			if r.ownsNumber(t, n, u.DepartmentID) {
				own = append(own, n)
			}
		}
	}
	// The extension's own number as the admin set it, when a usable line
	// carries it
	if slices.Contains(all, u.OutboundCallerID) {
		add(u.OutboundCallerID)
	}
	for _, n := range own {
		add(n)
	}
	return out
}

// ShowingChosen is u as its outside call shows the number the person chose
// (#402): that number instead of the extension's own. ok is false when
// there is no choice, it is the extension's own number, or the person may
// not show it. Whether the call then shows it is up to the outbound rule,
// whose number wins (#346).
func (r *Routing) ShowingChosen(u Extension, chosen string) (own Extension, ok bool) {
	if chosen == "" || chosen == u.OutboundCallerID || !slices.Contains(r.CallerIDs(u), chosen) {
		return u, false
	}
	u.OutboundCallerID = chosen
	return u, true
}

// SetsNumber reports whether the outbound rule with the id says which
// number its calls show, so nobody's choice changes it (#346).
func (r *Routing) SetsNumber(rule string) bool {
	return slices.ContainsFunc(r.Outbound, func(o OutboundRule) bool { return o.ID == rule && o.Shown != ShownExtension })
}

// ownsNumber reports whether number n of line t belongs to the department
// dept: a DID of that department, or a number of no department (the
// company's) in the department's company. In single-company mode every
// number of no department is the company's; in multi-company mode, where
// a department is a company, only on a line assigned to that department
// alone. Another department's DID never is, nor, on a line shared by
// companies, a number of no department.
func (r *Routing) ownsNumber(t Trunk, n, dept string) bool {
	if d, ok := r.DIDs[n]; ok && d.DepartmentID != "" {
		return d.DepartmentID == dept
	}
	if !r.MultiCompany {
		return true
	}
	_, mine := t.Departments[dept]
	return mine && len(t.Departments) == 1
}
