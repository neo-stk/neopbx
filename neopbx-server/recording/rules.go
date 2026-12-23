package recording

import (
	"sort"
	"strings"
)

// What a rule applies to, from the most specific to the least.
const (
	AppliesExtension  = "extension"
	AppliesQueue      = "queue"
	AppliesTrunk      = "trunk"
	AppliesDepartment = "department"
	AppliesServer     = "server"
	// AppliesConferenceRoom is a rule of one conference room (DecideRoom).
	// A room is recorded only by a rule of its own.
	AppliesConferenceRoom = "conference_room"
)

// Directions a rule matches.
const (
	DirectionAll       = "all"
	DirectionExternal  = "external" // inbound and outbound
	DirectionInbound   = "inbound"
	DirectionOutbound  = "outbound"
	DirectionInternal  = "internal"
	DirectionEmergency = "emergency" // only emergency calls, and only such a rule records them
)

// Modes of a rule.
const (
	ModeAlways   = "always"
	ModeOnDemand = "on_demand"
	ModeNever    = "never"
)

// Announcements before a recording starts.
const (
	AnnounceNone      = "none"
	AnnounceNotice    = "notice"     // recording.notice: the parties hear that the call is recorded
	AnnounceNoticeKey = "notice_key" // recording.notice_key: and may object with a key, then nothing is recorded
	// AnnounceNoticeOptIn (recording.ask_key) asks a queue's caller to
	// agree with a key: the call is recorded only after they pressed it
	// (#416). Only a queue rule has it.
	AnnounceNoticeOptIn = "notice_optin"
)

// DefaultConsentKey is the key a caller agrees with when a rule names none.
const DefaultConsentKey = "1"

// DefaultObjectionKey is the key that objects to a recording when a rule
// names none.
const DefaultObjectionKey = "5"

// Rule is a recording rule: which calls it covers (what it applies to and
// the direction) and what happens to them.
type Rule struct {
	ID string
	// DepartmentID is the department the rule belongs to, "" for a rule of
	// the whole server (applies to the server or a trunk).
	DepartmentID string
	Name         string
	Position     int
	Enabled      bool
	// AppliesTo is one of the Applies* constants; TargetID names the
	// extension, trunk or queue it applies to.
	AppliesTo string
	TargetID  string
	Direction string
	Mode      string
	// Announcement is played before the recording starts (Announce*), with
	// ObjectionKey for AnnounceNoticeKey and, for AnnounceNoticeOptIn, the
	// key the caller agrees with.
	Announcement string
	ObjectionKey string
	// AllowControl lets the parties the rule covers pause, stop and start
	// the recording with the dial codes and the call control API. A rule in
	// on-demand mode always allows it.
	AllowControl bool
	// Protect, on a rule of an extension, keeps others from recording the
	// extension's calls: only the extension's own rule or the extension
	// itself starts a recording of them.
	Protect bool
	// RetentionDays is how long the recordings it makes are kept; 0 means
	// the server's setting.
	RetentionDays int
}

// rank is how specific the rule is; lower wins.
func (r Rule) rank() int {
	switch r.AppliesTo {
	case AppliesExtension:
		return 1
	case AppliesQueue:
		return 2
	case AppliesTrunk:
		return 3
	case AppliesDepartment:
		return 4
	}
	return 5
}

// Party is an extension that takes part in a call.
type Party struct {
	ExtensionID  string
	DepartmentID string
}

// Facts are what the rules look at in a call.
type Facts struct {
	// Direction is the journal's direction: internal, inbound, outbound or
	// emergency.
	Direction string
	Emergency bool
	// TrunkID is the trunk the call uses, "" for an internal call.
	TrunkID string
	// DepartmentID is the call's department (the journal's).
	DepartmentID string
	// QueueIDs are the queues the call went through.
	QueueIDs []string
	// Parties are the extensions that talk in the call now.
	Parties []Party
}

// Decision is what the rules say about a call.
type Decision struct {
	// Auto says the call is recorded from the start; Rule is the rule
	// that asks for it.
	Auto bool
	Rule *Rule
	// Announcement and ObjectionKey: the strictest announcement of the
	// rules that cover the call and may record it.
	Announcement string
	ObjectionKey string
	// RetentionDays of the recording, 0 for the server's setting.
	RetentionDays int
	// Control lists the extensions that may pause, stop and start the
	// recording themselves.
	Control map[string]bool
	// Protected lists the extensions whose rule keeps others from
	// recording them.
	Protected map[string]bool
	// Winners is the rule that applies to each party ("" for a call
	// without an extension).
	Winners map[string]*Rule
	// closed is set for an emergency call no rule for emergency calls
	// records, on demand neither: nobody may start its recording.
	closed bool
}

// MayStart reports whether extension may start or stop a recording of the
// call itself. An empty extension stands for someone outside the call
// (call.control through the API): allowed unless a party is protected.
func (d Decision) MayStart(extension string) bool {
	if d.closed {
		return false
	}
	for p := range d.Protected {
		if p != extension {
			return false
		}
	}
	if extension == "" {
		return true
	}
	return d.Control[extension]
}

// Blocked reports whether a protected party keeps the call from being
// recorded unless that party starts it.
func (d Decision) Blocked() bool { return len(d.Protected) > 0 }

func (r Rule) matchesDirection(f Facts) bool {
	if f.Emergency || f.Direction == DirectionEmergency {
		return r.Direction == DirectionEmergency
	}
	switch r.Direction {
	case DirectionAll, "":
		return true
	case DirectionExternal:
		return f.Direction == DirectionInbound || f.Direction == DirectionOutbound
	case DirectionEmergency:
		return false
	}
	return r.Direction == f.Direction
}

func (r Rule) appliesTo(f Facts, p Party) bool {
	switch r.AppliesTo {
	case AppliesExtension:
		return p.ExtensionID != "" && r.TargetID == p.ExtensionID
	case AppliesQueue:
		for _, q := range f.QueueIDs {
			if q == r.TargetID {
				return true
			}
		}
		return false
	case AppliesTrunk:
		return f.TrunkID != "" && r.TargetID == f.TrunkID
	case AppliesDepartment:
		dep := p.DepartmentID
		if p.ExtensionID == "" {
			dep = f.DepartmentID
		}
		return dep != "" && r.DepartmentID == dep
	case AppliesServer:
		return true
	}
	// A conference room's rule covers no call: DecideRoom reads it
	return false
}

// Sort puts rules into the order they are tried: the most specific first,
// then by position, then by id.
func Sort(rules []Rule) {
	sort.SliceStable(rules, func(i, j int) bool { return before(rules[i], rules[j]) })
}

// before reports whether a is tried before b.
func before(a, b Rule) bool {
	if a.rank() != b.rank() {
		return a.rank() < b.rank()
	}
	if a.Position != b.Position {
		return a.Position < b.Position
	}
	if len(a.ID) != len(b.ID) {
		return len(a.ID) < len(b.ID)
	}
	return a.ID < b.ID
}

func announceLevel(a string) int {
	switch a {
	case AnnounceNoticeOptIn:
		// Nothing is recorded without the caller's key: the strictest
		return 3
	case AnnounceNoticeKey:
		return 2
	case AnnounceNotice:
		return 1
	}
	return 0
}

// Decide applies the rules to a call. rules must be in Sort's order.
//
// Each party gets the first enabled rule that applies to it and matches
// the call's direction. The call is recorded from the start when a
// party's rule says always, unless another party's rule protects that
// party. An emergency call is matched only by rules for emergency calls.
func Decide(rules []Rule, f Facts) Decision {
	d := Decision{Control: map[string]bool{}, Protected: map[string]bool{}, Winners: map[string]*Rule{}}
	parties := f.Parties
	if len(parties) == 0 {
		parties = []Party{{}}
	}
	for _, p := range parties {
		for i := range rules {
			r := &rules[i]
			if !r.Enabled || !r.matchesDirection(f) || !r.appliesTo(f, p) {
				continue
			}
			d.Winners[p.ExtensionID] = r
			break
		}
	}
	var auto []*Rule
	autoParties := map[string]bool{}
	for _, p := range parties {
		ext := p.ExtensionID
		r := d.Winners[ext]
		if r == nil || (autoParties[ext] && ext != "") {
			continue
		}
		if r.Protect && r.AppliesTo == AppliesExtension && ext != "" {
			d.Protected[ext] = true
		}
		if r.Mode == ModeNever {
			continue
		}
		if ext != "" && (r.Mode == ModeOnDemand || r.AllowControl) {
			d.Control[ext] = true
		}
		if announceLevel(r.Announcement) > announceLevel(d.Announcement) {
			d.Announcement = r.Announcement
			d.ObjectionKey = r.ObjectionKey
		}
		if r.Mode == ModeAlways {
			auto = append(auto, r)
			autoParties[ext] = true
		}
	}
	if f.Emergency || f.Direction == DirectionEmergency {
		d.closed = true
		for _, r := range d.Winners {
			if r.Mode != ModeNever {
				d.closed = false
			}
		}
	}
	if d.Announcement == "" {
		d.Announcement = AnnounceNone
	}
	if d.Announcement == AnnounceNoticeKey && strings.TrimSpace(d.ObjectionKey) == "" {
		d.ObjectionKey = DefaultObjectionKey
	}
	if d.Announcement == AnnounceNoticeOptIn && strings.TrimSpace(d.ObjectionKey) == "" {
		d.ObjectionKey = DefaultConsentKey
	}
	if len(auto) > 0 {
		d.Auto = true
		for p := range d.Protected {
			if !autoParties[p] {
				d.Auto = false
			}
		}
	}
	if d.Auto {
		best := auto[0]
		for _, r := range auto[1:] {
			if r.rank() < best.rank() || (r.rank() == best.rank() && r.Position < best.Position) {
				best = r
			}
		}
		d.Rule = best
		d.RetentionDays = best.RetentionDays
	}
	return d
}
