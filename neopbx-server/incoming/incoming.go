// Package incoming answers "what happens when someone calls" for each
// number from outside (DID): its path as a short line of steps, for open
// office hours and outside them. The first step comes from the engine's
// own choice (engine.Routing.InboundDestination) over the routing data the
// engine routes calls with; the step after it is what that destination
// does when nobody answers, read from the settings its own part runs on
// (the menu's keys and timeout, the ring group's ring time and no-answer
// destination, the queue's maximum wait, the extension's status rules and
// voicemail box). docs/incoming-paths.md describes the shape.
//
// A path never tells a person more than the separate pages would: a
// destination is named only within the departments the destination
// pickers show (number.view, route.view, trunk.view, extension.view), and
// what a destination does next only with the view permission of its own
// page in its department.
package incoming

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/lines"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// The kinds of a step that are no destination.
const (
	// KindEnd: the call ends (nobody takes it, or a rule ends it busy).
	KindEnd = "end"
	// KindRefuse: the number refuses the call; nothing is set for it, or
	// its line is off.
	KindRefuse = "refuse"
	// KindHangUp is a menu key that says goodbye and hangs up; KindRepeat
	// plays the menu again, KindBack goes to the menu before and
	// KindLanguage changes the menu's language.
	KindHangUp   = "hang_up"
	KindRepeat   = "repeat"
	KindBack     = "back"
	KindLanguage = "language"
	// KindDialByName is a menu key that lets the caller spell a name.
	KindDialByName = "dial_by_name"
	// KindPersonalVoicemail is an extension's own voicemail box, which has
	// no number of its own; Name is the person's.
	KindPersonalVoicemail = "personal_voicemail"
)

// How a call reaches a step from the one before.
const (
	// WhenNoAnswer: after AfterSeconds of ringing or waiting nobody took
	// the call.
	WhenNoAnswer = "no_answer"
	// WhenAtOnce: nothing rings (no device online, do not disturb), so the
	// call goes on right away.
	WhenAtOnce = "at_once"
	// WhenNoKey: the caller pressed no key in the menu.
	WhenNoKey = "no_key"
)

// The reasons of a refusal.
const (
	ReasonNotSet  = "not_set"
	ReasonLineOff = "line_off"
)

// Step is one place on a call's path.
type Step struct {
	// Kind is a destination kind (extension, ring_group, queue, ivr_menu,
	// voicemail, ...) or one of the Kind constants of this package.
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Number string `json:"number"`
	Name   string `json:"name"`
	// Hidden is set for a destination outside the departments the person
	// sees: only its kind is told.
	Hidden bool `json:"hidden"`
	// Offline is set for an extension without a device online, when the
	// person sees its presence, for a ring group none of whose members has
	// one, and for a queue without an agent on duty.
	Offline bool `json:"offline"`
	// During names office hours of an inbound rule or a menu that are not
	// the ones the path is told for: the call takes this path only while
	// they are open. nil when the path does not depend on them.
	During *Schedule `json:"during"`
	// Elsewhere is set when some calls do not take this path, and the path
	// cannot tell which: a person's forwarding exceptions for some callers or
	// times, or a break or holiday of office hours as in During.
	Elsewhere bool `json:"elsewhere"`
	// When and AfterSeconds say how the call gets here from the step
	// before; "" for the first step.
	When         string `json:"when"`
	AfterSeconds int    `json:"after_seconds"`
	// Reason is why a refuse step refuses.
	Reason string `json:"reason"`
	// Keys are a menu's keys, when the person may see the menu.
	Keys []Key `json:"keys"`
}

// Key is what a key of a menu does.
type Key struct {
	Key  string `json:"key"`
	Step Step   `json:"step"`
}

// Schedule names the office hours a number follows.
type Schedule struct {
	ID string `json:"id"`
	// Name and State ("open", "closed", "break", "holiday") are told when
	// the person may see the schedule (officehours.view).
	Name   string `json:"name"`
	State  string `json:"state"`
	Hidden bool   `json:"hidden"`
}

// Path is what happens when someone calls one number.
type Path struct {
	DIDID        string    `json:"did_id"`
	Number       string    `json:"number"`
	Name         string    `json:"name"`
	DepartmentID string    `json:"department_id"`
	TrunkID      string    `json:"trunk_id"`
	Schedule     *Schedule `json:"schedule"`
	// Open is the path while office hours are open, or always when the
	// path does not depend on office hours.
	Open []Step `json:"open"`
	// Closed is the path outside office hours; nil when it is Open.
	// Break and Holiday are the path during a break and on a holiday;
	// nil when they are Closed.
	Closed  []Step `json:"closed"`
	Break   []Step `json:"break"`
	Holiday []Step `json:"holiday"`
	// CallerRules counts the inbound rules that send some callers of the
	// number elsewhere; the path is that of every other caller.
	CallerRules int `json:"caller_rules"`
	// FaxDetect is set when the number listens for fax machines first.
	FaxDetect bool `json:"fax_detect"`
}

// Refuses says whether the number refuses its calls while office hours
// are open: its line is off or nothing is set for it.
func (p Path) Refuses() bool {
	return len(p.Open) > 0 && p.Open[0].Kind == KindRefuse
}

// Overrides are settings a preview shows as if they were saved.
type Overrides struct {
	// DID replaces the number's destination and office hours.
	DID *calling.DID
	// Menu, RingGroup and Queue replace one record's settings.
	Menu      *ivr.Menu
	RingGroup *ringgroups.RingGroup
	Queue     *queuestore.Queue
}

// Records reads the settings of the destinations a path follows. Each
// method answers the record's own not-found refusal when it does not
// exist (ivr.ErrNotFound, ringgroups.ErrRingGroupNotFound,
// queuestore.ErrQueueNotFound, calling.ErrExtensionNotFound,
// voicemail.ErrNoBox).
type Records interface {
	Menu(ctx context.Context, id int64) (ivr.Menu, error)
	RingGroup(ctx context.Context, id int64) (ringgroups.RingGroup, error)
	Queue(ctx context.Context, id int64) (queuestore.Queue, error)
	Extension(ctx context.Context, id int64) (calling.Extension, error)
	Box(ctx context.Context, extensionID int64) (voicemail.Box, error)
}

// StoreRecords reads the records from the store.
type StoreRecords struct{ Q store.Querier }

// Menu reads a menu.
func (s StoreRecords) Menu(ctx context.Context, id int64) (ivr.Menu, error) {
	return ivr.Get(ctx, s.Q, id)
}

// RingGroup reads a ring group.
func (s StoreRecords) RingGroup(ctx context.Context, id int64) (ringgroups.RingGroup, error) {
	return ringgroups.GetRingGroup(ctx, s.Q, id)
}

// Queue reads a queue.
func (s StoreRecords) Queue(ctx context.Context, id int64) (queuestore.Queue, error) {
	return queuestore.Get(ctx, s.Q, id)
}

// Extension reads an extension.
func (s StoreRecords) Extension(ctx context.Context, id int64) (calling.Extension, error) {
	return calling.GetExtension(ctx, s.Q, id)
}

// Box reads an extension's voicemail box.
func (s StoreRecords) Box(ctx context.Context, extensionID int64) (voicemail.Box, error) {
	return voicemail.BoxOfExtension(ctx, s.Q, extensionID)
}

// Sources are what paths are computed from.
type Sources struct {
	// Q names the destinations and reads the schedules; nil leaves the
	// steps unnamed (a test of the engine's choice without a store).
	Q store.Querier
	// Records reads the destinations' settings; nil reads them from Q.
	Records Records
	Routing *engine.Routing
	// Grants limit what the path tells; nil tells everything.
	Grants *access.Grants
	// Statuses gives an extension's status and rules (forwarding.Store);
	// nil counts every extension as available with the default rules.
	Statuses func(ctx context.Context, extensionID string) (forwarding.State, error)
	// Online says how many devices of an extension are online, and
	// whether the person sees its presence; nil tells nothing about it.
	Online func(extensionID int64, department int64) (online int, seen bool)
	// Sees reports whether the person sees the presence of a department's
	// extensions, and so their status in a path; nil tells it.
	Sees func(department int64) bool
	// Wakeable reports whether an extension has a sleeping phone app that
	// push wakes on a call; nil means none.
	Wakeable func(extensionID int64) bool
	// OnDuty counts a queue's agents who are logged in and not on a break;
	// ok is false while the phone engine does not say. nil or false counts
	// the logins the store has.
	OnDuty func(queueID string) (n int, ok bool)
	// FaxDetect lists the numbers (E.164) that listen for fax machines.
	FaxDetect map[string]bool
	Now       time.Time
	// RingTimeout is the ring time of an extension that sets none; zero
	// means forwarding.DefaultRingTimeout.
	RingTimeout time.Duration
}

// DestinationViews are the permissions whose pages point calls at
// destinations; a destination is named in their departments.
var DestinationViews = []string{"number.view", "route.view", "trunk.view", "extension.view"}

// DestinationScope is the union of the scopes of DestinationViews.
func DestinationScope(g *access.Grants) access.Scope {
	scope := access.Scope{}
	for _, p := range DestinationViews {
		s := g.Scope(p)
		if s.All {
			return s
		}
		for _, id := range s.IDs {
			if !slices.Contains(scope.IDs, id) {
				scope.IDs = append(scope.IDs, id)
			}
		}
	}
	slices.Sort(scope.IDs)
	return scope
}

// maxDepth bounds how often a path follows office hours of a menu into
// another destination before it stops.
const maxDepth = 4

type builder struct {
	ctx context.Context
	s   Sources
	o   Overrides
	// The records read so far, by id.
	menus  map[int64]*ivr.Menu
	groups map[int64]*ringgroups.RingGroup
	queues map[int64]*queues.Queue
	exts   map[int64]*calling.Extension
	boxes  map[int64]*voicemail.Box
	states map[int64]forwarding.State
	// did is the number (E.164) whose path is built.
	did string
}

// Paths answers the paths of the DIDs, in their order.
func Paths(ctx context.Context, s Sources, dids []calling.DID) ([]Path, error) {
	return PathsWith(ctx, s, dids, Overrides{})
}

// PathsWith is Paths with settings shown as if they were saved.
func PathsWith(ctx context.Context, s Sources, dids []calling.DID, o Overrides) ([]Path, error) {
	if s.RingTimeout <= 0 {
		s.RingTimeout = forwarding.DefaultRingTimeout
	}
	if s.Records == nil {
		s.Records = StoreRecords{Q: s.Q}
	}
	b := &builder{ctx: ctx, s: s, o: o, menus: map[int64]*ivr.Menu{}, groups: map[int64]*ringgroups.RingGroup{},
		queues: map[int64]*queues.Queue{}, exts: map[int64]*calling.Extension{}, boxes: map[int64]*voicemail.Box{},
		states: map[int64]forwarding.State{}}
	if o.Menu != nil {
		b.menus[o.Menu.ID] = o.Menu
	}
	if o.RingGroup != nil {
		b.groups[o.RingGroup.ID] = o.RingGroup
	}
	if o.Queue != nil {
		q := queuestore.Engine(*o.Queue)
		b.queues[o.Queue.ID] = &q
	}
	out := make([]Path, 0, len(dids))
	for _, d := range dids {
		if o.DID != nil && o.DID.ID == d.ID {
			d = *o.DID
		}
		p, err := b.path(d)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := b.name(out); err != nil {
		return nil, err
	}
	return out, nil
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}

// engineDID is the DID as the engine follows it: the routing's entry, or
// the record itself in a preview.
func (b *builder) engineDID(d calling.DID) (engine.DID, bool) {
	if b.o.DID == nil || b.o.DID.ID != d.ID {
		if ed, ok := b.s.Routing.DIDs[d.Number]; ok {
			return ed, true
		}
	}
	ed := engine.DID{Number: d.Number, TrunkID: idText(d.TrunkID), DepartmentID: idText(d.DepartmentID), Hours: d.OfficeHours.Engine()}
	if d.Destination != nil {
		ed.Destination = engine.Ref{Kind: engine.DestinationKind(d.Destination.Kind), ID: d.Destination.ID}
	}
	return ed, false
}

// may reports whether the person has a permission in a department; with
// no grants, everything is told.
func (b *builder) may(permission string, department int64) bool {
	return b.s.Grants == nil || b.s.Grants.HasIn(permission, department)
}

// seesTrunk reports whether trunk.view reaches the trunk, by the same rule as
// calling.TrunkVisible.
func (b *builder) seesTrunk(t engine.Trunk, ok bool) bool {
	if b.s.Grants == nil {
		return true
	}
	scope := b.s.Grants.Scope("trunk.view")
	if scope.None() {
		return false
	}
	if scope.All {
		return true
	}
	if !ok {
		return false
	}
	if len(t.Departments) == 0 {
		multi := b.s.Routing.MultiCompany
		if b.s.Q != nil {
			if m, err := access.MultiCompany(b.ctx, b.s.Q); err == nil {
				multi = m
			}
		}
		return !multi
	}
	return slices.ContainsFunc(scope.IDs, func(id int64) bool {
		_, assigned := t.Departments[idText(id)]
		return assigned
	})
}

func (b *builder) path(d calling.DID) (Path, error) {
	p := Path{DIDID: idText(d.ID), Number: d.Number, Name: d.Name, DepartmentID: idText(d.DepartmentID), TrunkID: idText(d.TrunkID),
		FaxDetect: b.s.FaxDetect[d.Number]}
	ed, _ := b.engineDID(d)
	for _, r := range b.s.Routing.Inbound {
		if r.DID == d.Number && r.Pattern != "*" {
			p.CallerRules++
		}
	}
	if id := ed.Hours.Schedule; id != "" && b.s.Q != nil {
		var err error
		if p.Schedule, err = b.schedule(id); err != nil {
			return p, err
		}
	}
	t, ok := b.s.Routing.Trunks[ed.TrunkID]
	if lines.RefusesIncoming(t, ok) {
		reason := ReasonLineOff
		if !b.seesTrunk(t, ok) {
			reason = ""
		}
		p.Open = []Step{{Kind: KindRefuse, Reason: reason}}
		return p, nil
	}
	b.did = d.Number
	tracks := map[engine.HoursState][]Step{}
	for _, state := range []engine.HoursState{engine.HoursOpen, engine.HoursClosed, engine.HoursBreak, engine.HoursHoliday} {
		steps, err := b.track(t, ed, state)
		if err != nil {
			return p, err
		}
		tracks[state] = steps
	}
	p.Open = tracks[engine.HoursOpen]
	if !sameSteps(tracks[engine.HoursClosed], p.Open) {
		p.Closed = tracks[engine.HoursClosed]
	}
	closed := tracks[engine.HoursClosed]
	if !sameSteps(tracks[engine.HoursBreak], closed) {
		p.Break = tracks[engine.HoursBreak]
	}
	if !sameSteps(tracks[engine.HoursHoliday], closed) {
		p.Holiday = tracks[engine.HoursHoliday]
	}
	return p, nil
}

// track is the path in one state of the office hours it is told for. Where it
// also depends on other office hours, an inbound rule's or a menu's own, it is
// the path while those are open, and its first step says so.
func (b *builder) track(t engine.Trunk, did engine.DID, state engine.HoursState) ([]Step, error) {
	build := func(others *otherHours) ([]Step, error) {
		hours := others.track(did.Hours.Schedule, state)
		// The path of a caller no caller rule picks out: only rules for
		// every caller apply.
		ref, _ := b.s.Routing.InboundDestination(t, did, true, func(pattern string) bool { return pattern == "*" }, hours)
		return b.follow(ref, hours, 0)
	}
	open := &otherHours{}
	steps, err := build(open)
	if err != nil {
		return nil, err
	}
	var during []string
	for _, id := range open.met {
		for _, other := range []engine.HoursState{engine.HoursClosed, engine.HoursBreak, engine.HoursHoliday} {
			alt, err := build(&otherHours{schedule: id, state: other})
			if err != nil {
				return nil, err
			}
			if sameSteps(alt, steps) {
				continue
			}
			if other == engine.HoursClosed {
				during = append(during, id)
				break
			}
			steps[0].Elsewhere = true
		}
	}
	if len(during) > 0 {
		if steps[0].During, err = b.schedule(during[0]); err != nil {
			return nil, err
		}
		if len(during) > 1 {
			// More than one: the line names none of them
			steps[0].During = &Schedule{Hidden: true}
		}
	}
	return steps, nil
}

// schedule names office hours as far as the person may see them, nil for ones
// that are gone.
func (b *builder) schedule(id string) (*Schedule, error) {
	out := &Schedule{ID: id, Hidden: true}
	if b.s.Q == nil {
		return out, nil
	}
	sched, err := schedules.GetText(b.ctx, b.s.Q, id)
	switch {
	case errors.Is(err, schedules.ErrNotFound):
	case err != nil:
		return nil, err
	case b.may("officehours.view", sched.DepartmentID):
		out.Hidden, out.Name, out.State = false, sched.Name, string(engine.HoursOpen)
		if b.s.Routing.Hours != nil {
			if st, err := b.s.Routing.Hours.HoursState(b.ctx, id, b.s.Now); err == nil {
				out.State = string(st)
			}
		}
	}
	return out, nil
}

// otherHours are office hours on a path beside the ones it is told for: all of
// them open, but schedule in state. met lists the ones the path came across.
type otherHours struct {
	schedule string
	state    engine.HoursState
	met      []string
}

// track answers office hours for a path in one state of the schedule it is told
// for: primary, the number's own, or the first one it comes across when the
// number sets none.
func (o *otherHours) track(primary string, state engine.HoursState) func(engine.Hours) (engine.HoursState, engine.Ref) {
	return func(h engine.Hours) (engine.HoursState, engine.Ref) {
		if h.Schedule == "" {
			return engine.HoursOpen, engine.Ref{}
		}
		if primary == "" {
			primary = h.Schedule
		}
		if h.Schedule == primary {
			return state, h.For(state)
		}
		if !slices.Contains(o.met, h.Schedule) {
			o.met = append(o.met, h.Schedule)
		}
		if h.Schedule == o.schedule {
			return o.state, h.For(o.state)
		}
		return engine.HoursOpen, engine.Ref{}
	}
}

// follow builds the steps from a destination on: the destination, and
// what it does when nobody answers.
func (b *builder) follow(ref engine.Ref, hours func(engine.Hours) (engine.HoursState, engine.Ref), depth int) ([]Step, error) {
	if ref.IsZero() {
		return []Step{{Kind: KindRefuse, Reason: ReasonNotSet}}, nil
	}
	first := Step{Kind: string(ref.Kind), ID: ref.ID}
	steps := []Step{first}
	id, _ := parseID(ref.ID)
	switch string(ref.Kind) {
	case ivr.Kind:
		m, ok, err := b.menu(id)
		if err != nil || !ok {
			return steps, err
		}
		if !b.may("ivr.view", m.DepartmentID) {
			return steps, nil
		}
		if _, other := hours(m.OfficeHours.Engine()); !other.IsZero() && depth < maxDepth {
			// The menu sends calls elsewhere by its own office hours.
			return b.follow(other, hours, depth+1)
		}
		keys := make([]Key, 0, len(m.Options))
		for _, o := range m.Options {
			keys = append(keys, Key{Key: o.Key, Step: optionStep(o)})
		}
		steps[0].Keys = keys
		next := Step{Kind: KindHangUp, When: WhenNoKey, AfterSeconds: m.TimeoutSeconds}
		if d := m.TimeoutDestination; d != nil {
			next.Kind, next.ID = d.Kind, d.ID
		}
		steps = append(steps, next)
	case ringgroups.KindRingGroup:
		rg, ok, err := b.group(id)
		if err != nil || !ok || !b.may("ringgroup.view", rg.DepartmentID) {
			return steps, err
		}
		when, secs := WhenNoAnswer, rg.RingSeconds
		if rg.Strategy != ringgroups.StrategyRingAll && len(rg.Members) > 1 {
			secs *= len(rg.Members)
		}
		if len(rg.Members) == 0 {
			when, secs = WhenAtOnce, 0
		} else if b.s.Online != nil {
			allSeen, reachable := true, 0
			for _, m := range rg.Members {
				dept := m.DepartmentID
				if dept == 0 {
					if x, ok, _ := b.ext(m.ExtensionID); ok {
						dept = x.DepartmentID
					}
				}
				n, seen := b.s.Online(m.ExtensionID, dept)
				if !seen {
					allSeen = false
					break
				}
				if n > 0 || b.wakes(m.ExtensionID) {
					reachable++
				}
			}
			if allSeen {
				if reachable == 0 {
					steps[0].Offline = true
					when, secs = WhenAtOnce, 0
				} else if rg.Strategy != ringgroups.StrategyRingAll {
					secs = rg.RingSeconds * reachable
				}
			}
		}
		next := Step{Kind: KindEnd, When: when, AfterSeconds: secs}
		if d := rg.NoAnswer; d != nil {
			next.Kind, next.ID = d.Kind, d.ID
		}
		steps = append(steps, next)
	case queues.Kind:
		q, dept, ok, err := b.queue(id)
		if err != nil || !ok || !b.may("queue.view", dept) {
			return steps, err
		}
		onDuty := b.onDuty(q)
		steps[0].Offline = onDuty == 0
		if q.SendsOn(onDuty) {
			return append(steps, Step{Kind: string(q.NoAgents.Kind), ID: q.NoAgents.ID, When: WhenAtOnce}), nil
		}
		if q.MaxWait > 0 {
			next := Step{Kind: KindEnd, When: WhenNoAnswer, AfterSeconds: int(q.MaxWait / time.Second)}
			if !q.Timeout.IsZero() {
				next.Kind, next.ID = string(q.Timeout.Kind), q.Timeout.ID
			}
			steps = append(steps, next)
		}
	case calling.KindExtension:
		next, err := b.extension(id, &steps[0])
		if err != nil {
			return steps, err
		}
		if next != nil {
			steps = append(steps, *next)
		}
	}
	return steps, nil
}

// onDuty counts the agents of a queue who take calls now.
func (b *builder) onDuty(q *queues.Queue) int {
	if b.s.OnDuty != nil {
		if n, ok := b.s.OnDuty(q.ID); ok {
			return n
		}
	}
	n := 0
	for _, a := range q.Agents {
		if a.LoggedIn {
			n++
		}
	}
	return n
}

// state is an extension's status with its rules and exceptions.
func (b *builder) state(id int64) (forwarding.State, error) {
	if st, ok := b.states[id]; ok {
		return st, nil
	}
	st := forwarding.DefaultState(idText(id))
	if b.s.Statuses != nil {
		var err error
		if st, err = b.s.Statuses(b.ctx, idText(id)); err != nil {
			return st, err
		}
	}
	b.states[id] = st
	return st, nil
}

func optionStep(o ivr.Option) Step {
	switch o.Action {
	case ivr.ActionRepeat:
		return Step{Kind: KindRepeat}
	case ivr.ActionEndCall:
		return Step{Kind: KindHangUp}
	case ivr.ActionBack:
		return Step{Kind: KindBack}
	case ivr.ActionDialByName:
		return Step{Kind: KindDialByName}
	case ivr.ActionLanguage:
		if o.Destination == nil {
			return Step{Kind: KindLanguage, Name: o.Language}
		}
	}
	if o.Destination == nil {
		return Step{Kind: KindHangUp}
	}
	return Step{Kind: o.Destination.Kind, ID: o.Destination.ID}
}

// wakes reports whether a call wakes a sleeping phone app of the extension:
// it has one, and its status now has push for calls on (EXT-14).
func (b *builder) wakes(id int64) bool {
	if b.s.Wakeable == nil || !b.s.Wakeable(id) {
		return false
	}
	if b.s.Statuses == nil {
		return true
	}
	st, err := b.state(id)
	return err != nil || st.Now(b.s.Now).Push
}

// extension marks an extension offline and answers what happens when
// nobody answers it: its status rules for outside callers, then its
// voicemail box.
func (b *builder) extension(id int64, first *Step) (*Step, error) {
	x, ok, err := b.ext(id)
	if err != nil || !ok {
		return nil, err
	}
	online, seen, wake := true, false, false
	if b.s.Online != nil {
		var n int
		n, seen = b.s.Online(x.ID, x.DepartmentID)
		if seen {
			online = n > 0
			wake = !online && b.wakes(x.ID)
			first.Offline = !online && !wake
		}
	}
	if !b.may("extension.view", x.DepartmentID) && !b.may("status.edit", x.DepartmentID) && !b.may("forwarding.edit", x.DepartmentID) && !b.may("extension.edit", x.DepartmentID) {
		return nil, nil
	}
	// The next step follows the status the person has now
	if b.s.Sees != nil && !b.s.Sees(x.DepartmentID) {
		return nil, nil
	}
	st, err := b.state(x.ID)
	if err != nil {
		return nil, err
	}
	every, some := st.ExpectExceptions(b.s.Routing.Plan, b.did)
	first.Elsewhere = some
	if every != nil {
		// It takes the call before any device rings
		next := &Step{When: WhenAtOnce}
		b.toTarget(next, &every.Destination, x)
		return next, nil
	}
	reachable := online
	if seen && !online {
		status := st.Current(b.s.Now)
		reachable = wake && status != forwarding.DND
		first.Offline = !reachable
	}
	u := engine.Extension{ID: idText(x.ID), Number: x.Number, Name: x.Name, RingTimeout: time.Duration(x.RingSeconds) * time.Second}
	e := st.Expect(u, reachable, b.s.Now, b.s.RingTimeout)
	next := &Step{When: WhenAtOnce}
	if e.Rings {
		next.When, next.AfterSeconds = WhenNoAnswer, int(e.RingTime/time.Second)
	}
	if e.Target != nil {
		b.toTarget(next, e.Target, x)
		return next, nil
	}
	box, ok, err := b.box(x.ID)
	if err != nil {
		return nil, err
	}
	next.Kind = KindEnd
	if ok && box.Enabled && box.TakeUnanswered {
		next.Kind, next.ID, next.Name, next.Number = KindPersonalVoicemail, idText(box.ID), x.Name, x.Number
	}
	return next, nil
}

// toTarget points a step at where a person's rule or exception sends the call.
func (b *builder) toTarget(next *Step, t *forwarding.Target, x *calling.Extension) {
	switch t.Kind {
	case forwarding.KindBusy:
		next.Kind = KindEnd
	case forwarding.KindMyMobile:
		next.Kind, next.ID, next.Name = forwarding.KindMyMobile, idText(x.ID), x.Name
	case forwarding.KindExternal:
		next.Kind, next.Number = forwarding.KindExternal, t.ID
	default:
		next.Kind, next.ID = t.Kind, t.ID
	}
}

func (b *builder) menu(id int64) (*ivr.Menu, bool, error) {
	if m, ok := b.menus[id]; ok {
		return m, m != nil, nil
	}
	m, err := b.s.Records.Menu(b.ctx, id)
	if errors.Is(err, ivr.ErrNotFound) {
		b.menus[id] = nil
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	b.menus[id] = &m
	return &m, true, nil
}

func (b *builder) group(id int64) (*ringgroups.RingGroup, bool, error) {
	if g, ok := b.groups[id]; ok {
		return g, g != nil, nil
	}
	g, err := b.s.Records.RingGroup(b.ctx, id)
	if errors.Is(err, ringgroups.ErrRingGroupNotFound) {
		b.groups[id] = nil
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	b.groups[id] = &g
	return &g, true, nil
}

func (b *builder) queue(id int64) (*queues.Queue, int64, bool, error) {
	if q, ok := b.queues[id]; ok {
		if q == nil {
			return nil, 0, false, nil
		}
		dept, _ := parseID(q.DepartmentID)
		return q, dept, true, nil
	}
	x, err := b.s.Records.Queue(b.ctx, id)
	if errors.Is(err, queuestore.ErrQueueNotFound) {
		b.queues[id] = nil
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	q := queuestore.Engine(x)
	b.queues[id] = &q
	return &q, x.DepartmentID, true, nil
}

func (b *builder) ext(id int64) (*calling.Extension, bool, error) {
	if x, ok := b.exts[id]; ok {
		return x, x != nil, nil
	}
	x, err := b.s.Records.Extension(b.ctx, id)
	if errors.Is(err, calling.ErrExtensionNotFound) {
		b.exts[id] = nil
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	b.exts[id] = &x
	return &x, true, nil
}

func (b *builder) box(extensionID int64) (*voicemail.Box, bool, error) {
	if x, ok := b.boxes[extensionID]; ok {
		return x, x != nil, nil
	}
	x, err := b.s.Records.Box(b.ctx, extensionID)
	if errors.Is(err, voicemail.ErrNoBox) || errors.Is(err, voicemail.ErrBoxNotFound) {
		b.boxes[extensionID] = nil
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	b.boxes[extensionID] = &x
	return &x, true, nil
}

// name fills in the number and the name of every destination the person
// sees, and hides the others: a hidden destination keeps only its kind,
// and the path tells nothing of what it does next.
func (b *builder) name(paths []Path) error {
	if b.s.Q == nil {
		return nil
	}
	kinds := calling.DestinationKinds()
	var steps []*Step
	visit := func(list []Step) {
		for i := range list {
			steps = append(steps, &list[i])
			for j := range list[i].Keys {
				steps = append(steps, &list[i].Keys[j].Step)
			}
		}
	}
	for i := range paths {
		for _, list := range [][]Step{paths[i].Open, paths[i].Closed, paths[i].Break, paths[i].Holiday} {
			visit(list)
		}
	}
	var refs []calling.Destination
	seen := map[calling.Destination]bool{}
	for _, s := range steps {
		ref := calling.Destination{Kind: s.Kind, ID: s.ID}
		if s.ID == "" || !slices.Contains(kinds, s.Kind) || seen[ref] {
			continue
		}
		seen[ref] = true
		refs = append(refs, ref)
	}
	found := map[calling.Destination]calling.DestinationOption{}
	scope := access.Scope{All: true}
	if b.s.Grants != nil {
		scope = DestinationScope(b.s.Grants)
	}
	if len(refs) > 0 && !scope.None() {
		opts, _, err := calling.ListDestinations(b.ctx, b.s.Q, scope, calling.DestinationQuery{Refs: refs}, len(refs), 0)
		if err != nil {
			return err
		}
		for _, o := range opts {
			found[calling.Destination{Kind: o.Kind, ID: o.ID}] = o
		}
	}
	for _, s := range steps {
		ref := calling.Destination{Kind: s.Kind, ID: s.ID}
		if s.ID == "" || !slices.Contains(kinds, s.Kind) {
			continue
		}
		if o, ok := found[ref]; ok {
			s.Number, s.Name = o.Number, o.Name
			continue
		}
		*s = Step{Kind: s.Kind, Hidden: true, When: s.When, AfterSeconds: s.AfterSeconds, During: s.During}
	}
	for i := range paths {
		for _, list := range []*[]Step{&paths[i].Open, &paths[i].Closed, &paths[i].Break, &paths[i].Holiday} {
			if len(*list) > 1 && (*list)[0].Hidden {
				*list = (*list)[:1]
			}
		}
	}
	return nil
}

func sameSteps(a, b []Step) bool {
	return slices.EqualFunc(a, b, func(x, y Step) bool {
		return x.Kind == y.Kind && x.ID == y.ID && x.Number == y.Number && x.When == y.When &&
			x.AfterSeconds == y.AfterSeconds && x.Reason == y.Reason && x.Elsewhere == y.Elsewhere &&
			(x.During == nil) == (y.During == nil) && (x.During == nil || *x.During == *y.During)
	})
}
