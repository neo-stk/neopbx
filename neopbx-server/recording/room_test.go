package recording

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// oneRoom is a conference room 800 without a PIN, in the default
// department.
type oneRoom struct{ room engine.ConferenceRoom }

func (o *oneRoom) ConferenceRoom(_ context.Context, id string) (engine.ConferenceRoom, bool, error) {
	return o.room, id == o.room.ID, nil
}
func (o *oneRoom) CheckPIN(string, string) engine.ConferenceRole { return engine.ConferenceParticipant }

type roomNumber struct{ engine.Directory }

func (d roomNumber) ResolveNumber(ctx context.Context, n string) (engine.Destination, error) {
	if n == "800" {
		return engine.Destination{Kind: engine.DestinationConferenceRoom, ID: "1", Number: n}, nil
	}
	return d.Directory.ResolveNumber(ctx, n)
}

// roomWorld is the harness with the room, its row in the store, and four
// phones: 201 to 203 in department 1, 204 in department 2.
type roomWorld struct {
	*harness
	stops      *stopFailer
	a, b, c, d *fake.Phone
}

func newRoomWorld(t *testing.T, rules ...Rule) *roomWorld {
	t.Helper()
	w := &roomWorld{stops: &stopFailer{}}
	w.harness = newEngineHarness(t, rules, func(c *engine.Config) {
		w.stops.install(c)
		c.Directory = roomNumber{c.Directory}
		c.Conferences = &engine.Conferences{
			Source:    &oneRoom{engine.ConferenceRoom{ID: "1", Number: "800", Name: "Weekly call", DepartmentID: "1"}},
			Companion: func() engine.ConferenceCompanion { return w.svc.Room() },
		}
	})
	if _, err := w.db.Exec(context.Background(), `INSERT INTO conference_rooms (id, department_id, number, name, created_at, updated_at)
		VALUES (1, (SELECT MIN(id) FROM departments), '800', 'Weekly call', ?, ?)`, store.TimeValue(start), store.TimeValue(start)); err != nil {
		t.Fatal(err)
	}
	w.svc.SetRooms(func() { w.eng.ConferencesChanged() })
	w.a = w.phone(w.ext("1", "201", "1"), "a1", fake.Behaviour{})
	w.b = w.phone(w.ext("2", "202", "1"), "b1", fake.Behaviour{})
	w.c = w.phone(w.ext("3", "203", "1"), "c1", fake.Behaviour{})
	w.d = w.phone(w.ext("4", "204", "2"), "d1", fake.Behaviour{})
	return w
}

func roomRule(mode, announcement string) Rule {
	return Rule{ID: "9", DepartmentID: "1", Name: "Weekly call", Enabled: true, AppliesTo: AppliesConferenceRoom, TargetID: "1",
		Direction: DirectionAll, Mode: mode, Announcement: announcement}
}

// state is how the room is recorded, and who is in it.
func (w *roomWorld) state() (engine.ConferenceRecording, int) {
	w.t.Helper()
	s, err := w.eng.Conference(context.Background(), "1")
	if err != nil {
		w.t.Fatal(err)
	}
	return s.Recording, len(s.Members)
}

func (w *roomWorld) wantRecorded(want bool, when string) {
	w.t.Helper()
	if s, _ := w.state(); s.Recording != want {
		w.t.Fatalf("%s: recording %v, want %v (%+v)", when, s.Recording, want, s)
	}
}

func (w *roomWorld) control(action string) error {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return w.svc.ControlRoom(ctx, w.eng, "1", action, "1", 0)
}

// said counts how often a prompt played into the room or to a person.
func (w *roomWorld) said(key string) int {
	n := 0
	for _, a := range w.ast.Actions() {
		if strings.HasPrefix(a, "play") && strings.Contains(a, "sound:"+key) {
			n++
		}
	}
	return n
}

// The room hears the notice before its recording starts, a person who
// comes later hears it before they enter, and the recording ends when only
// one is left. It belongs to the room and its department and lists no
// parties, so being in the room gives nobody access to it.
func TestAConferenceIsRecordedAfterEveryoneHeardTheNotice(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.settle()
	w.wantRecorded(false, "alice alone")
	w.b.Dial("800")
	w.settle()
	if s, _ := w.state(); s.Recording || !s.Announcing {
		t.Fatalf("while the notice plays: %+v", s)
	}
	w.advance(5 * time.Second)
	w.wantRecorded(true, "after the notice")

	// Carol hears it at the door: she is not in the room yet
	w.c.Dial("800")
	w.settle()
	if _, n := w.state(); n != 2 || w.a.TalksTo(w.c) {
		t.Fatalf("carol is in the room before she heard the notice (%d people)", n)
	}
	w.advance(5 * time.Second)
	if _, n := w.state(); n != 3 || !w.a.TalksTo(w.c) {
		t.Fatalf("carol is not in the room after the notice (%d people)", n)
	}
	w.wantRecorded(true, "with carol")
	if n := w.said("recording.notice"); n != 2 {
		t.Errorf("the notice played %d times, want once for the room and once for carol", n)
	}
	w.c.HangUp()
	w.advance(time.Second)
	w.wantRecorded(true, "carol left")
	w.b.HangUp()
	w.settle()
	w.wantRecorded(false, "one left")
	w.a.HangUp()
	w.advance(time.Second)

	rows := w.recordings()
	if len(rows) != 1 {
		t.Fatalf("%d recordings", len(rows))
	}
	r := rows[0]
	if r.State != StateReady || r.ConferenceRoomID != "1" || r.DepartmentID != "1" || r.CallID != "" || r.Reason != ReasonRule ||
		r.From.Name != "Weekly call" || r.From.Number != "800" || r.Channels != 1 {
		t.Errorf("recording %+v", r)
	}
	if len(r.ExtensionIDs) != 0 {
		t.Errorf("the recording lists parties, who could then hear it: %v", r.ExtensionIDs)
	}
	for _, id := range []string{"c1", "c2", "c3"} {
		rec, _ := w.journal.Get(id)
		i := slices.IndexFunc(rec.Segments, func(s engine.Segment) bool { return s.Kind == "recording" && s.RecordingID == r.ID })
		if i < 0 || rec.Segments[i].EndedAt.IsZero() {
			t.Errorf("call %s has no closed recording segment: %+v", id, rec.Segments)
		}
	}
}

// Without a rule of its own a room is never recorded, whatever the rules
// say about calls.
func TestARoomIsRecordedOnlyByItsOwnRule(t *testing.T) {
	w := newRoomWorld(t, Rule{ID: "1", Enabled: true, AppliesTo: AppliesServer, Direction: DirectionAll, Mode: ModeAlways},
		Rule{ID: "2", Enabled: true, AppliesTo: AppliesExtension, TargetID: "1", Direction: DirectionAll, Mode: ModeAlways})
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(10 * time.Second)
	w.wantRecorded(false, "without a rule of the room")
	if err := w.control(ActionStart); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("a start without a rule: %v", err)
	}
	if n := len(w.recordings()); n != 0 {
		t.Errorf("%d recordings", n)
	}
}

// Someone a rule protects enters only once the recording has stopped, and
// it stays off while they are in the room.
func TestAProtectedPersonStopsTheRecordingBeforeTheyEnter(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNone),
		Rule{ID: "2", Enabled: true, AppliesTo: AppliesExtension, TargetID: "3", Direction: DirectionAll, Mode: ModeNever, Protect: true})
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(time.Second)
	w.wantRecorded(true, "before carol")
	// Asterisk does not stop it: carol does not come in
	w.stops.failAll()
	w.c.Dial("800")
	w.advance(10 * time.Second)
	if _, n := w.state(); n != 2 {
		t.Fatalf("carol entered while Asterisk still recorded (%d people)", n)
	}
	w.stops.fail = nil
	w.c.Dial("800")
	w.advance(time.Second)
	if _, n := w.state(); n != 3 {
		t.Fatalf("%d people after the recording stopped, want 3", n)
	}
	w.wantRecorded(false, "with carol")
	w.advance(10 * time.Second)
	w.wantRecorded(false, "later with carol")
	w.c.HangUp()
	w.advance(time.Second)
	w.wantRecorded(true, "carol left")
}

// Whoever objects during the notice, in the room or at the door, is not
// recorded: nothing is while they are there.
func TestAnObjectionKeepsTheRoomFromBeingRecorded(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNoticeKey))
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(5 * time.Second)
	w.wantRecorded(true, "nobody objected")
	w.c.Dial("800")
	w.settle()
	w.c.SendDTMF(DefaultObjectionKey)
	w.advance(time.Second)
	if _, n := w.state(); n != 3 {
		t.Fatalf("carol objected and is not in the room (%d people)", n)
	}
	w.wantRecorded(false, "carol objected at the door")
	w.c.HangUp()
	w.settle()
	if s, _ := w.state(); s.Recording || !s.Announcing {
		t.Fatalf("after carol left the room hears the notice again first: %+v", s)
	}
	w.a.SendDTMF(DefaultObjectionKey)
	w.advance(10 * time.Second)
	w.wantRecorded(false, "alice objected in the room")
}

// A moderator starts and stops an on-demand recording; the rule decides
// whether they may.
func TestAModeratorStartsAndStopsTheRecordingOfARoom(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeOnDemand, AnnounceNone))
	w.a.Dial("800")
	w.settle()
	if err := w.control(ActionStart); !errors.Is(err, ErrRoomQuiet) {
		t.Errorf("a start with one person: %v", err)
	}
	w.b.Dial("800")
	w.advance(time.Second)
	w.wantRecorded(false, "nobody started it")
	if s, _ := w.state(); !s.MayStart || s.MayStop {
		t.Errorf("before the start %+v", s)
	}
	if err := w.control(ActionStart); err != nil {
		t.Fatal(err)
	}
	w.wantRecorded(false, "the room hears that it is recorded first")
	w.advance(5 * time.Second)
	w.wantRecorded(true, "started")
	if s, _ := w.state(); s.MayStart || !s.MayStop {
		t.Errorf("while it runs %+v", s)
	}
	if err := w.control(ActionStop); err != nil {
		t.Fatal(err)
	}
	w.advance(10 * time.Second)
	w.wantRecorded(false, "stopped")
	if rows := w.recordings(); len(rows) != 1 || rows[0].Reason != ReasonOnDemand || rows[0].StartedByExtensionID != "1" {
		t.Errorf("recordings %+v", rows)
	}
	w.stops.failAll()
	if err := w.control(ActionStart); err != nil {
		t.Fatal(err)
	}
	w.advance(5 * time.Second)
	if err := w.control(ActionStop); !errors.Is(err, ErrStopFailed) {
		t.Errorf("a stop Asterisk refuses: %v", err)
	}
	if err := w.control(ActionStart); !errors.Is(err, ErrStopFailed) {
		t.Errorf("a start next to a recording that still runs: %v", err)
	}
}

// A recording stops when its rule is switched off, and a rule that begins
// to ask for a notice makes the room hear it before the recording goes on.
func TestARoomsRecordingFollowsAChangedRule(t *testing.T) {
	w := newRoomWorld(t)
	ctx := context.Background()
	row := RuleRow{Name: "Weekly call", Enabled: true, AppliesTo: AppliesConferenceRoom, TargetID: "1", Mode: ModeAlways}
	if err := CheckRule(ctx, w.db, &row); err != nil {
		t.Fatal(err)
	}
	if row.DepartmentID != "1" {
		t.Errorf("the rule belongs to department %q, not the room's", row.DepartmentID)
	}
	row, err := CreateRule(ctx, w.db, row, start)
	if err != nil {
		t.Fatal(err)
	}
	change := func(fn func(*RuleRow)) {
		t.Helper()
		fn(&row)
		if row, err = UpdateRule(ctx, w.db, row, start); err != nil {
			t.Fatal(err)
		}
		w.svc.Changed()
		w.settle()
		w.settle()
	}
	w.svc.Changed()
	w.settle()
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(time.Second)
	w.wantRecorded(true, "by the rule")
	change(func(r *RuleRow) { r.Announcement = AnnounceNotice })
	if s, _ := w.state(); s.Recording || !s.Announcing {
		t.Fatalf("the rule asks for a notice nobody heard yet: %+v", s)
	}
	w.advance(5 * time.Second)
	w.wantRecorded(true, "after the notice")
	change(func(r *RuleRow) { r.Enabled = false })
	w.wantRecorded(false, "the rule is off")
	if n := len(w.recordings()); n != 2 {
		t.Errorf("%d recordings, want 2", n)
	}
}

// The recording goes on in one file across a server restart, and what the
// people said and did about it holds.
func TestARoomsRecordingGoesOnAcrossARestart(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(5 * time.Second)
	w.wantRecorded(true, "before the restart")
	w.restart()
	w.svc.SetRooms(func() { w.eng.ConferencesChanged() })
	w.advance(5 * time.Second)
	w.wantRecorded(true, "after the restart")
	if n := w.said("recording.notice"); n != 1 {
		t.Errorf("the notice played %d times", n)
	}
	w.a.HangUp()
	w.b.HangUp()
	w.advance(2 * time.Second)
	rows := w.recordings()
	if len(rows) != 1 || rows[0].State != StateReady {
		t.Fatalf("recordings %+v", rows)
	}
	if rows[0].DurationMS < 4000 {
		t.Errorf("the file holds %d ms, not both sides of the restart", rows[0].DurationMS)
	}
}

// A room whose notice cannot play is not recorded, and the moderator who
// started it is told.
func TestARoomWhoseNoticeCannotPlayIsNotRecorded(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeOnDemand, AnnounceNotice))
	w.svc.o.Notice = func(string, string) ([]string, error) { return nil, errors.New("no voice pack") }
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(time.Second)
	if err := w.control(ActionStart); !errors.Is(err, ErrNoticeFailed) {
		t.Errorf("the start answered %v", err)
	}
	w.advance(10 * time.Second)
	w.wantRecorded(false, "without a notice")
}

func TestDecideRoomFollowsTheRulesOfThePeopleInIt(t *testing.T) {
	person := func(ext, dept string) RoomPerson {
		return RoomPerson{Facts: Facts{Direction: DirectionInternal, DepartmentID: dept, Parties: []Party{{ExtensionID: ext, DepartmentID: dept}}}}
	}
	outside := RoomPerson{Facts: Facts{Direction: DirectionInbound, TrunkID: "1", DepartmentID: "1"}}
	notice := Rule{ID: "2", Enabled: true, AppliesTo: AppliesTrunk, TargetID: "1", Direction: DirectionInbound, Mode: ModeOnDemand, Announcement: AnnounceNoticeKey}
	for name, c := range map[string]struct {
		rules  []Rule
		people []RoomPerson
		want   RoomDecision
	}{
		"off":            {[]Rule{roomRule(ModeNever, AnnounceNone)}, []RoomPerson{person("1", "1")}, RoomDecision{Announcement: AnnounceNone}},
		"always":         {[]Rule{roomRule(ModeAlways, AnnounceNone)}, []RoomPerson{person("1", "1")}, RoomDecision{Auto: true, Announcement: AnnounceNone}},
		"another room's": {[]Rule{{ID: "9", Enabled: true, AppliesTo: AppliesConferenceRoom, TargetID: "2", Mode: ModeAlways}}, nil, RoomDecision{Announcement: AnnounceNone}},
		"the line asks for a notice": {[]Rule{roomRule(ModeAlways, AnnounceNone), notice}, []RoomPerson{person("1", "1"), outside},
			RoomDecision{Auto: true, Announcement: AnnounceNoticeKey, ObjectionKey: DefaultObjectionKey}},
		"someone said no": {[]Rule{roomRule(ModeAlways, AnnounceNone)}, []RoomPerson{person("1", "1"), {Refused: true}},
			RoomDecision{Blocked: true, Announcement: AnnounceNone}},
		"an emergency call": {[]Rule{roomRule(ModeOnDemand, AnnounceNone)}, []RoomPerson{{Facts: Facts{Emergency: true}}},
			RoomDecision{Blocked: true, Announcement: AnnounceNone}},
	} {
		Sort(c.rules)
		got := DecideRoom(c.rules, "1", c.people)
		got.Rule = nil
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
