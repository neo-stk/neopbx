package recording

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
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
	if n == "801" {
		return engine.Destination{Kind: "detour", Number: n}, nil
	}
	return d.Directory.ResolveNumber(ctx, n)
}

// detour is a destination that leads into the room, as a call flow does.
type detour struct{}

func (detour) Resolve(*engine.Call, engine.Ref) (engine.Application, error) { return detour{}, nil }
func (detour) Name() string                                                 { return "detour" }
func (detour) Enter(c *engine.Call) {
	c.SendTo(engine.Ref{Kind: engine.DestinationConferenceRoom, ID: "1"})
}
func (detour) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (detour) Timer(*engine.Call, string)                      {}
func (detour) Leave(*engine.Call)                              {}

// roomWorld is the harness with the room, its row in the store, and four
// phones: 201 to 203 in department 1, 204 in department 2.
type roomWorld struct {
	*harness
	stops      *stopFailer
	a, b, c, d *fake.Phone
	lastKey    bool // the notice missOnce asked for last
}

func newRoomWorld(t *testing.T, rules ...Rule) *roomWorld {
	t.Helper()
	return newRoomWorldWith(t, func(*engine.Config) {}, rules...)
}

func newRoomWorldWith(t *testing.T, change func(*engine.Config), rules ...Rule) *roomWorld {
	t.Helper()
	w := &roomWorld{stops: &stopFailer{}}
	w.harness = newEngineHarness(t, rules, func(c *engine.Config) {
		w.stops.install(c)
		c.Directory = roomNumber{c.Directory}
		c.Conferences = &engine.Conferences{
			Source:    &oneRoom{engine.ConferenceRoom{ID: "1", Number: "800", Name: "Weekly call", DepartmentID: "1"}},
			Companion: func() engine.ConferenceCompanion { return w.svc.Room() },
		}
		change(c)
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
	return w.svc.ControlRoom(ctx, w.eng, "1", action, "1", 7)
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

// lostEntry is a room that is recorded, started by a moderator, whose entry
// the database did not take before the server stopped.
func lostEntry(t *testing.T) (w *roomWorld, id string) {
	t.Helper()
	w = newRoomWorld(t, roomRule(ModeOnDemand, AnnounceNotice))
	rules := []Rule{roomRule(ModeOnDemand, AnnounceNotice)}
	rules[0].RetentionDays = 7
	w.svc.rulesV.Store(&rules)
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(2 * time.Second)
	accept := w.rejectRows()
	if err := w.control(ActionStart); err != nil {
		t.Fatal(err)
	}
	w.advance(8 * time.Second)
	w.wantRecorded(true, "before the restart")
	accept()
	w.svc.mu.Lock()
	w.svc.queue = nil
	w.svc.mu.Unlock()
	if len(w.svc.pend) != 1 || len(w.recordings()) != 0 {
		t.Fatalf("waiting %+v, entries %+v", w.svc.pend, w.recordings())
	}
	for id = range w.svc.pend {
	}
	return w, id
}

func (w *roomWorld) restartRoom() {
	w.t.Helper()
	w.restart()
	w.svc.SetRooms(func() { w.eng.ConferencesChanged() })
	w.advance(2 * time.Second)
}

// live reports whether Asterisk still writes the room's recording.
func (w *roomWorld) live(id string) bool {
	w.t.Helper()
	is, err := w.ast.LiveRecording(w.t.Context(), NamePrefix+id+roomTrack)
	if err != nil {
		w.t.Fatal(err)
	}
	return is
}

// A room's recording whose entry was never written goes on after a restart as
// any other: it is listed, a moderator sees and stops it, and whoever comes
// in hears the notice (#2855).
func TestARoomsRecordingWithoutItsEntryIsTakenOver(t *testing.T) {
	w, id := lostEntry(t)
	w.restartRoom()
	w.wantRecorded(true, "after the restart")
	rows := w.recordings()
	if len(rows) != 1 || rows[0].ID != id || rows[0].State != StateRecording || rows[0].ConferenceRoomID != "1" || rows[0].Reason != ReasonOnDemand ||
		rows[0].StartedByExtensionID != "1" || rows[0].From.Number != "800" || rows[0].DepartmentID != "1" {
		t.Fatalf("listed: %+v", rows)
	}
	n := w.said("recording.notice")
	w.c.Dial("800")
	w.advance(3 * time.Second)
	if got := w.said("recording.notice"); got != n+1 {
		t.Errorf("who comes in after the restart heard %d notices, want one", got-n)
	}
	if err := w.control(ActionStop); err != nil {
		t.Fatal(err)
	}
	w.advance(20 * time.Second)
	rows = w.recordings()
	if len(rows) != 1 || rows[0].State != StateReady || rows[0].DurationMS < 9000 || rows[0].DurationMS > 14000 {
		t.Fatalf("after the stop: %+v", rows)
	}
	if want := rows[0].StartedAt.AddDate(0, 0, 7); rows[0].KeepUntil == nil || !rows[0].KeepUntil.Equal(want) {
		t.Errorf("kept until %v, want %v as its rule says", rows[0].KeepUntil, want)
	}
}

// One that the journal says was stopped is not taken over: Asterisk is asked
// to stop it again, and its file ends at that stop, whatever was said after.
func TestARoomsRecordingThatWasStoppedIsNotTakenOver(t *testing.T) {
	w, id := lostEntry(t)
	began := w.clk.Now().Add(-4 * time.Second)
	for i, call := range []string{"c1", "c2"} {
		if _, err := w.db.Exec(t.Context(), `INSERT INTO calls (id, department_id, direction, from_number, to_number, started_at) VALUES (?, 1, 'internal', '201', '800', ?)`,
			call, store.TimeValue(start)); err != nil {
			t.Fatal(err)
		}
		if _, err := w.db.Exec(t.Context(), `INSERT INTO call_segments (call_id, position, kind, started_at, target_kind, target_id) VALUES (?, 0, 'conference_room', ?, 'conference_room', '1')`,
			call, store.TimeValue(start)); err != nil {
			t.Fatal(err)
		}
		if _, err := w.db.Exec(t.Context(), `INSERT INTO call_segments (call_id, position, kind, started_at, ended_at, result, recording_id) VALUES (?, 1, 'recording', ?, ?, 'stopped', ?)`,
			call, store.TimeValue(began), store.TimeValue(began.Add(time.Duration(2+i)*time.Second)), id); err != nil {
			t.Fatal(err)
		}
	}
	w.restartRoom()
	w.advance(5 * time.Second)
	w.wantRecorded(false, "after the restart")
	if w.live(id) {
		t.Error("Asterisk still records the room")
	}
	if !w.svc.recover(t.Context()) {
		t.Fatal("not done")
	}
	if rows := w.recordings(); len(rows) != 1 || rows[0].ID != id || rows[0].State != StateReady || rows[0].ConferenceRoomID != "1" || rows[0].DurationMS != 3000 {
		t.Errorf("rows %+v; want the three seconds before the stop", rows)
	}
}

// One somebody deleted while it ran ends at the restart and does not come
// back, whether its entry was written at its start or later (#2836).
func TestADeletedRecordingOfARoomEndsAtTheRestart(t *testing.T) {
	for _, late := range []bool{false, true} {
		w, id := (*roomWorld)(nil), ""
		if late {
			w, id = lostEntry(t)
		} else {
			w = newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
			w.a.Dial("800")
			w.b.Dial("800")
			w.advance(5 * time.Second)
			id = w.recordings()[0].ID
			if _, err := w.db.Exec(t.Context(), `DELETE FROM recordings`); err != nil {
				t.Fatal(err)
			}
			rules := []Rule{roomRule(ModeOnDemand, AnnounceNotice)}
			w.svc.rulesV.Store(&rules) // or a new one starts at once
		}
		if err := auditlog.Write(t.Context(), w.db, auditlog.Actor{Via: auditlog.ViaSystem},
			auditlog.Entry{Action: "recording.deleted", TargetType: "recording", TargetID: id}); err != nil {
			t.Fatal(err)
		}
		w.restartRoom()
		w.advance(5 * time.Second)
		w.wantRecorded(false, "after the restart")
		if w.live(id) {
			t.Errorf("late entry %v: Asterisk still records the room", late)
		}
		w.svc.recover(t.Context())
		if rows := w.recordings(); len(rows) != 0 {
			t.Errorf("late entry %v: it is back: %+v", late, rows)
		}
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

// Whoever has the room on hold during the notice did not hear it: the
// recording stops as they come back and goes on once the room, with them,
// heard the notice (#2721).
func TestWhoeverMissesTheNoticeOnHoldHearsItBeforeTheyAreRecorded(t *testing.T) {
	for name, restart := range map[string]bool{"without a restart": false, "with a restart": true} {
		t.Run(name, func(t *testing.T) {
			w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
			w.a.Dial("800")
			w.b.Dial("800")
			w.settle()
			w.b.Hold()
			w.advance(5 * time.Second)
			w.wantRecorded(true, "bob is on hold and is not heard")
			notices := 2
			if restart {
				// Nobody saw whether he came back meanwhile: the notice plays
				// once more, and he misses it again
				w.restart()
				w.svc.SetRooms(func() { w.eng.ConferencesChanged() })
				w.advance(10 * time.Second)
				w.wantRecorded(true, "after the restart")
				notices = 3
			}
			w.b.Resume()
			w.settle()
			w.settle()
			if s, _ := w.state(); s.Recording || !s.Announcing {
				t.Fatalf("bob is back and did not hear the notice: %+v", s)
			}
			w.advance(5 * time.Second)
			w.wantRecorded(true, "after the second notice")
			// He has heard it now: a hold changes nothing any more
			w.b.Hold()
			w.advance(time.Second)
			w.b.Resume()
			w.advance(time.Second)
			w.wantRecorded(true, "after a hold later on")
			if n := w.said("recording.notice"); n != notices {
				t.Errorf("the notice played %d times, want %d", n, notices)
			}
			w.a.HangUp()
			w.b.HangUp()
			w.advance(2 * time.Second)
			if rows := w.recordings(); len(rows) != notices {
				t.Errorf("%d recordings, want one after each of the %d notices", len(rows), notices)
			}
		})
	}
}

// Someone who puts the room on hold for a part of the notice hears it
// again from the start, in the room and at its door.
func TestAHoldDuringTheNoticePlaysItAgain(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.b.Hold()
	w.settle()
	w.b.Resume()
	w.settle()
	if n := w.said("recording.notice"); n != 2 {
		t.Errorf("in the room the notice played %d times, want 2", n)
	}
	w.advance(5 * time.Second)
	w.wantRecorded(true, "after the whole notice")

	w.c.Dial("800")
	w.settle()
	w.c.Hold()
	w.settle()
	w.c.Resume()
	w.settle()
	// One notice ends, and the second plays before carol is in the room
	for w.said("recording.notice") < 4 {
		if _, n := w.state(); n != 2 {
			t.Fatal("carol is in the room before she heard the whole notice")
		}
		if next, ok := w.clk.Next(); ok {
			w.advance(next.Sub(w.clk.Now()))
		} else {
			t.Fatal("the notice does not play again")
		}
	}
	if _, n := w.state(); n != 2 {
		t.Fatal("carol is in the room while her notice plays again")
	}
	w.advance(5 * time.Second)
	if _, n := w.state(); n != 3 {
		t.Errorf("%d people in the room, want carol too", n)
	}
	w.wantRecorded(true, "with carol")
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

// Someone who waits at the door hears again when the rules ask for more
// than they heard: here someone else came in meanwhile whose line asks for
// a notice with a key.
func TestAPersonAtTheDoorHearsWhatTheRoomNeedsByThen(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice),
		Rule{ID: "2", Enabled: true, AppliesTo: AppliesExtension, TargetID: "4", Direction: DirectionAll, Mode: ModeOnDemand, Announcement: AnnounceNoticeKey})
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(5 * time.Second)
	w.d.Dial("800") // hears the notice with a key until 4 s
	w.advance(2 * time.Second)
	w.c.Dial("800") // the room needs a plain notice for carol, until 6 s
	w.advance(5 * time.Second)
	if n := w.said("recording.notice_key"); n < 2 {
		t.Fatalf("the notice with a key played %d times", n)
	}
	if _, n := w.state(); n != 3 || w.a.TalksTo(w.c) {
		t.Fatalf("carol came in after a notice without the key the room has now (%d people)", n)
	}
	w.c.SendDTMF(DefaultObjectionKey)
	w.advance(10 * time.Second)
	if _, n := w.state(); n != 4 {
		t.Fatalf("%d people, want 4", n)
	}
	w.wantRecorded(false, "carol objected")
}

// Someone who becomes protected while they wait at the door comes in once
// the recording has stopped.
func TestAPersonProtectedAtTheDoorIsNotRecorded(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(5 * time.Second)
	w.c.Dial("800")
	w.advance(time.Second)
	rules := []Rule{roomRule(ModeAlways, AnnounceNotice),
		{ID: "2", Enabled: true, AppliesTo: AppliesExtension, TargetID: "3", Direction: DirectionAll, Mode: ModeNever, Protect: true}}
	Sort(rules)
	w.svc.rulesV.Store(&rules)
	w.stops.failAll()
	w.advance(10 * time.Second)
	if _, n := w.state(); n != 2 {
		t.Fatalf("a protected person entered while Asterisk still recorded (%d people)", n)
	}
}

// withLine gives the world an outside line, trk-1.
func withLine(t *testing.T) func(*engine.Config) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	return func(c *engine.Config) {
		c.Routing = engine.StaticRouting{R: &engine.Routing{Plan: plan,
			Trunks:    map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Outbound: true, DialFormat: numbering.FormatE164}},
			Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
			Outbound:  []engine.OutboundRule{{ID: "1", TrunkIDs: []string{"1"}}}}}
		c.Destinations = engine.NewDestinations(30 * time.Second)
		c.Destinations.Register("detour", detour{})
	}
}

// A call to the emergency service or a help line that reaches a room by a
// detour is never recorded there: the recording stops before it comes in.
func TestAnEmergencyOrHelpLineCallIsNeverRecordedInARoom(t *testing.T) {
	for _, number := range []string{"112", "116123"} {
		t.Run(number, func(t *testing.T) {
			w := newRoomWorldWith(t, withLine(t), roomRule(ModeAlways, AnnounceNone))
			line := w.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
			w.a.Dial("800")
			w.b.Dial("800")
			w.advance(time.Second)
			w.wantRecorded(true, "before the call comes in")
			w.c.Dial(number)
			w.advance(2 * time.Second)
			if err := w.eng.Transfer(context.Background(), "c3", "3", "801"); err != nil {
				t.Fatal(err)
			}
			w.advance(5 * time.Second)
			if _, n := w.state(); n != 3 || !line.TalksTo(w.a) {
				t.Fatalf("the call did not reach the room (%d people)", n)
			}
			w.wantRecorded(false, "with the call in the room")
			w.advance(time.Minute)
			w.wantRecorded(false, "later")
		})
	}
}

// Someone in a recorded room moves to a phone number: the recording stops
// before that phone can be heard, everybody hears the notice, and the
// recording goes on. When it does not stop, the move is refused.
func TestAMoveToAPhoneNumberStopsTheRoomsRecordingFirst(t *testing.T) {
	const mobile = "+493023125990"
	for _, mode := range []string{ModeAlways, ModeOnDemand} {
		t.Run(mode, func(t *testing.T) {
			w := newRoomWorldWith(t, withLine(t), roomRule(mode, AnnounceNotice))
			line := w.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
			if _, err := w.db.Exec(t.Context(), `INSERT INTO accounts (id, username, email, created_at, updated_at) VALUES (7, 'mod', 'mod@example.com', ?, ?)`,
				store.TimeValue(start), store.TimeValue(start)); err != nil {
				t.Fatal(err)
			}
			w.a.Dial("800")
			w.b.Dial("800")
			w.advance(time.Second)
			if mode == ModeOnDemand {
				w.advance(5 * time.Second)
				if err := w.control(ActionStart); err != nil {
					t.Fatal(err)
				}
			}
			w.advance(10 * time.Second)
			w.wantRecorded(true, "before the move")
			move := func() {
				t.Helper()
				if _, err := w.eng.MoveCall(context.Background(), engine.MoveRequest{CallID: "c1", ExtensionID: "1", Number: mobile}); err != nil {
					t.Fatal(err)
				}
				w.advance(1500 * time.Millisecond)
			}
			w.stops.failAll()
			move()
			if line.TalksTo(w.b) || !w.a.TalksTo(w.b) {
				t.Fatal("the phone is in the room while Asterisk still records")
			}
			w.advance(10 * time.Second)
			w.stops.fail = nil
			if mode == ModeOnDemand {
				// The stop that failed is asked again, then started by hand
				_ = w.control(ActionStop)
				w.advance(5 * time.Second)
				if err := w.control(ActionStart); err != nil {
					t.Fatal(err)
				}
				w.advance(10 * time.Second)
			}
			w.advance(10 * time.Second)
			before := w.said("recording.notice")
			move()
			if s, n := w.state(); !line.TalksTo(w.b) || n != 2 || s.Recording {
				t.Fatalf("after the move: %+v, %d people, bob hears the phone %v", s, n, line.TalksTo(w.b))
			}
			w.advance(10 * time.Second)
			w.wantRecorded(true, "after the notice")
			if n := w.said("recording.notice"); n != before+1 {
				t.Errorf("the notice played %d times more, want once", n-before)
			}
			if mode == ModeOnDemand {
				var account sql.NullInt64
				if err := w.db.QueryRow(t.Context(), `SELECT started_by_account_id FROM recordings ORDER BY started_at DESC, id DESC LIMIT 1`).Scan(&account); err != nil || account.Int64 != 7 {
					t.Errorf("after the move it was started by %v, %v", account, err)
				}
			}
		})
	}
}

// Someone at the door who had their notice on hold hears it again before
// they enter, also when the room's own notice starts meanwhile.
func TestANoticeMissedAtTheDoorIsHeardWhateverTheRoomDoes(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.b.Hold()
	w.advance(5 * time.Second)
	w.wantRecorded(true, "bob is on hold")
	w.c.Dial("800")
	w.settle()
	w.c.Hold()
	w.settle()
	w.c.Resume()
	w.settle()
	// Bob is back: the room's notice starts while carol's still plays
	w.b.Resume()
	w.settle()
	w.settle()
	for w.said("recording.notice") < 4 {
		if _, n := w.state(); n != 2 {
			t.Fatal("carol is in the room before she heard the whole notice")
		}
		next, ok := w.clk.Next()
		if !ok {
			t.Fatal("carol's notice does not play again")
		}
		w.advance(next.Sub(w.clk.Now()))
	}
	if _, n := w.state(); n != 2 {
		t.Fatal("carol is in the room while her notice plays again")
	}
	w.advance(5 * time.Second)
	if _, n := w.state(); n != 3 {
		t.Errorf("%d people in the room, want carol too", n)
	}
	w.wantRecorded(true, "with carol")
}

// A phone may take the room off hold while the server has no connection to
// Asterisk: whoever missed the notice hears it once the connection is back.
func TestWhoeverComesBackFromHoldUnseenHearsTheNotice(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.b.Hold()
	w.advance(5 * time.Second)
	w.wantRecorded(true, "bob is on hold")
	w.ast.Disconnect()
	w.b.Resume()
	w.ast.Reconnect()
	w.settle()
	w.settle()
	if s, _ := w.state(); s.Recording || !s.Announcing {
		t.Fatalf("bob may be back and did not hear the notice: %+v", s)
	}
	w.advance(5 * time.Second)
	w.wantRecorded(true, "after the second notice")
	if n := w.said("recording.notice"); n != 2 {
		t.Errorf("the notice played %d times, want 2", n)
	}
}

// back starts the server again after stop, as restart does at once.
func (w *roomWorld) back() {
	w.t.Helper()
	w.startWith(w.newService())
	w.svc.SetRooms(func() { w.eng.ConferencesChanged() })
	w.advance(100 * time.Millisecond) // the room is rebuilt in a step of its own
	w.settle()
}

func (w *roomWorld) down() {
	w.t.Helper()
	w.stop()
	<-w.done
}

// wantFirst checks how long the first recording's file is: up to seconds,
// and at most a few seconds less (holdCheck).
func (w *roomWorld) wantFirst(seconds int64, when string) {
	w.t.Helper()
	rows := w.recordings()
	if len(rows) == 0 {
		w.t.Fatalf("%s: no recording", when)
	}
	first := rows[0]
	for _, r := range rows {
		if r.StartedAt.Before(first.StartedAt.Time) {
			first = r
		}
	}
	if ms := first.DurationMS; first.State != StateReady || ms > seconds*1000 || ms < seconds*1000-5000 {
		w.t.Errorf("%s: the file is %s with %d ms, want up to %d s", when, first.State, ms, seconds)
	}
}

// Bob misses the notice on hold and comes back while nobody sees it: what
// he says until he has heard the notice is in no file, whether the server
// or its connection was down, and whether he is still there afterwards
// (#2760).
func TestWhatSomeoneSaysUnseenBeforeTheNoticeIsCut(t *testing.T) {
	onHold := func(t *testing.T) *roomWorld {
		w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
		w.a.Dial("800")
		w.b.Dial("800")
		w.settle()
		w.b.Hold()
		w.advance(4 * time.Second)
		w.wantRecorded(true, "bob is on hold")
		w.advance(20 * time.Second) // heard from here on
		return w
	}
	t.Run("the server was down", func(t *testing.T) {
		w := onHold(t)
		w.down()
		w.b.Resume()
		w.clk.Advance(30 * time.Second)
		w.back()
		if s, _ := w.state(); s.Recording || !s.Announcing {
			t.Fatalf("the notice does not play again: %+v", s)
		}
		w.advance(10 * time.Second)
		w.wantRecorded(true, "after the notice")
		w.a.HangUp()
		w.b.HangUp()
		w.advance(2 * time.Second)
		w.wantFirst(20, "with a restart")
		w.wantAudited("recording.cut", `"reason":"notice_missed"`)
		if n := len(w.recordings()); n != 2 {
			t.Errorf("%d recordings, want one more after the notice", n)
		}
	})
	t.Run("everyone left before the server was back", func(t *testing.T) {
		w := onHold(t)
		w.down()
		w.b.Resume()
		w.clk.Advance(30 * time.Second)
		w.a.HangUp()
		w.b.HangUp()
		w.clk.Advance(time.Second)
		w.back()
		// Asterisk ends the recording of a bridge everyone left; the fake
		// has to be told
		if err := w.ast.StopRecording(context.Background(), NamePrefix+w.recordings()[0].ID+roomTrack); err != nil {
			t.Fatal(err)
		}
		w.svc.recover(context.Background())
		w.wantFirst(20, "ended without the server")
		w.wantAudited("recording.cut", `"reason":"notice_missed"`)
	})
	t.Run("the connection was lost", func(t *testing.T) {
		w := onHold(t)
		w.ast.Disconnect()
		w.settle()
		w.b.Resume()
		w.advance(30 * time.Second)
		w.ast.Reconnect()
		w.settle()
		w.settle()
		w.advance(10 * time.Second)
		w.a.HangUp()
		w.b.HangUp()
		w.advance(2 * time.Second)
		w.wantFirst(20, "with a lost connection")
	})
	t.Run("they left before the connection was back", func(t *testing.T) {
		w := onHold(t)
		w.c.Dial("800")
		w.advance(5 * time.Second)
		w.ast.Disconnect()
		w.settle()
		w.b.Resume()
		w.advance(30 * time.Second)
		w.b.HangUp()
		w.ast.Reconnect()
		w.settle()
		w.settle()
		w.advance(10 * time.Second)
		w.a.HangUp()
		w.c.HangUp()
		w.advance(2 * time.Second)
		w.wantFirst(25, "left unseen")
	})
	t.Run("the server saw everything", func(t *testing.T) {
		w := onHold(t)
		w.b.HangUp() // he never came back: nothing is cut
		w.settle()
		w.a.HangUp()
		w.advance(2 * time.Second)
		if rows := w.recordings(); len(rows) != 1 || rows[0].DurationMS < 19900 {
			t.Errorf("a file was cut although nobody came back unseen: %+v", rows)
		}
	})
	t.Run("whoever missed it left long before the restart", func(t *testing.T) {
		w := onHold(t)
		w.c.Dial("800")
		w.advance(5 * time.Second)
		w.b.HangUp()
		w.advance(10 * time.Second)
		w.down()
		w.clk.Advance(30 * time.Second)
		w.back()
		w.advance(5 * time.Second)
		w.wantRecorded(true, "nobody in the room missed the notice")
		w.a.HangUp()
		w.c.HangUp()
		w.advance(2 * time.Second)
		if rows := w.recordings(); len(rows) != 1 || rows[0].DurationMS < 60000 {
			t.Errorf("the file was cut although everyone heard the notice: %+v", rows)
		}
	})
}

// missNotice has a phone put the room on hold while the notice plays, and
// come back once the recording runs.
func (w *roomWorld) missNotice(p *fake.Phone) {
	w.t.Helper()
	p.Hold()
	w.advance(5 * time.Second)
	w.wantRecorded(true, "someone is on hold")
	p.Resume()
	w.settle()
	w.settle()
}

// The second time the same person comes back without having heard the notice,
// also from another call and across a restart, the recording goes on without
// them, at once and without a notice. The room's page, the recording and the
// audit log say so, and they cannot hold it up again in this conference (#2895).
func TestWhoeverKeepsMissingTheNoticeIsLeftOut(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.c.Dial("800")
	w.settle()
	w.missNotice(w.b)
	// Another person's turn does not count for bob
	w.missNotice(w.c)
	if s, _ := w.state(); len(s.LeftOut) != 0 || !s.Announcing {
		t.Fatalf("after one turn each: %+v", s)
	}
	w.advance(5 * time.Second)
	w.restart()
	w.svc.SetRooms(func() { w.eng.ConferencesChanged() })
	w.advance(5 * time.Second)
	w.wantRecorded(true, "after the restart")
	// He dials in again, and has the notice at the door on hold too
	w.b.HangUp()
	w.settle()
	w.b.Dial("800")
	w.settle()
	w.b.Hold()
	w.advance(5 * time.Second)
	w.wantRecorded(true, "bob is in the room on hold")
	notices := w.said("recording.notice")
	w.b.Resume()
	w.settle()
	w.settle()
	s, n := w.state()
	if !s.Recording || s.Announcing || s.Halted || len(s.LeftOut) != 1 || s.LeftOut[0] != "c4" || n != 3 || w.said("recording.notice") != notices {
		t.Fatalf("after bob's second time: %+v with %d people, %d notices", s, n, w.said("recording.notice")-notices)
	}
	w.advance(time.Second)
	in := w.recordedPhones()
	if !slices.Contains(in, "a1") || !slices.Contains(in, "c1") || slices.Contains(in, "b1") {
		t.Errorf("the recording holds %v, want alice and carol", in)
	}
	w.wantAudited("recording.left_out", `"extension_id":"2"`)
	w.wantTold("b1", 1, "after he was left out")
	// Neither a hold nor another call of his does anything to it
	id := w.running()
	for range 2 {
		w.b.Hold()
		w.advance(3 * time.Second)
		w.b.Resume()
		w.advance(time.Second)
	}
	w.b.HangUp()
	w.settle()
	if s, _ := w.state(); len(s.LeftOut) != 0 {
		t.Errorf("bob is gone: %+v", s)
	}
	w.b.Dial("800")
	w.settle()
	if s, n := w.state(); n != 3 || len(s.LeftOut) != 1 || w.running() != id || w.said("recording.notice") != notices {
		t.Errorf("bob called in again: %+v with %d people, recording %s, before %s", s, n, w.running(), id)
	}
	w.wantTold("b1", 2, "after two holds and another call")
	// Dave hears the notice at the door and is in the recording
	w.d.Dial("800")
	w.advance(6 * time.Second)
	if in := w.recordedPhones(); !slices.Contains(in, "d1") || slices.Contains(in, "b1") || w.running() != id {
		t.Errorf("with dave the recording holds %v", in)
	}
	w.a.HangUp()
	w.b.HangUp()
	w.c.HangUp()
	w.d.HangUp()
	w.advance(5 * time.Second)
	for _, r := range w.recordings() {
		if left := r.ID == id; left != (r.Cut != nil && r.Cut.Reason == CutLeftOut) || r.State != StateReady {
			t.Errorf("recording %s (%v): %s, %+v", r.ID, left, r.State, r.Cut)
		}
	}
	w.assertClean()
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(5 * time.Second)
	if s, _ := w.state(); !s.Recording || len(s.LeftOut) != 0 {
		t.Errorf("the next conference: %+v", s)
	}
}

// wantTold checks how often it was said that the conference is recorded without
// somebody, each time to this phone alone.
func (w *roomWorld) wantTold(phone string, times int, when string) {
	w.t.Helper()
	var to []string
	for _, a := range w.ast.Actions() {
		if strings.HasPrefix(a, "play") && strings.Contains(a, "sound:recording.left_out") {
			to = append(to, a)
		}
	}
	if len(to) != times {
		w.t.Errorf("%s: told %d times, want %d: %q", when, len(to), times, to)
	}
	for i, a := range to {
		// "play <id> channel:<channel> <media>"; a room's would go to a bridge
		id, one := strings.CutPrefix(strings.Fields(a)[2], "channel:")
		ch, err := w.ast.Channel(w.t.Context(), asterisk.ChannelID(id))
		if !one || err == nil && !strings.HasPrefix(ch.Name, "PJSIP/"+engine.EndpointPrefix+phone+"-") || err != nil && i == len(to)-1 {
			w.t.Errorf("%s: %q does not go to %s alone (%v)", when, a, phone, err)
		}
	}
}

// recordedPhones are the devices the running recording of the room listens to.
func (w *roomWorld) recordedPhones() (devices []string) {
	w.t.Helper()
	id := w.running()
	b, err := w.ast.Bridge(w.t.Context(), asterisk.BridgeID("mix-"+NamePrefix+id+roomTrack))
	if err != nil {
		w.t.Fatal(err)
	}
	for _, a := range w.ast.Actions() {
		f := strings.Fields(a)
		if f[0] != "snoop" || !slices.Contains(b.Channels, asterisk.ChannelID(f[1])) {
			continue
		}
		ch, err := w.ast.Channel(w.t.Context(), asterisk.ChannelID(f[3]))
		if err == nil {
			devices = append(devices, strings.SplitN(strings.TrimPrefix(ch.Name, "PJSIP/"+engine.EndpointPrefix), "-", 2)[0])
		}
	}
	return devices
}

func (w *roomWorld) running() string {
	w.t.Helper()
	for _, r := range w.recordings() {
		if r.State == StateRecording {
			return r.ID
		}
	}
	w.t.Fatal("nothing is recorded")
	return ""
}

// A server that stops leaves such a recording to the next one, which ends it:
// what it holds are people who heard the notice. The others hear it again, and
// bob stays left out.
func TestARecordingWithoutSomebodyBeginsAnewAfterARestart(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.c.Dial("800")
	w.settle()
	w.missNotice(w.b)
	w.missNotice(w.b)
	w.advance(10 * time.Second)
	first, notices := w.running(), w.said("recording.notice")
	w.restartRoom()
	if s, _ := w.state(); s.Recording || !s.Announcing || len(s.LeftOut) != 1 || w.said("recording.notice") != notices+1 {
		t.Fatalf("right after the restart: %+v", s)
	}
	w.advance(5 * time.Second)
	if in := w.recordedPhones(); w.running() == first || len(in) != 2 || slices.Contains(in, "b1") {
		t.Errorf("after the notice the recording holds %v", in)
	}
	w.wantTold("b1", 1, "across the restart")
	w.a.HangUp()
	w.b.HangUp()
	w.c.HangUp()
	w.advance(60 * time.Second)
	for _, r := range w.recordings() {
		if r.State != StateReady {
			t.Errorf("recording %s: %s %s", r.ID, r.State, r.Error)
		}
		if r.ID == first && (r.DurationMS < 9_000 || r.Cut == nil || r.Cut.Reason != CutLeftOut) {
			t.Errorf("the one before the restart: %d ms, %+v", r.DurationMS, r.Cut)
		}
	}
	w.assertClean()
}

// Whoever comes back without having heard the notice holds the recording up, and
// after the sixth time in a conference, whoever it was, nothing is recorded any
// more until a moderator records again. Everybody hears the notice then, so
// everybody is recorded, but who misses it once more is left out at once.
func TestAConferenceHeldUpTooOftenIsNotRecordedAnyMore(t *testing.T) {
	rule := roomRule(ModeAlways, AnnounceNotice)
	rule.AllowControl = true
	w := newRoomWorld(t, rule)
	for _, p := range []*fake.Phone{w.a, w.b, w.c, w.d} {
		p.Dial("800")
	}
	w.settle()
	for i, p := range []*fake.Phone{w.b, w.b, w.c, w.c, w.d, w.d} {
		if s, _ := w.state(); s.Halted {
			t.Fatalf("halted after %d", i)
		}
		w.missOnce(p)
	}
	if s, n := w.state(); s.Recording || s.Announcing || !s.Halted || !s.MayStart || n != 4 {
		t.Fatalf("after the sixth: %+v with %d people", s, n)
	}
	if w.said("recording.stopped") != 1 {
		t.Error("the room does not hear that the recording stopped")
	}
	w.wantAudited("recording.halted", `"extension_id":"4"`)
	w.advance(5 * time.Second)
	w.restart()
	w.svc.SetRooms(func() { w.eng.ConferencesChanged() })
	w.advance(5 * time.Second)
	if s, _ := w.state(); s.Recording || !s.Halted || s.Cut.Reason != CutHalted {
		t.Errorf("a restart forgot it: %+v", s)
	}
	if err := w.control(ActionStart); err != nil {
		t.Fatal(err)
	}
	w.advance(5 * time.Second)
	if s, _ := w.state(); !s.Recording || len(s.LeftOut) != 0 {
		t.Errorf("recorded again: %+v, want everybody in it", s)
	}
	notices := w.said("recording.notice") + w.said("recording.notice_key")
	w.b.HangUp()
	w.settle()
	w.b.Dial("800")
	w.settle()
	w.b.Hold()
	w.advance(5 * time.Second)
	w.b.Resume()
	w.settle()
	w.advance(time.Second)
	if in := w.recordedPhones(); len(in) != 3 || slices.Contains(in, "b1") || w.said("recording.notice")+w.said("recording.notice_key") != notices+1 {
		t.Errorf("bob missed it once more: the file holds %v", in)
	}
}

// refusesSnoops is an Asterisk that makes no listening channel, or none that
// goes into a bridge, as often as asked not to.
type refusesSnoops struct {
	asterisk.Port
	snoops, bridges atomic.Int32
}

func (p *refusesSnoops) Snoop(ctx context.Context, req asterisk.SnoopRequest) (asterisk.Channel, error) {
	if p.snoops.Add(-1) >= 0 {
		return asterisk.Channel{}, errors.New("refused")
	}
	return p.Port.Snoop(ctx, req)
}

func (p *refusesSnoops) AddToBridge(ctx context.Context, b asterisk.BridgeID, ch asterisk.ChannelID, o asterisk.BridgeOptions) error {
	if strings.HasPrefix(string(b), "mix-") && p.bridges.Add(-1) >= 0 {
		return errors.New("refused")
	}
	return p.Port.AddToBridge(ctx, b, ch, o)
}

// Asterisk does not add a person to a recording that leaves somebody out: it is
// asked again until they are in it, whatever else happens in the room.
func TestWhoeverIsNotAddedToTheRecordingIsAddedLater(t *testing.T) {
	for _, x := range []struct {
		snoops, bridges int32
		people          int
	}{{snoops: 3, people: 2}, {bridges: 3, people: 2}, {snoops: 1000}} {
		p := &refusesSnoops{}
		w := newRoomWorldWith(t, func(c *engine.Config) { p.Port, c.Asterisk = c.Asterisk, p }, roomRule(ModeAlways, AnnounceNotice))
		w.a.Dial("800")
		w.b.Dial("800")
		w.c.Dial("800")
		w.settle()
		w.missNotice(w.b)
		p.snoops.Store(x.snoops)
		p.bridges.Store(x.bridges)
		w.missNotice(w.b)
		w.advance(5 * time.Second)
		if in := w.recordedPhones(); len(in) != x.people || slices.Contains(in, "b1") {
			t.Errorf("%+v: the recording holds %v", x, in)
		}
		w.a.HangUp()
		w.b.HangUp()
		w.c.HangUp()
		w.advance(5 * time.Second)
		w.assertClean()
	}
}

// Whoever is recorded beside somebody left out stays so on the device they move
// the call to.
func TestADeviceMoveStaysInARecordingWithoutSomebody(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.phone(engine.Extension{ID: "1", Number: "201", Name: "Ext 201", DepartmentID: "1"}, "a2", fake.Behaviour{AnswerAfter: time.Second})
	w.a.Dial("800")
	w.b.Dial("800")
	w.c.Dial("800")
	w.settle()
	w.missNotice(w.b)
	w.missNotice(w.b)
	w.advance(2 * time.Second)
	id := w.running()
	if _, err := w.eng.MoveCall(t.Context(), engine.MoveRequest{CallID: "c1", ExtensionID: "1", DeviceID: "a2"}); err != nil {
		t.Fatal(err)
	}
	w.advance(3 * time.Second)
	in := w.recordedPhones()
	slices.Sort(in)
	if !slices.Equal(in, []string{"a2", "c1"}) || w.running() != id {
		t.Errorf("after the move the recording holds %v", in)
	}
}

// missOnce has a phone put the room on hold while the notice plays, or starts
// one with a restart of the rule's notice, and come back once it is over.
func (w *roomWorld) missOnce(p *fake.Phone) {
	w.t.Helper()
	if s, _ := w.state(); !s.Announcing {
		// Everybody heard it: the rules ask for more by now, or for less
		rules := slices.Clone(w.svc.rules())
		if rules[0].Announcement = AnnounceNoticeKey; w.lastKey {
			rules[0].Announcement = AnnounceNotice
		}
		w.lastKey = !w.lastKey
		w.svc.rulesV.Store(&rules)
		if err := w.eng.WithConference(w.t.Context(), "1", func(l *engine.LiveRoom, comp engine.ConferenceCompanion) error {
			r := comp.(*roomRecorder)
			r.span.level = -1
			r.Changed(l)
			return nil
		}); err != nil {
			w.t.Fatal(err)
		}
	}
	w.missNotice(p)
}

// halt lets bob miss the notice as the last one the conference bears, so the
// room is not recorded any more.
func (w *roomWorld) halt() {
	w.t.Helper()
	w.almostHalted()
	w.missNotice(w.b)
	if s, _ := w.state(); !s.Halted || s.Recording || s.Announcing {
		w.t.Fatalf("after three times: %+v", s)
	}
	w.advance(5 * time.Second)
}

func (w *roomWorld) almostHalted() {
	w.t.Helper()
	if err := w.eng.WithConference(w.t.Context(), "1", func(_ *engine.LiveRoom, comp engine.ConferenceCompanion) error {
		comp.(*roomRecorder).halts = maxHalts - 1
		return nil
	}); err != nil {
		w.t.Fatal(err)
	}
}

// The recording says that it ended because someone kept missing the notice,
// and where; the ones before it hold all that was recorded (#2795).
func TestAHaltedRecordingSaysSoOnItsRow(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.halt()
	rows := w.recordings()
	if len(rows) != 1 {
		t.Fatalf("%d recordings: %+v", len(rows), rows)
	}
	slices.SortFunc(rows, func(a, b Row) int { return a.StartedAt.Compare(b.StartedAt.Time) })
	for i, x := range rows {
		last := i == len(rows)-1
		if last != (x.Cut != nil) || last && (x.Cut.Reason != CutHalted || x.Cut.To != nil || x.Cut.From.Before(x.StartedAt.Time) || x.Cut.From.After(x.EndedAt.Time)) {
			t.Errorf("recording %d says %+v (%v to %v)", i+1, x.Cut, x.StartedAt, x.EndedAt)
		}
	}
}

// The notice is missed for the third time while it plays: the recording
// that ended for it is the last one, and says so.
func TestAHaltDuringTheNoticeMarksTheRecordingBeforeIt(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.missNotice(w.a)
	w.almostHalted()
	w.b.Hold()
	w.settle()
	w.b.Resume()
	w.settle()
	w.settle()
	s, _ := w.state()
	if !s.Halted || s.Cut.Reason != CutHalted {
		t.Fatalf("after three times: %+v", s)
	}
	w.advance(5 * time.Second)
	if rows := w.recordings(); len(rows) != 1 || rows[0].Cut == nil || rows[0].Cut.Reason != CutHalted {
		t.Errorf("the recording before the notice: %+v", rows)
	} else if d := rows[0].Cut.From.Sub(s.Cut.From).Abs(); d > time.Second {
		t.Errorf("the recording says that it ends %v away from where the room's page says", d)
	}
}

// A moderator stopped a recording and starts again, and bob misses the
// notice of that one for the third time: the stopped recording ended before,
// for another reason, and does not say that it was ended for him.
func TestAHaltDoesNotMarkARecordingAModeratorStoppedBefore(t *testing.T) {
	rule := roomRule(ModeAlways, AnnounceNotice)
	rule.AllowControl = true
	w := newRoomWorld(t, rule)
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.missNotice(w.b)
	w.advance(5 * time.Second)
	w.wantRecorded(true, "after bob's notice")
	w.almostHalted()
	if err := w.control(ActionStop); err != nil {
		t.Fatal(err)
	}
	w.advance(5 * time.Second)
	if err := w.control(ActionStart); err != nil {
		t.Fatal(err)
	}
	w.b.Hold()
	w.settle()
	w.b.Resume()
	w.settle()
	w.settle()
	if s, _ := w.state(); !s.Halted || s.Cut.Reason != "" {
		t.Errorf("after bob's third time: %+v", s)
	}
	w.advance(5 * time.Second)
	for _, r := range w.recordings() {
		if r.Cut != nil {
			t.Errorf("a recording that ended before says %+v", r.Cut)
		}
	}
}

// The server stops between the end of a recording for missed notices and the
// snapshot that says so: the recording's row does, and nothing is recorded
// until a moderator allows it.
func TestAHaltHoldsAcrossARestartWithAnOlderSnapshot(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(10 * time.Second)
	w.wantRecorded(true, "before the restart")
	id, now := w.recordings()[0].ID, w.clk.Now()
	if _, err := writeEnd(t.Context(), w.db, ended{ID: id, At: now, LimitMS: 3000, Cut: Cut{Reason: CutHalted, From: now}}); err != nil {
		t.Fatal(err)
	}
	w.restartRoom()
	w.advance(10 * time.Second)
	if s, _ := w.state(); s.Recording || s.Announcing || !s.Halted || !s.MayStart || s.Cut.Recording != id {
		t.Errorf("after the restart: %+v", s)
	}
}

// The notice cannot play when a moderator records again: they can try once
// more, also where a rule lets nobody control the recording.
func TestAModeratorTriesAgainWhenTheNoticeCouldNotPlay(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.halt()
	notice := w.svc.o.Notice
	w.svc.o.Notice = func(string, string) ([]string, error) { return nil, nil }
	if err := w.control(ActionStart); !errors.Is(err, ErrNoticeFailed) {
		t.Fatalf("without a notice: %v", err)
	}
	w.wantRecorded(false, "nobody heard a notice")
	w.svc.o.Notice = notice
	if s, _ := w.state(); !s.MayStart {
		t.Fatalf("a moderator cannot try again: %+v", s)
	}
	if err := w.control(ActionStart); err != nil {
		t.Fatal(err)
	}
	w.wantRecorded(false, "before the notice is over")
	w.advance(5 * time.Second)
	w.wantRecorded(true, "after the notice")
}

// A moderator undoes missed notices, never an objection: whoever objects to
// the notice they hear then is not recorded, whatever the moderator does, and
// the recording goes on only once they left and everybody heard it again.
func TestRecordingAgainDoesNotOverruleAnObjection(t *testing.T) {
	rule := roomRule(ModeAlways, AnnounceNoticeKey)
	rule.AllowControl = true
	w := newRoomWorld(t, rule)
	w.a.Dial("800")
	w.b.Dial("800")
	w.c.Dial("800")
	w.settle()
	w.halt()
	if err := w.control(ActionStart); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.c.SendDTMF(DefaultObjectionKey)
	w.advance(10 * time.Second)
	before := len(w.recordings())
	if s, _ := w.state(); s.Recording || s.Announcing || s.MayStart {
		t.Errorf("carol objected: %+v", s)
	}
	if err := w.control(ActionStart); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("a moderator records carol: %v", err)
	}
	w.restartRoom()
	w.advance(10 * time.Second)
	if err := w.control(ActionStart); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("after a restart: %v", err)
	}
	if n := len(w.recordings()); n != before {
		t.Errorf("%d recordings with carol in the room", n-before)
	}
	w.c.HangUp()
	w.settle()
	if s, _ := w.state(); s.Recording || !s.Announcing {
		t.Errorf("carol left, the others hear the notice first: %+v", s)
	}
	w.advance(10 * time.Second)
	w.wantRecorded(true, "carol left")
}

// The moments somebody had the room on hold are with Asterisk too: a server
// whose database takes none of them, and that does not see them come back,
// keeps nothing of them when everybody leaves meanwhile (#2896).
func TestNothingOfWhoMissedTheNoticeIsKeptWhenTheirMomentIsNotSaved(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	if _, err := w.db.Exec(t.Context(), `CREATE TRIGGER no_limit BEFORE UPDATE OF limit_ms ON recordings BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	w.b.Hold()
	w.advance(20 * time.Second)
	w.wantRecorded(true, "bob is on hold")
	w.down()
	if _, err := w.db.Exec(t.Context(), `DROP TRIGGER no_limit`); err != nil {
		t.Fatal(err)
	}
	w.b.Resume()
	w.clk.Advance(30 * time.Second)
	w.a.HangUp()
	w.b.HangUp()
	w.clk.Advance(time.Second)
	w.back()
	if err := w.ast.StopRecording(context.Background(), NamePrefix+w.recordings()[0].ID+roomTrack); err != nil {
		t.Fatal(err)
	}
	w.svc.recover(context.Background())
	w.wantFirst(16, "the database took no moment, Asterisk did")
}

// A moderator records again after the recording was ended for bob, also
// where a rule records the room and nobody may stop it: nobody is recorded
// before the whole room heard the notice from the start, somebody who
// hears an older one at the door included. Bob has no fresh turns: he is left out
// the next time (#2895).
func TestAModeratorRecordsAgainAfterMissedNotices(t *testing.T) {
	for _, announcement := range []string{AnnounceNotice, AnnounceNone} {
		t.Run(announcement, func(t *testing.T) {
			rule := roomRule(ModeAlways, AnnounceNotice)
			w := newRoomWorld(t, rule)
			w.a.Dial("800")
			w.b.Dial("800")
			w.settle()
			w.halt()
			before := len(w.recordings())
			prompt := "recording.notice"
			if announcement == AnnounceNone {
				// The rule asks for no notice by now: they hear one all the same
				prompt, rule.Announcement = "recording.started", AnnounceNone
				rules := []Rule{rule}
				w.svc.rulesV.Store(&rules)
			}
			heard := w.said(prompt)
			if err := w.control(ActionStart); err != nil {
				t.Fatalf("a moderator records again: %v", err)
			}
			w.settle()
			if s, _ := w.state(); s.Recording || !s.Announcing || s.Halted || w.said(prompt) != heard+1 {
				t.Fatalf("before the notice was over: %+v, played %d times", s, w.said(prompt)-heard)
			}
			w.advance(5 * time.Second)
			w.wantRecorded(true, "after the notice")
			if n := len(w.recordings()); n != before+1 {
				t.Errorf("%d new recordings, want one of its own", n-before)
			}
			heard = w.said(prompt)
			w.restartRoom()
			w.c.Dial("800")
			w.advance(10 * time.Second)
			if _, n := w.state(); n != 3 || w.said(prompt) != heard+1 {
				t.Errorf("%d people, and carol heard %d notices at the door", n, w.said(prompt)-heard)
			}
			w.b.HangUp()
			w.b.Dial("800")
			w.settle()
			w.b.Hold()
			w.advance(5 * time.Second)
			w.b.Resume()
			w.settle()
			w.settle()
			if s, _ := w.state(); s.Halted || !s.Recording || len(s.LeftOut) != 1 {
				t.Errorf("bob missed it once more: %+v", s)
			}
		})
	}
}

// Carol hears the notice at the door when the recording is ended for bob
// and recorded again at once: hers is an older one, so she hears it again.
func TestWhoeverHearsAnOlderNoticeAtTheDoorHearsItAgain(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.almostHalted()
	w.b.Hold()
	w.advance(5 * time.Second)
	w.wantRecorded(true, "bob is on hold")
	w.c.Dial("800")
	w.settle()
	heard := w.said("recording.notice")
	w.b.Resume()
	w.settle()
	w.settle()
	if s, n := w.state(); !s.Halted || n != 2 {
		t.Fatalf("after bob's third time: %+v with %d people", s, n)
	}
	if err := w.control(ActionStart); err != nil {
		t.Fatal(err)
	}
	w.advance(20 * time.Second)
	w.wantRecorded(true, "after the notices")
	if _, n := w.state(); n != 3 || w.said("recording.notice")-heard != 2 {
		t.Errorf("%d people, %d notices since: carol and the room each hear one", n, w.said("recording.notice")-heard)
	}
}

// speaker says each prompt by its key.
type speaker struct{}

func (speaker) Speak(_ *engine.Call, items ...engine.Say) ([]string, error) {
	var out []string
	for _, i := range items {
		out = append(out, "sound:"+i.Key)
	}
	return out, nil
}

// A key works while the notice plays, but what it says waits until the
// notice is over: nobody misses a part of it.
func TestAKeyDuringTheNoticeIsAnsweredAfterIt(t *testing.T) {
	w := newRoomWorldWith(t, func(c *engine.Config) { c.Conferences.Speak = speaker{}.Speak }, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.advance(10 * time.Second)
	w.b.Dial("800")
	w.advance(4 * time.Second)
	for i := 0; w.said("recording.notice") == 0; i++ {
		if i > 20 {
			t.Fatal("no notice")
		}
		w.advance(500 * time.Millisecond)
	}
	w.b.SendDTMF("1")
	w.settle()
	st, err := w.eng.Conference(context.Background(), "1")
	if err != nil || !st.Members[1].Muted || !st.Recording.Announcing {
		t.Fatalf("the key does not mute at once: %+v %v", st, err)
	}
	if w.said("conference.muted") != 0 {
		t.Error("bob hears his own prompt over the notice")
	}
	w.advance(5 * time.Second)
	w.wantRecorded(true, "after the notice")
	if n := w.said("conference.muted"); n != 1 {
		t.Errorf("the answer to the key played %d times after the notice", n)
	}
	if n := w.said("recording.notice"); n != 1 {
		t.Errorf("the notice played %d times", n)
	}
	w.b.SendDTMF("1")
	w.settle()
	if n := w.said("conference.unmuted"); n != 1 {
		t.Errorf("without a notice the answer comes at once, not %d times", n)
	}
}

// A notice that ends while the connection to Asterisk is down tells nobody
// that it ended: it plays again instead of holding up the room and the
// people at its door for ever.
func TestANoticeThatEndedUnseenPlaysAgain(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.ast.Disconnect()
	w.advance(10 * time.Second)
	w.ast.Reconnect()
	w.advance(10 * time.Second)
	w.wantRecorded(true, "the room's notice ended unseen")
	w.c.Dial("800")
	w.settle()
	w.ast.Disconnect()
	w.advance(10 * time.Second)
	w.ast.Reconnect()
	w.advance(10 * time.Second)
	if _, n := w.state(); n != 3 {
		t.Errorf("%d people in the room: carol waits at the door", n)
	}
}

// limitOf is where the row of the running recording ends its file.
func (w *roomWorld) limitOf() int64 {
	w.t.Helper()
	var ms int64
	if err := w.db.QueryRow(context.Background(), `SELECT limit_ms FROM recordings WHERE state = 'recording'`).Scan(&ms); err != nil {
		w.t.Fatal(err)
	}
	return ms
}

// The moment the row keeps is always at least one check old, whoever comes
// and goes: an event that says somebody is back may still be on its way.
func TestTheMomentKeptIsNeverTheLatest(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.c.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.b.Hold()
	w.advance(4 * time.Second)
	began := w.clk.Now()
	w.wantRecorded(true, "bob is on hold")
	// Dave hears the notice at the door on hold and comes in as bob goes
	w.d.Dial("800")
	w.settle()
	w.d.Hold()
	w.advance(3900 * time.Millisecond)
	w.b.HangUp()
	w.settle()
	w.advance(200 * time.Millisecond)
	if _, n := w.state(); n != 3 {
		t.Fatalf("%d people in the room, want dave", n)
	}
	entered := w.limitOf()
	for range 100 {
		w.advance(100 * time.Millisecond)
		ms := w.limitOf()
		if old := w.clk.Now().Sub(began) - time.Duration(ms)*time.Millisecond; ms != entered && old < holdCheck {
			t.Fatalf("the moment kept is %v old, want at least %v", old, holdCheck)
		}
	}
	if w.limitOf() == entered {
		t.Error("the moment kept does not move on")
	}
}

// Without a moment kept nothing says which part of the file is clean: none
// of it stays.
func TestAFileWithoutAMomentIsCutWhole(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.b.Hold()
	w.advance(10 * time.Second)
	w.down()
	if _, err := w.db.Exec(context.Background(), `UPDATE recordings SET limit_ms = 0`); err != nil {
		t.Fatal(err)
	}
	w.asteriskForgets()
	w.b.Resume()
	w.clk.Advance(30 * time.Second)
	w.back()
	w.advance(10 * time.Second)
	w.a.HangUp()
	w.b.HangUp()
	w.advance(2 * time.Second)
	w.wantFirst(1, "no moment kept")
}

// A greeting that ended while the connection to Asterisk was lost does not
// hold up the room's notice for ever.
func TestAGreetingThatEndedUnseenHoldsNothingUp(t *testing.T) {
	w := newRoomWorldWith(t, func(c *engine.Config) { c.Conferences.Speak = speaker{}.Speak }, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.advance(20 * time.Second)
	w.b.Dial("800")
	w.settle()
	if w.said("recording.notice") != 0 {
		t.Fatal("the notice does not wait for bob's greeting")
	}
	w.ast.Disconnect()
	w.advance(30 * time.Second)
	w.ast.Reconnect()
	w.advance(20 * time.Second)
	w.wantRecorded(true, "bob's greeting ended unseen")
}

// wantAudited checks that the audit log has one entry with the action and
// this in its details.
func (w *roomWorld) wantAudited(action, details string) {
	w.t.Helper()
	w.settle()
	var n int
	var got string
	if err := w.db.QueryRow(context.Background(), `SELECT COUNT(*), COALESCE(MAX(CAST(details AS TEXT)), '') FROM audit_log WHERE action = ?`, action).Scan(&n, &got); err != nil {
		w.t.Fatal(err)
	}
	if n != 1 || !strings.Contains(strings.ReplaceAll(got, " ", ""), details) {
		w.t.Errorf("%d audit entries %s with %s, want one with %s", n, action, got, details)
	}
}

// Callers without a number count as one person: hanging up and dialling in
// again starts no new count.
func TestCallersWithoutANumberCountTogether(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	routing := &engine.Routing{Plan: plan,
		Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true,
			Numbers: []string{"+493023125001"}, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"}},
		DIDs: map[string]engine.DID{"+493023125001": {Number: "+493023125001", TrunkID: "1", DepartmentID: "1",
			Destination: engine.Ref{Kind: engine.DestinationConferenceRoom, ID: "1"}}}}
	w := newRoomWorldWith(t, func(c *engine.Config) { c.Routing = engine.StaticRouting{R: routing} }, roomRule(ModeAlways, AnnounceNotice))
	carrier := w.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	w.a.Dial("800")
	w.c.Dial("800")
	w.advance(10 * time.Second)
	for i := range maxTurns {
		carrier.CallIn("03023125001", asterisk.Party{Number: "anonymous"}, nil)
		w.settle()
		if _, n := w.state(); n != 2 {
			t.Fatalf("%d people in the room before the notice at the door is over", n)
		}
		w.missNotice(carrier)
		if s, n := w.state(); n != 3 || (len(s.LeftOut) == 1) != (i == maxTurns-1) {
			t.Fatalf("after %d missed notices: %+v with %d people", i+1, s, n)
		}
		carrier.HangUp()
		w.advance(10 * time.Second)
	}
	w.wantAudited("recording.left_out", `"call_id":`)
}

// The file ends when the phone came back, not when a busy server heard of
// it.
func TestTheFileEndsWhenThePhoneCameBack(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeAlways, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.settle()
	w.b.Hold()
	w.advance(14 * time.Second) // recorded for ten
	if err := w.eng.WithConference(context.Background(), "1", func(*engine.LiveRoom, engine.ConferenceCompanion) error {
		w.b.Resume()
		w.clk.Set(w.clk.Now().Add(3 * time.Second))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.advance(10 * time.Second)
	w.wantFirst(10, "the server heard of it three seconds late")
}

// A server may stop between a stop and the snapshot that says so. The stop is
// in the recording's row then: nobody is recorded who heard that it stopped.
func TestARoomsRecordingWhoseStopIsSavedIsNotTakenOver(t *testing.T) {
	w := newRoomWorld(t, roomRule(ModeOnDemand, AnnounceNotice))
	w.a.Dial("800")
	w.b.Dial("800")
	w.advance(2 * time.Second)
	if err := w.control(ActionStart); err != nil {
		t.Fatal(err)
	}
	w.advance(8 * time.Second)
	w.wantRecorded(true, "before the restart")
	id := w.recordings()[0].ID
	if _, err := writeEnd(t.Context(), w.db, ended{ID: id, At: w.clk.Now(), LimitMS: 3000}); err != nil {
		t.Fatal(err)
	}
	w.restartRoom()
	w.advance(5 * time.Second)
	w.wantRecorded(false, "after the restart")
	if w.live(id) {
		t.Error("Asterisk still records the room")
	}
	if !w.svc.recover(t.Context()) {
		t.Fatal("not done")
	}
	if rows := w.recordings(); len(rows) != 1 || rows[0].State != StateReady || rows[0].DurationMS != 3000 {
		t.Errorf("rows %+v; want the three seconds before the stop", rows)
	}
}
