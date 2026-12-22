package incoming

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// What a path says happens when nobody answers, from the settings of the
// destination's own part.

type records struct {
	menus  map[int64]ivr.Menu
	groups map[int64]ringgroups.RingGroup
	queues map[int64]queuestore.Queue
	exts   map[int64]calling.Extension
	boxes  map[int64]voicemail.Box
}

func (r records) Menu(_ context.Context, id int64) (ivr.Menu, error) {
	if m, ok := r.menus[id]; ok {
		return m, nil
	}
	return ivr.Menu{}, ivr.ErrNotFound
}
func (r records) RingGroup(_ context.Context, id int64) (ringgroups.RingGroup, error) {
	if g, ok := r.groups[id]; ok {
		return g, nil
	}
	return ringgroups.RingGroup{}, ringgroups.ErrRingGroupNotFound
}
func (r records) Queue(_ context.Context, id int64) (queuestore.Queue, error) {
	if q, ok := r.queues[id]; ok {
		return q, nil
	}
	return queuestore.Queue{}, queuestore.ErrQueueNotFound
}
func (r records) Extension(_ context.Context, id int64) (calling.Extension, error) {
	if x, ok := r.exts[id]; ok {
		return x, nil
	}
	return calling.Extension{}, calling.ErrExtensionNotFound
}
func (r records) Box(_ context.Context, id int64) (voicemail.Box, error) {
	if b, ok := r.boxes[id]; ok {
		return b, nil
	}
	return voicemail.Box{}, voicemail.ErrNoBox
}

func TestTheStepAfterTheFirstFollowsTheDestinationsSettings(t *testing.T) {
	members := []ringgroups.Member{{ExtensionID: 1}, {ExtensionID: 2}, {ExtensionID: 3}}
	rec := records{
		groups: map[int64]ringgroups.RingGroup{
			1: {ID: 1, Strategy: ringgroups.StrategyRingAll, RingSeconds: 25, Members: members,
				NoAnswer: &calling.Destination{Kind: "voicemail", ID: "9"}},
			2: {ID: 2, Strategy: ringgroups.StrategyHunt, RingSeconds: 10, Members: members},
			3: {ID: 3, Strategy: ringgroups.StrategyRingAll, RingSeconds: 25,
				Members:  []ringgroups.Member{{ExtensionID: 3}},
				NoAnswer: &calling.Destination{Kind: "voicemail", ID: "9"}},
		},
		queues: map[int64]queuestore.Queue{
			1: {ID: 1, MaxWaitSeconds: 90, TimeoutDestination: &calling.Destination{Kind: "voicemail", ID: "9"}, Strategy: "ring_all"},
			2: {ID: 2, Strategy: "ring_all"},
		},
		exts: map[int64]calling.Extension{
			1: {ID: 1, Number: "201", Name: "Jonas Weber", RingSeconds: 20},
			2: {ID: 2, Number: "202", Name: "Lea Brandt"},
			3: {ID: 3, Number: "203", Name: "Lukas Meyer"},
		},
		boxes: map[int64]voicemail.Box{
			1: {ID: 11, Enabled: true, TakeUnanswered: true},
			3: {ID: 13, Enabled: true, TakeUnanswered: true},
		},
	}
	trunk := engine.Trunk{ID: "1", Enabled: true, Inbound: true}
	r := &engine.Routing{Trunks: map[string]engine.Trunk{"1": trunk}, DIDs: map[string]engine.DID{}}
	var dids []calling.DID
	add := func(number, kind, id string) {
		r.DIDs[number] = engine.DID{Number: number, TrunkID: "1", Destination: engine.Ref{Kind: engine.DestinationKind(kind), ID: id}}
		dids = append(dids, calling.DID{ID: int64(len(dids) + 1), Number: number, TrunkID: 1})
	}
	add("+493023125600", ringgroups.KindRingGroup, "1")
	add("+493023125601", ringgroups.KindRingGroup, "2")
	add("+493023125602", ringgroups.KindRingGroup, "3")
	add("+493023125700", "queue", "1")
	add("+493023125701", "queue", "2")
	add("+493023125201", calling.KindExtension, "1")
	add("+493023125202", calling.KindExtension, "2")
	add("+493023125203", calling.KindExtension, "3")

	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	states := map[string]forwarding.State{
		// Lea is on do not disturb and sends callers to her mobile.
		"2": {ExtensionID: "2", Status: forwarding.DND, Profiles: map[forwarding.Status]forwarding.Profile{
			forwarding.DND: {Status: forwarding.DND, Forward: forwarding.Rules{NoAnswer: forwarding.Rule{
				External: &forwarding.Target{Kind: forwarding.KindMyMobile}}}}}},
	}
	s := Sources{Routing: r, Records: rec, Now: now,
		Statuses: func(_ context.Context, id string) (forwarding.State, error) {
			if st, ok := states[id]; ok {
				return st, nil
			}
			return forwarding.DefaultState(id), nil
		},
		// Lukas has no device online.
		Online: func(id, _ int64) (int, bool) {
			if id == 3 {
				return 0, true
			}
			return 1, true
		},
	}
	paths, err := Paths(context.Background(), s, dids)
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		kind, id, when string
		after          int
	}
	cases := []want{
		{"voicemail", "9", WhenNoAnswer, 25},            // ring all: the group's ring time
		{KindEnd, "", WhenNoAnswer, 20},                 // hunt: ten seconds for each of the two online
		{"voicemail", "9", WhenAtOnce, 0},               // no member online: straight to no-answer
		{"voicemail", "9", WhenNoAnswer, 90},            // the queue's maximum wait
		{},                                              // a queue without one: the caller waits
		{KindPersonalVoicemail, "11", WhenNoAnswer, 20}, // Jonas's ring time, then his box
		{forwarding.KindMyMobile, "2", WhenAtOnce, 0},   // do not disturb rings nothing
		{KindPersonalVoicemail, "13", WhenAtOnce, 0},    // no device online
	}
	for i, w := range cases {
		p := paths[i]
		if w.kind == "" {
			if len(p.Open) != 1 {
				t.Errorf("%s: %+v", p.Number, p.Open)
			}
			continue
		}
		if len(p.Open) != 2 {
			t.Errorf("%s: %+v", p.Number, p.Open)
			continue
		}
		got := p.Open[1]
		if got.Kind != w.kind || got.ID != w.id || got.When != w.when || got.AfterSeconds != w.after {
			t.Errorf("%s: next %+v, want %+v", p.Number, got, w)
		}
	}
	if !paths[7].Open[0].Offline || !paths[2].Open[0].Offline || paths[5].Open[0].Offline || paths[0].Open[0].Offline {
		t.Errorf("offline: ext3=%+v group3=%+v ext1=%+v group1=%+v", paths[7].Open[0], paths[2].Open[0], paths[5].Open[0], paths[0].Open[0])
	}
	if paths[0].Closed != nil || paths[0].Schedule != nil {
		t.Errorf("a number without office hours: %+v", paths[0])
	}
}

func TestAPathOnALineThatIsOffRefusesCalls(t *testing.T) {
	r := &engine.Routing{Trunks: map[string]engine.Trunk{"1": {ID: "1", Enabled: false, Inbound: true}},
		DIDs: map[string]engine.DID{"+493023125100": {Number: "+493023125100", TrunkID: "1",
			Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "1"}}}}
	paths, err := Paths(context.Background(), Sources{Routing: r, Records: records{}}, []calling.DID{{ID: 1, Number: "+493023125100", TrunkID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if got := paths[0].Open; len(got) != 1 || got[0].Kind != KindRefuse || got[0].Reason != ReasonLineOff {
		t.Errorf("path %+v", got)
	}
}

func TestPhoneAppsPresenceVisibilityAndSeparateMenuSchedules(t *testing.T) {
	rec := records{
		menus: map[int64]ivr.Menu{
			1: {ID: 1, DepartmentID: 1, Name: "Support menu", TimeoutSeconds: 8,
				OfficeHours: calling.OfficeHours{ScheduleID: "2", ClosedDestination: &calling.Destination{Kind: "voicemail", ID: "9"}}},
		},
		exts: map[int64]calling.Extension{
			1: {ID: 1, DepartmentID: 1, Number: "201", Name: "Jonas Weber", RingSeconds: 20},
			2: {ID: 2, DepartmentID: 2, Number: "301", Name: "Hidden Presence", RingSeconds: 20},
		},
		boxes: map[int64]voicemail.Box{
			1: {ID: 11, Enabled: true, TakeUnanswered: true},
			2: {ID: 12, Enabled: true, TakeUnanswered: true},
		},
	}
	r := &engine.Routing{
		MultiCompany: true,
		Trunks: map[string]engine.Trunk{
			"1": {ID: "1", Enabled: true, Inbound: true, Departments: map[string]int{"1": 0}},
			"2": {ID: "2", Enabled: false, Inbound: true, Departments: map[string]int{"2": 0}},
		},
		DIDs: map[string]engine.DID{
			"+493023125101": {Number: "+493023125101", TrunkID: "1", Destination: engine.Ref{Kind: calling.KindExtension, ID: "1"}},
			"+493023125102": {Number: "+493023125102", TrunkID: "1", Destination: engine.Ref{Kind: calling.KindExtension, ID: "2"}},
			"+493023125103": {Number: "+493023125103", TrunkID: "1", Destination: engine.Ref{Kind: ivr.Kind, ID: "1"},
				Hours: engine.Hours{Schedule: "1", Holiday: engine.Ref{Kind: "voicemail", ID: "8"}}},
			"+493023125104": {Number: "+493023125104", TrunkID: "1", Destination: engine.Ref{Kind: ivr.Kind, ID: "1"}},
			"+493023125105": {Number: "+493023125105", TrunkID: "2", Destination: engine.Ref{Kind: calling.KindExtension, ID: "1"}},
		},
	}
	dids := []calling.DID{
		{ID: 1, Number: "+493023125101", TrunkID: 1, DepartmentID: 1},
		{ID: 2, Number: "+493023125102", TrunkID: 1, DepartmentID: 1},
		{ID: 3, Number: "+493023125103", TrunkID: 1, DepartmentID: 1},
		{ID: 4, Number: "+493023125104", TrunkID: 1, DepartmentID: 1},
		{ID: 5, Number: "+493023125105", TrunkID: 2, DepartmentID: 1},
	}
	s := Sources{
		Routing: r,
		Records: rec,
		Now:     time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC),
		// Both extensions have 0 SIP registrations, yet 1 has a wakeable phone app and 2's presence is not seen.
		Online: func(id, _ int64) (int, bool) {
			if id == 2 {
				return 0, false
			}
			return 0, true
		},
		Wakeable: func(id int64) bool { return id == 1 },
		Grants: access.TestGrants(map[int64][]string{
			1: {"number.view", "extension.view", "ivr.view", "trunk.view"},
			2: {"extension.view"},
		}),
	}
	paths, err := Paths(context.Background(), s, dids)
	if err != nil {
		t.Fatal(err)
	}
	// 1. Sleeping phone app woken by push: not marked offline, rings for 20s before voicemail.
	if paths[0].Open[0].Offline || len(paths[0].Open) != 2 || paths[0].Open[1].When != WhenNoAnswer || paths[0].Open[1].AfterSeconds != 20 {
		t.Errorf("wakeable phone app: %+v", paths[0].Open)
	}
	// 2. Presence not seen: even with extension.view, offline state is not leaked through WhenAtOnce.
	if paths[1].Open[0].Offline || len(paths[1].Open) != 2 || paths[1].Open[1].When != WhenNoAnswer {
		t.Errorf("unseen presence leaked offline state: %+v", paths[1].Open)
	}
	// 3. Number on Schedule 1 pointing to Menu on Schedule 2: Schedule 1's Closed track stays Open (Menu), not Schedule 2's Closed.
	if paths[2].Closed != nil || len(paths[2].Holiday) != 1 || paths[2].Holiday[0].ID != "8" {
		t.Errorf("menu on another schedule mixed into number's schedule: closed=%+v holiday=%+v", paths[2].Closed, paths[2].Holiday)
	}
	// 4. Number without a schedule pointing to Menu on Schedule 2: follows the menu's own schedule.
	if len(paths[3].Closed) != 1 || paths[3].Closed[0].ID != "9" {
		t.Errorf("menu with sole schedule: closed=%+v", paths[3].Closed)
	}
	// 5. Trunk 2 is assigned only to department 2, while caller's trunk.view reaches department 1 only: reason is hidden.
	if len(paths[4].Open) != 1 || paths[4].Open[0].Kind != KindRefuse || paths[4].Open[0].Reason != "" {
		t.Errorf("line_off leaked across department trunk scope: %+v", paths[4].Open)
	}
}

// A sleeping phone app counts as reachable on a number's path only while
// its person's status lets a call wake it (#400), in a ring group too; do
// not disturb rings nothing whatever its push says.
func TestAPathCountsASleepingAppOnlyWhenItsStatusWakesIt(t *testing.T) {
	rec := records{
		groups: map[int64]ringgroups.RingGroup{1: {ID: 1, Strategy: ringgroups.StrategyRingAll, RingSeconds: 25, Members: []ringgroups.Member{{ExtensionID: 1}}}},
		exts:   map[int64]calling.Extension{1: {ID: 1, Number: "201", Name: "Jonas Weber", RingSeconds: 20}},
	}
	r := &engine.Routing{Trunks: map[string]engine.Trunk{"1": {ID: "1", Enabled: true, Inbound: true}}, DIDs: map[string]engine.DID{
		"+493023125600": {Number: "+493023125600", TrunkID: "1", Destination: engine.Ref{Kind: engine.DestinationKind(ringgroups.KindRingGroup), ID: "1"}},
		"+493023125201": {Number: "+493023125201", TrunkID: "1", Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "1"}},
	}}
	dids := []calling.DID{{ID: 1, Number: "+493023125600", TrunkID: 1}, {ID: 2, Number: "+493023125201", TrunkID: 1}}
	for _, c := range []struct {
		status           forwarding.Status
		push             bool
		group, extension bool
	}{
		{forwarding.Available, true, false, false},
		{forwarding.Available, false, true, true},
		{forwarding.DND, true, false, true},
	} {
		p := forwarding.DefaultProfile(c.status)
		p.Push = c.push
		paths, err := Paths(context.Background(), Sources{Routing: r, Records: rec, Now: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC),
			Online: func(int64, int64) (int, bool) { return 0, true }, Wakeable: func(int64) bool { return true },
			Statuses: func(context.Context, string) (forwarding.State, error) {
				return forwarding.State{ExtensionID: "1", Status: c.status, Profiles: map[forwarding.Status]forwarding.Profile{c.status: p}}, nil
			}}, dids)
		if err != nil {
			t.Fatal(err)
		}
		if got := paths[0].Open[0].Offline; got != c.group {
			t.Errorf("%s, push %v: ring group offline %v, want %v", c.status, c.push, got, c.group)
		}
		if got := paths[1].Open[0].Offline; got != c.extension {
			t.Errorf("%s, push %v: extension offline %v, want %v", c.status, c.push, got, c.extension)
		}
	}
}
