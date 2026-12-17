package chat

import (
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

// Moments of the hours world's schedule, open Monday to Friday from 08:00
// to 18:00 UTC, with a holiday on Tuesday 8 December 2026.
var (
	mondayOpen    = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	mondayEvening = time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	holidayMorn   = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
)

// hoursWorld is the SMS world with office hours on the server: a schedule,
// a night line (ring group 700, dan's extension) and, in the Support
// department, an after-hours desk (ring group 800, eva's extension) to send
// to while it is not open. The number follows nothing until a test says
// so.
type hoursWorld struct {
	*smsWorld
	hours     *schedules.Store
	schedule  string
	nightLine int64
	desk      int64
	danExt    int64
	eva       int64
}

func newHoursWorld(t *testing.T, db *store.DB) *hoursWorld {
	w := &hoursWorld{smsWorld: newSMSWorld(t, db), hours: schedules.New(db)}
	o := w.s.o
	o.Hours, o.OpenBetween = w.hours.HoursState, w.hours.OpenBetween
	w.s = New(o)
	if err := db.QueryRow(w.ctx, `SELECT id FROM extensions WHERE number = '203'`).Scan(&w.danExt); err != nil {
		t.Fatal(err)
	}
	w.eva = w.account("eva", w.support, "user")
	evaExt := w.extension("301", w.support, w.eva)
	var open []schedules.Range
	for _, d := range schedules.Days[:5] {
		open = append(open, schedules.Range{Day: d, Start: "08:00", End: "18:00"})
	}
	w.tx(func(tx *store.Tx) error {
		id, err := w.hours.Create(w.ctx, tx, schedules.Schedule{DepartmentID: w.main, Name: "Office", TimeZone: "UTC", Hours: open,
			Holidays: []schedules.Holiday{{Name: "Inventory", Date: "2026-12-08"}}})
		if err != nil {
			return err
		}
		w.schedule = idText(id)
		now := store.TimeValue(w.clock.now())
		if w.nightLine, err = tx.Insert(w.ctx, `INSERT INTO ring_groups (department_id, number, name, created_at, updated_at) VALUES (?, '700', 'Night line', ?, ?)`,
			w.main, now, now); err != nil {
			return err
		}
		if _, err = tx.Exec(w.ctx, `INSERT INTO ring_group_members (ring_group_id, extension_id, position) VALUES (?, ?, 0)`, w.nightLine, w.danExt); err != nil {
			return err
		}
		if w.desk, err = tx.Insert(w.ctx, `INSERT INTO ring_groups (department_id, number, name, created_at, updated_at) VALUES (?, '800', 'After-hours desk', ?, ?)`,
			w.support, now, now); err != nil {
			return err
		}
		_, err = tx.Exec(w.ctx, `INSERT INTO ring_group_members (ring_group_id, extension_id, position) VALUES (?, ?, 0)`, w.desk, evaExt)
		return err
	})
	return w
}

func (w *hoursWorld) at(t time.Time) {
	w.clock.mu.Lock()
	w.clock.t = t
	w.clock.mu.Unlock()
}

func (w *hoursWorld) night() *calling.Destination {
	return &calling.Destination{Kind: "ring_group", ID: idText(w.nightLine)}
}

// follow sets the number's office hours.
func (w *hoursWorld) follow(schedule string, closed *calling.Destination) SMSNumber {
	w.t.Helper()
	return must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{ScheduleID: &schedule,
		ClosedDestination: calling.DestPatch{Set: true, Value: closed}}))
}

// waitsFor answers where the open conversation from a sender waits, as
// mia (Main) or eva (Support) sees it.
func (w *hoursWorld) waitsFor(from string) string {
	w.t.Helper()
	for _, v := range []Viewer{w.viewer(w.mia), w.viewer(w.eva)} {
		list, _, err := w.s.List(w.ctx, v, Filter{Show: "external"}, 50, 0)
		if err != nil {
			w.t.Fatal(err)
		}
		for _, c := range list {
			if c.Title == from {
				return c.DestinationName
			}
		}
	}
	w.t.Fatalf("no open conversation from %s", from)
	return ""
}

func (w *hoursWorld) conversationsFrom(from string) int {
	w.t.Helper()
	var n int
	if err := w.db.QueryRow(w.ctx, `SELECT COUNT(*) FROM chat_conversations WHERE kind = 'external' AND channel_address = ?
		AND contact_id IN (SELECT id FROM chat_contacts WHERE address = ?)`, ourNumber, from).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// While the office hours are open a new conversation waits for the
// number's destination; outside them for the closed destination, and
// without one for the destination again.
func TestAnSMSFollowsTheNumbersOfficeHours(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		n := w.follow(w.schedule, w.night())
		if n.ScheduleID != w.schedule || n.ClosedDestination == nil || *n.ClosedDestination != *w.night() {
			t.Fatalf("the number's hours %+v", n)
		}
		w.at(mondayOpen)
		w.inbound("+493023125801", "Open?")
		if got := w.waitsFor("+493023125801"); got != "600 Support line" {
			t.Errorf("in the office hours the SMS waits for %q, want the support line", got)
		}
		w.at(mondayEvening)
		w.inbound("+493023125802", "Closed?")
		if got := w.waitsFor("+493023125802"); got != "700 Night line" {
			t.Errorf("outside the office hours the SMS waits for %q, want the night line", got)
		}
		// Dan is on the night line only: he is offered the evening's SMS,
		// not the day's.
		if got := w.only(w.viewer(w.dan), "waiting"); len(got) != 1 || got[0].Title != "+493023125802" {
			t.Errorf("dan's waiting list %+v", got)
		}
		// Without a closed destination the hours send nothing elsewhere.
		w.follow(w.schedule, nil)
		w.inbound("+493023125803", "Still closed?")
		if got := w.waitsFor("+493023125803"); got != "600 Support line" {
			t.Errorf("closed without a closed destination the SMS waits for %q, want the support line", got)
		}
	})
}

// A closed destination that is one person's extension gives them the
// conversation at once, as the number's destination would.
func TestAnSMSOutsideTheHoursGoesToAClosedExtensionAtOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.follow(w.schedule, &calling.Destination{Kind: calling.KindExtension, ID: idText(w.danExt)})
		w.at(mondayEvening)
		w.inbound("+493023125804", "Anyone there?")
		list := w.only(w.viewer(w.dan), "mine")
		if len(list) != 1 || list[0].State != StateActive || list[0].Assignee == nil || list[0].Assignee.ID != idText(w.dan) {
			t.Fatalf("dan's conversations %+v", list)
		}
	})
}

// A number without office hours is always open, whatever the time: also
// once it lets go of its hours with an empty schedule alone, which clears
// the closed destination too, and with a closed destination left in the
// table without a schedule.
func TestAnSMSNumberWithoutOfficeHoursIsAlwaysOpen(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.follow(w.schedule, w.night())
		empty := ""
		n := must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{ScheduleID: &empty}))
		if n.ScheduleID != "" || n.ClosedDestination != nil {
			t.Fatalf("the number without a schedule %+v", n)
		}
		if _, err := db.Exec(w.ctx, `UPDATE chat_sms_numbers SET closed_kind = 'ring_group', closed_id = ?`, idText(w.nightLine)); err != nil {
			t.Fatal(err)
		}
		for i, at := range []time.Time{mondayEvening, holidayMorn, mondayOpen.AddDate(0, 0, 5)} {
			w.at(at)
			from := "+49302312581" + string(rune('0'+i))
			w.inbound(from, "Hello")
			if got := w.waitsFor(from); got != "600 Support line" {
				t.Errorf("at %s the SMS waits for %q, want the support line", at, got)
			}
		}
	})
}

// Holidays and overrides of the schedule count: a holiday in the hours
// is closed, an override closes open hours and opens closed ones.
func TestAnSMSFollowsHolidaysAndOverridesOfTheHours(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.follow(w.schedule, w.night())
		w.at(holidayMorn)
		w.inbound("+493023125821", "Holiday?")
		if got := w.waitsFor("+493023125821"); got != "700 Night line" {
			t.Errorf("on the holiday the SMS waits for %q, want the night line", got)
		}
		id, _ := parseID(w.schedule)
		override := func(state engine.HoursState) {
			w.tx(func(tx *store.Tx) error { return w.hours.SetOverride(w.ctx, tx, id, state, nil, "mia") })
			w.hours.Invalidate()
		}
		override(engine.HoursClosed)
		w.at(mondayOpen)
		w.inbound("+493023125822", "Closed by hand?")
		if got := w.waitsFor("+493023125822"); got != "700 Night line" {
			t.Errorf("closed by an override the SMS waits for %q, want the night line", got)
		}
		override(engine.HoursOpen)
		w.at(mondayEvening)
		w.inbound("+493023125823", "Open by hand?")
		if got := w.waitsFor("+493023125823"); got != "600 Support line" {
			t.Errorf("opened by an override the SMS waits for %q, want the support line", got)
		}
	})
}

// A conversation that waits stays where it waits when the hours change:
// the person's next message goes into it, not into a new one elsewhere.
// Only a new conversation follows the hours.
func TestAWaitingSMSIsNotMovedWhenTheHoursChange(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		// The after-hours desk is in another department, so the evening's
		// conversation and its contact are Support's.
		w.follow(w.schedule, &calling.Destination{Kind: "ring_group", ID: idText(w.desk)})
		const from = "+493023125831"
		w.at(mondayEvening)
		w.inbound(from, "Evening")
		w.at(mondayOpen.AddDate(0, 0, 3))
		w.inbound(from, "Morning")
		if n := w.conversationsFrom(from); n != 1 {
			t.Fatalf("%d conversations, want the evening's one", n)
		}
		if got := w.waitsFor(from); got != "800 After-hours desk" {
			t.Errorf("the evening's conversation moved to %q", got)
		}
		list := w.only(w.viewer(w.eva), "waiting")
		if len(list) != 1 || list[0].LastMessage == nil || list[0].LastMessage.Text != "Morning" {
			t.Errorf("eva's waiting list %+v", list)
		}
		// Once eva dealt with it, the next message starts a conversation
		// that follows the hours of its moment.
		ev := w.viewer(w.eva)
		id := mustID(list[0].ID)
		must(w.s.Take(w.ctx, ev, act, id))
		must(w.s.Close(w.ctx, ev, act, id))
		w.inbound(from, "One more thing")
		if n := w.conversationsFrom(from); n != 2 {
			t.Fatalf("%d conversations after the close, want 2", n)
		}
		if got := w.waitsFor(from); got != "600 Support line" {
			t.Errorf("the new conversation in the hours waits for %q", got)
		}
	})
}

// A closed destination that is deleted lets go: the number keeps its
// schedule and sends outside the hours to its destination.
func TestADeletedClosedDestinationIsReleased(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.follow(w.schedule, w.night())
		w.tx(func(tx *store.Tx) error {
			_, err := calling.ReleaseDestination(w.ctx, tx, *w.night())
			return err
		})
		n := must(w.s.readSMSNumber(w.ctx, db, w.number))
		if n.ClosedDestination != nil || n.ScheduleID != w.schedule || n.Destination == nil {
			t.Fatalf("the number after its closed destination went: %+v", n)
		}
		w.at(mondayEvening)
		w.inbound("+493023125841", "Hello")
		if got := w.waitsFor("+493023125841"); got != "600 Support line" {
			t.Errorf("outside the hours the SMS waits for %q, want the support line", got)
		}
	})
}

// Office hours an SMS number follows are in use: they are listed as its
// use and cannot be deleted until the number lets go of them.
func TestOfficeHoursAnSMSNumberFollowsCannotBeDeleted(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		w.follow(w.schedule, w.night())
		id, _ := parseID(w.schedule)
		uses, err := schedules.Uses(w.ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(uses) != 1 || uses[0].Kind != schedules.UseSMSNumber || uses[0].ID != idText(w.number) || uses[0].Name != ourNumber {
			t.Errorf("uses %+v", uses)
		}
		err = db.InTx(w.ctx, func(tx *store.Tx) error { return w.hours.Delete(w.ctx, tx, id) })
		if !errors.Is(err, schedules.ErrInUse) {
			t.Errorf("delete while the number follows them: %v", err)
		}
		if n := w.follow("", nil); n.ScheduleID != "" || n.ClosedDestination != nil {
			t.Errorf("the number after letting go %+v", n)
		}
		if err := db.InTx(w.ctx, func(tx *store.Tx) error { return w.hours.Delete(w.ctx, tx, id) }); err != nil {
			t.Errorf("delete without uses: %v", err)
		}
	})
}

// Bad office hours are refused on create and on update, and leave the
// number as it was.
func TestAnSMSNumbersOfficeHoursAreChecked(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newHoursWorld(t, db)
		mv := w.viewer(w.mia)
		update := func(in SMSNumberInput) error {
			_, err := w.s.UpdateSMSNumber(w.ctx, mv, act, w.number, in)
			return err
		}
		unknown, sched, empty := "999999", w.schedule, ""
		wantErr(t, "an unknown schedule", update(SMSNumberInput{ScheduleID: &unknown}), ErrScheduleInvalid)
		wantErr(t, "a closed destination without a schedule",
			update(SMSNumberInput{ClosedDestination: calling.DestPatch{Set: true, Value: w.night()}}), ErrScheduleInvalid)
		wantErr(t, "an empty schedule with a closed destination",
			update(SMSNumberInput{ScheduleID: &empty, ClosedDestination: calling.DestPatch{Set: true, Value: w.night()}}), ErrScheduleInvalid)
		for _, bad := range []calling.Destination{{Kind: "voicemail", ID: idText(w.benExt)}, {Kind: "ring_group", ID: "999999"}} {
			wantErr(t, "closed destination "+bad.Kind+" "+bad.ID,
				update(SMSNumberInput{ScheduleID: &sched, ClosedDestination: calling.DestPatch{Set: true, Value: &bad}}), ErrDestinationInvalid)
		}
		if n := must(w.s.readSMSNumber(w.ctx, db, w.number)); n.ScheduleID != "" || n.ClosedDestination != nil {
			t.Errorf("a refused change was kept: %+v", n)
		}
		// In multi-company mode the schedule lies in the number's department.
		var other int64
		w.tx(func(tx *store.Tx) error {
			if err := access.SetMultiCompany(w.ctx, tx, true); err != nil {
				return err
			}
			id, err := w.hours.Create(w.ctx, tx, schedules.Schedule{DepartmentID: w.support, Name: "Support hours", TimeZone: "UTC"})
			other = id
			return err
		})
		theirs := idText(other)
		wantErr(t, "another company's schedule", update(SMSNumberInput{ScheduleID: &theirs}), ErrScheduleInvalid)
		// On create too: a second number with a bad schedule is not made.
		var did int64
		w.tx(func(tx *store.Tx) error {
			now := store.TimeValue(w.clock.now())
			var trunk int64
			if err := tx.QueryRow(w.ctx, `SELECT id FROM trunks LIMIT 1`).Scan(&trunk); err != nil {
				return err
			}
			var err error
			did, err = tx.Insert(w.ctx, `INSERT INTO dids (number, trunk_id, department_id, created_at, updated_at) VALUES ('+493023125006', ?, ?, ?, ?)`,
				trunk, w.main, now, now)
			return err
		})
		didID := idText(did)
		_, err := w.s.CreateSMSNumber(w.ctx, mv, act, SMSNumberInput{DIDID: &didID, ScheduleID: &unknown})
		wantErr(t, "create with an unknown schedule", err, ErrScheduleInvalid)
		created := must(w.s.CreateSMSNumber(w.ctx, mv, act, SMSNumberInput{DIDID: &didID, ScheduleID: &sched,
			ClosedDestination: calling.DestPatch{Set: true, Value: w.night()}}))
		if created.ScheduleID != sched || created.ClosedDestination == nil || *created.ClosedDestination != *w.night() {
			t.Errorf("the created number %+v", created)
		}
	})
}
