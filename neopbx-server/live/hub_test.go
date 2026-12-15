package live

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
)

// lookup is a directory of two extensions in department 7 with a device
// each, a trunk of departments 7 and 9 and one of no department.
type lookup struct{}

func (lookup) DeviceByResource(_ context.Context, r string) (engine.Device, error) {
	switch r {
	case "dev-11":
		return engine.Device{ID: "11", ExtensionID: "1", Name: "Desk"}, nil
	case "dev-21":
		return engine.Device{ID: "21", ExtensionID: "2", Name: "Desk"}, nil
	case "dev-31":
		return engine.Device{ID: "31", ExtensionID: "3", Name: "Desk"}, nil
	}
	return engine.Device{}, engine.ErrUnknown
}

func (lookup) Extension(_ context.Context, id string) (engine.Extension, error) {
	switch id {
	case "1":
		return engine.Extension{ID: "1", Number: "201", Name: "Alice Example", DepartmentID: "7"}, nil
	case "2":
		return engine.Extension{ID: "2", Number: "202", Name: "Bob Example", DepartmentID: "7"}, nil
	case "3":
		return engine.Extension{ID: "3", Number: "203", Name: "Kim Example", DepartmentID: "7"}, nil
	}
	return engine.Extension{}, engine.ErrUnknown
}

func (lookup) Routing(context.Context) (*engine.Routing, error) {
	return &engine.Routing{Trunks: map[string]engine.Trunk{
		"3": {ID: "3", Name: "Main line", Departments: map[string]int{"7": 0, "9": 2}},
		"4": {ID: "4", Name: "Spare line"},
	}}, nil
}

type hubTest struct {
	t   *testing.T
	hub *Hub
	sub *events.Subscriber
	bus *events.Bus
}

func newHubTest(t *testing.T) *hubTest {
	t.Helper()
	bus := events.NewBus()
	h := NewHub(Options{Bus: bus, Lookup: lookup{}, Now: func() time.Time { return time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC) }})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go h.Run(ctx)
	return &hubTest{t: t, hub: h, bus: bus, sub: bus.SubscribeBuffered(BusType, 1000)}
}

// messages returns what the hub published so far.
func (ht *hubTest) messages() []*Message {
	ht.t.Helper()
	if err := ht.hub.Sync(context.Background()); err != nil {
		ht.t.Fatal(err)
	}
	var out []*Message
	for {
		select {
		case ev := <-ht.sub.Ch:
			out = append(out, ev.Payload.(*Message))
		default:
			return out
		}
	}
}

func types(ms []*Message) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Type)
	}
	return out
}

func snap(state engine.CallState) *engine.CallSnapshot {
	s := &engine.CallSnapshot{
		ID: "c1", State: state, Direction: engine.DirectionOutbound, DepartmentID: "7", TrunkID: "3",
		From:      engine.Party{ExtensionID: "1", Extension: "201", Name: "Alice Example", DeviceID: "11", Number: "201"},
		To:        engine.Party{Number: "+493023125000", TrunkID: "3"},
		StartedAt: time.Date(2026, 12, 5, 8, 59, 0, 0, time.UTC),
	}
	return s
}

func TestCallMessagesCarryTheTrunkNameAndTheirAudience(t *testing.T) {
	ht := newHubTest(t)
	ht.hub.Publish(engine.LiveEvent{Type: engine.LiveCallStarted, Call: snap(engine.CallRouting)})
	ms := ht.messages()
	if len(ms) == 0 || ms[0].Type != TypeCallStarted {
		t.Fatalf("messages %v", types(ms))
	}
	c := ms[0].Call
	if c.TrunkName != "Main line" || c.From.Extension != "201" || c.Outcome != "" {
		t.Errorf("call %+v", c)
	}
	a := ms[0].Audience
	if a.Permission != "call.view" || a.Department != 7 || len(a.Extensions) != 1 || a.Extensions[0] != "1" {
		t.Errorf("audience %+v", a)
	}
}

func TestPresenceFollowsTheCallsAndTheRegistrations(t *testing.T) {
	ht := newHubTest(t)
	ht.hub.DeviceRegistered("dev-21", true)
	ms := ht.messages()
	if got := types(ms); len(got) != 2 || got[0] != TypeDevice || got[1] != TypePresence {
		t.Fatalf("after the registration: %v", got)
	}
	if p := ms[1].Extension; p.State != PresenceIdle || p.RegisteredDevices != 1 || p.Extension != "202" {
		t.Errorf("presence %+v", p)
	}
	// Alice calls Bob: Alice is busy at once, Bob rings, then both talk.
	call := snap(engine.CallRinging)
	call.Direction, call.TrunkID = engine.DirectionInternal, ""
	call.To = engine.Party{ExtensionID: "2", Extension: "202", Name: "Bob Example", Number: "202"}
	ht.hub.Publish(engine.LiveEvent{Type: engine.LiveCallRinging, Call: call})
	presence := map[string]string{}
	for _, m := range ht.messages() {
		if m.Extension != nil {
			presence[m.Extension.Extension] = m.Extension.State
		}
	}
	if presence["201"] != PresenceOnCall || presence["202"] != PresenceRinging {
		t.Errorf("while ringing %v", presence)
	}
	answered := *call
	answered.State = engine.CallTalking
	answered.AnsweredBy = &engine.Party{ExtensionID: "2", DeviceID: "21"}
	answered.Parties = []engine.Party{call.From, *answered.AnsweredBy}
	ht.hub.Publish(engine.LiveEvent{Type: engine.LiveCallAnswered, Call: &answered})
	ms = ht.messages()
	var got *Call
	for _, m := range ms {
		if m.Extension != nil {
			presence[m.Extension.Extension] = m.Extension.State
		}
		if m.Call != nil {
			got = m.Call
		}
	}
	if presence["202"] != PresenceOnCall {
		t.Errorf("after the answer %v", presence)
	}
	if got == nil || got.AnsweredBy == nil || got.AnsweredBy.Name != "Bob Example" || got.AnsweredBy.Extension != "202" {
		t.Errorf("answered by %+v", got)
	}
	held := answered
	held.Held = true
	ht.hub.Publish(engine.LiveEvent{Type: engine.LiveCallHeld, Call: &held})
	for _, m := range ht.messages() {
		if m.Extension != nil {
			presence[m.Extension.Extension] = m.Extension.State
		}
	}
	if presence["202"] != PresenceOnHold || presence["201"] != PresenceOnHold {
		t.Errorf("while held %v", presence)
	}
	ended := held
	ended.State, ended.Held, ended.EndedBy, ended.Outcome = engine.CallEnded, false, engine.EndedByCaller, engine.OutcomeAnswered
	ended.EndedAt = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	ht.hub.Publish(engine.LiveEvent{Type: engine.LiveCallEnded, Call: &ended})
	ms = ht.messages()
	for _, m := range ms {
		if m.Extension != nil {
			presence[m.Extension.Extension] = m.Extension.State
		}
		if m.Call != nil && (m.Call.Outcome != "answered" || m.Call.EndedBy != "caller" || m.Call.EndedAt == nil) {
			t.Errorf("ended call %+v", m.Call)
		}
	}
	// Bob's desk phone is registered; Alice has none registered.
	if presence["202"] != PresenceIdle || presence["201"] != PresenceOffline {
		t.Errorf("after the end %v", presence)
	}
	if n := len(ht.hub.Snapshot().Calls); n != 0 {
		t.Errorf("%d calls left in the state", n)
	}
}

func TestAnUnchangedStateIsNotPublishedAgain(t *testing.T) {
	ht := newHubTest(t)
	ht.hub.DeviceRegistered("dev-11", true)
	if n := len(ht.messages()); n != 2 {
		t.Fatalf("first registration: %d messages", n)
	}
	ht.hub.DeviceRegistered("dev-11", true)
	ht.hub.DevicesRegistered(map[string]bool{"dev-11": true})
	if ms := ht.messages(); len(ms) != 0 {
		t.Errorf("the same registration again: %v", types(ms))
	}
	// Not in the list after a connect: no longer registered.
	ht.hub.DevicesRegistered(map[string]bool{})
	ms := ht.messages()
	if len(ms) != 2 || ms[0].Device == nil || ms[0].Device.Registered {
		t.Errorf("after a connect without the device: %v", types(ms))
	}
	// A device nobody heard of going offline says nothing.
	ht.hub.DeviceRegistered("dev-21", false)
	if ms := ht.messages(); len(ms) != 0 {
		t.Errorf("an unknown device offline: %v", types(ms))
	}
}

func TestTrunkStatesComeFromTheRegistrationOrTheReach(t *testing.T) {
	ht := newHubTest(t)
	up, down := true, false
	ht.hub.TrunksRegistered(map[string]Registration{"trk-3": {Status: "Registered"}})
	ms := ht.messages()
	if len(ms) != 1 || ms[0].Trunk.State != TrunkUp || ms[0].Trunk.Name != "Main line" {
		t.Fatalf("registered: %+v", ms)
	}
	// Seen in the trunk's departments, as GET /api/trunks lists it
	if a := ms[0].Audience; a.Permission != "trunk.view" || !slices.Equal(a.Departments, []int64{7, 9}) || a.Department != 0 {
		t.Errorf("audience of trunk 3: %+v", a)
	}
	ht.hub.TrunksRegistered(map[string]Registration{"trk-3": {Status: "Registered"}})
	if ms := ht.messages(); len(ms) != 0 {
		t.Errorf("the same registration again: %v", types(ms))
	}
	ht.hub.TrunksRegistered(map[string]Registration{"trk-3": {Status: "Rejected", Reachable: &up}})
	if ms := ht.messages(); len(ms) != 1 || ms[0].Trunk.State != TrunkDown {
		t.Errorf("rejected: %+v", ms)
	}
	ht.hub.TrunksRegistered(map[string]Registration{"trk-4": {Reachable: &down}, "dev-1": {Status: "Registered"}})
	if ms := ht.messages(); len(ms) != 1 || ms[0].Trunk.ID != "4" || ms[0].Trunk.State != TrunkDown {
		t.Errorf("unreachable trunk without registration: %+v", ms)
	} else if a := ms[0].Audience; len(a.Departments) != 0 || a.Department != 0 {
		// No department: only system roles see it
		t.Errorf("audience of trunk 4: %+v", a)
	}
	if st, ok := ht.hub.TrunkOf("3"); !ok || st.State != TrunkDown {
		t.Errorf("state of trunk 3: %+v %v", st, ok)
	}
}

func TestTheLinkIsPublishedOnlyWhenItChanges(t *testing.T) {
	ht := newHubTest(t)
	ht.hub.Publish(engine.LiveEvent{Type: engine.LiveAsteriskRestored})
	ht.hub.Publish(engine.LiveEvent{Type: engine.LiveAsteriskRestored})
	ht.hub.Publish(engine.LiveEvent{Type: engine.LiveAsteriskLost})
	ms := ht.messages()
	if len(ms) != 2 || !ms[0].Link.Connected || ms[1].Link.Connected || ms[1].Audience.Permission != "" {
		t.Errorf("link messages %+v", ms)
	}
}

func TestAFullQueueDropsAndCounts(t *testing.T) {
	h := NewHub(Options{Bus: events.NewBus(), Lookup: lookup{}})
	for range QueueSize + 5 {
		h.DeviceRegistered("dev-11", true)
	}
	if h.Dropped() != 5 {
		t.Errorf("dropped %d, want 5", h.Dropped())
	}
	var nilHub *Hub
	nilHub.Publish(engine.LiveEvent{Type: engine.LiveCallStarted})
	if nilHub.Dropped() != 0 || len(nilHub.Snapshot().Calls) != 0 {
		t.Error("a nil hub holds something")
	}
}

func TestTrunkStateKeepsItsSinceAndCountsItsCalls(t *testing.T) {
	bus := events.NewBus()
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	h := NewHub(Options{Bus: bus, Lookup: lookup{}, Now: func() time.Time { return now }})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go h.Run(ctx)
	ht := &hubTest{t: t, hub: h, bus: bus, sub: bus.SubscribeBuffered(BusType, 1000)}

	h.TrunksRegistered(map[string]Registration{"trk-3": {Status: "Registered"}})
	ms := ht.messages()
	if len(ms) != 1 || ms[0].Trunk.Since == nil || !ms[0].Trunk.Since.Time.Equal(now) {
		t.Fatalf("first state: %+v", ms)
	}
	// The same state later keeps its since
	now = now.Add(time.Hour)
	h.TrunksRegistered(map[string]Registration{"trk-3": {Status: "Registered", Reachable: new(true)}})
	if ms := ht.messages(); len(ms) != 1 || !ms[0].Trunk.Since.Time.Equal(now.Add(-time.Hour)) {
		t.Errorf("same state, new reach: %+v", ms)
	}
	// Down: since moves
	h.TrunksRegistered(map[string]Registration{"trk-3": {Status: "Rejected", Reachable: new(true)}})
	if ms := ht.messages(); len(ms) != 1 || !ms[0].Trunk.Since.Time.Equal(now) {
		t.Errorf("down: %+v", ms)
	}

	// A call on the trunk: trunk.calls with one call, the state unchanged
	h.Publish(engine.LiveEvent{Type: engine.LiveCallStarted, Call: snap(engine.CallRinging)})
	ms = ht.messages()
	var calls []*Message
	for _, m := range ms {
		if m.Type == TypeTrunkCalls {
			calls = append(calls, m)
		}
	}
	if len(calls) != 1 || calls[0].Trunk.CallsUp != 1 || calls[0].Trunk.State != TrunkDown || calls[0].Trunk.ID != "3" {
		t.Fatalf("call started: %+v", calls)
	}
	if a := calls[0].Audience; a.Permission != "trunk.view" || !slices.Equal(a.Departments, []int64{7, 9}) {
		t.Errorf("audience of trunk.calls: %+v", a)
	}
	// Answered: the count stays, nothing new about the trunk
	h.Publish(engine.LiveEvent{Type: engine.LiveCallAnswered, Call: snap(engine.CallTalking)})
	for _, m := range ht.messages() {
		if m.Trunk != nil {
			t.Errorf("answered call told about the trunk: %+v", m.Trunk)
		}
	}
	h.Publish(engine.LiveEvent{Type: engine.LiveCallEnded, Call: snap(engine.CallEnded)})
	calls = nil
	for _, m := range ht.messages() {
		if m.Type == TypeTrunkCalls {
			calls = append(calls, m)
		}
	}
	if len(calls) != 1 || calls[0].Trunk.CallsUp != 0 {
		t.Errorf("call ended: %+v", calls)
	}
	if st, _ := h.TrunkOf("3"); st.CallsUp != 0 || st.State != TrunkDown || !st.Since.Time.Equal(now) {
		t.Errorf("trunk after the call: %+v", st)
	}
}

// A connection test marks a trunk as testing and back without moving its
// state or its since.
func TestATrunkUnderTestKeepsItsStateAndSince(t *testing.T) {
	bus := events.NewBus()
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	h := NewHub(Options{Bus: bus, Lookup: lookup{}, Now: func() time.Time { return now }})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go h.Run(ctx)
	ht := &hubTest{t: t, hub: h, bus: bus, sub: bus.SubscribeBuffered(BusType, 1000)}

	h.TrunksRegistered(map[string]Registration{"trk-3": {Status: "Registered"}})
	ht.messages()
	since := now
	now = now.Add(time.Hour)
	h.TrunkTesting("trk-3", true)
	ms := ht.messages()
	if len(ms) != 1 || ms[0].Type != TypeTrunkTesting || !ms[0].Trunk.Testing || ms[0].Trunk.State != TrunkUp || !ms[0].Trunk.Since.Time.Equal(since) {
		t.Fatalf("test started: %+v", ms)
	}
	// Whatever the registration says meanwhile keeps the testing mark
	h.TrunksRegistered(map[string]Registration{"trk-3": {Status: "Registered", Reachable: new(true)}})
	if ms := ht.messages(); len(ms) != 1 || !ms[0].Trunk.Testing {
		t.Errorf("during the test: %+v", ms)
	}
	h.TrunkTesting("trk-3", false)
	ms = ht.messages()
	if len(ms) != 1 || ms[0].Trunk.Testing || ms[0].Trunk.State != TrunkUp || !ms[0].Trunk.Since.Time.Equal(since) {
		t.Fatalf("test ended: %+v", ms)
	}
	if got, _ := h.TrunkOf("3"); got.Testing || !got.Since.Time.Equal(since) {
		t.Errorf("the hub keeps %+v", got)
	}
}

// A line's first state after a start began when the event log says, if
// it is the state the log last wrote; else the hub cannot tell, and its
// since is when the hub first saw it, marked as at least. A line made
// after the start, and every change the hub sees, has its own time (#876).
func TestTrunkSinceSurvivesARestartWhereTheLogKnowsIt(t *testing.T) {
	bus := events.NewBus()
	start := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	now := start
	h := NewHub(Options{Bus: bus, Lookup: lookup{}, Now: func() time.Time { return now }})
	wentDown := start.Add(-3 * time.Hour)
	h.SeedTrunks(map[string]TrunkMark{
		"3": {State: TrunkDown, At: wentDown},
		"4": {State: TrunkDown, At: wentDown},
		"5": {},
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go h.Run(ctx)
	ht := &hubTest{t: t, hub: h, bus: bus, sub: bus.SubscribeBuffered(BusType, 1000)}
	h.TrunksRegistered(map[string]Registration{
		"trk-3": {Status: "Rejected"},   // still down: since the log's time
		"trk-4": {Status: "Registered"}, // up again: since at least now
		"trk-5": {Status: "Registered"}, // nothing in the log
		"trk-6": {Status: "Registered"}, // made after the start
	})
	ht.messages()
	want := map[string]struct {
		at      time.Time
		atLeast bool
	}{"3": {wentDown, false}, "4": {start, true}, "5": {start, true}, "6": {start, false}}
	for id, w := range want {
		st, ok := h.TrunkOf(id)
		if !ok || st.Since == nil || !st.Since.Time.Equal(w.at) || st.SinceAtLeast != w.atLeast {
			t.Errorf("trunk %s: %+v (since %v), want %s at least %v", id, st, st.Since, w.at, w.atLeast)
		}
	}
	// A change the hub sees has its own time, and the seed is used once.
	now = start.Add(time.Minute)
	h.TrunksRegistered(map[string]Registration{"trk-4": {Status: "Rejected"}, "trk-3": {Status: "Registered"}})
	ht.messages()
	for _, id := range []string{"3", "4"} {
		if st, _ := h.TrunkOf(id); st.Since == nil || !st.Since.Time.Equal(now) || st.SinceAtLeast {
			t.Errorf("trunk %s after a change: %+v", id, st)
		}
	}
}

// A blind transfer: Alice talks to Bob, Bob hands her on to Kim, whose
// phone rings, then Kim answers. Alice stays on the call throughout; Bob
// leaves it and gets it taken off his own views; the presence follows who
// is on the call and who it rings for (decision P144).
func TestATransferredCallFollowsWhoIsOnItAndWhoItRingsFor(t *testing.T) {
	ht := newHubTest(t)
	alice := engine.Party{ExtensionID: "1", Extension: "201", Name: "Alice Example", DeviceID: "11", Number: "201"}
	bob := engine.Party{ExtensionID: "2", Extension: "202", Name: "Bob Example", DeviceID: "21", Number: "202"}
	kim := engine.Party{ExtensionID: "3", Extension: "203", Name: "Kim Example", DeviceID: "31", Number: "203"}
	call := snap(engine.CallTalking)
	call.Direction, call.TrunkID, call.To = engine.DirectionInternal, "", bob
	call.AnsweredBy, call.Parties = &bob, []engine.Party{alice, bob}
	for _, dev := range []string{"dev-11", "dev-21", "dev-31"} {
		ht.hub.DeviceRegistered(dev, true)
	}
	presence := map[string]string{}
	step := func(what string, ev engine.LiveEventType, s *engine.CallSnapshot, want map[string]string, audience []string) []*Message {
		t.Helper()
		ht.hub.Publish(engine.LiveEvent{Type: ev, Call: s})
		ms := ht.messages()
		for _, m := range ms {
			if m.Extension != nil {
				presence[m.Extension.Extension] = m.Extension.State
			}
			if m.Call != nil && m.Type == string(ev) && !slices.Equal(m.Audience.Extensions, audience) {
				t.Errorf("%s: the call goes to %v, want %v", what, m.Audience.Extensions, audience)
			}
		}
		for ext, state := range want {
			if presence[ext] != state {
				t.Errorf("%s: %s is %q, want %q (%v)", what, ext, presence[ext], state, presence)
			}
		}
		return ms
	}
	step("Alice talks to Bob", engine.LiveCallAnswered, call,
		map[string]string{"201": PresenceOnCall, "202": PresenceOnCall, "203": PresenceIdle}, []string{"1", "2"})
	// Kim's phone rings; Alice waits on the line
	ringing := *call
	ringing.State, ringing.Parties = engine.CallRinging, nil
	ringing.OnCallIDs, ringing.RingingForIDs = []string{"1"}, []string{"3"}
	ms := step("while Kim rings", engine.LiveCallTransferred, &ringing,
		map[string]string{"201": PresenceOnCall, "202": PresenceIdle, "203": PresenceRinging}, []string{"1", "3"})
	var left *Message
	for _, m := range ms {
		if m.Type == TypeCallEnded {
			left = m
		}
	}
	if left == nil || !slices.Equal(left.Audience.Extensions, []string{"2"}) || left.Audience.UnlessPermission != "call.view" ||
		len(left.Call.Parties) != 2 || left.Call.Parties[1].ExtensionID != "2" {
		t.Fatalf("Bob's view is not cleared with what he saw: %+v", left)
	}
	// Kim answers
	talking := *call
	talking.Parties = []engine.Party{alice, kim}
	step("after Kim answers", engine.LiveCallAnswered, &talking,
		map[string]string{"201": PresenceOnCall, "203": PresenceOnCall}, []string{"1", "3"})
	// The call ends: its end goes to Alice and Kim
	ended := talking
	ended.State, ended.Parties = engine.CallEnded, nil
	ended.EndedAt = time.Date(2026, 12, 5, 9, 1, 0, 0, time.UTC)
	step("at the end", engine.LiveCallEnded, &ended, map[string]string{"201": PresenceIdle, "203": PresenceIdle}, []string{"1", "3"})
}
