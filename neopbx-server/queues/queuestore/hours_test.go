package queuestore

import (
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

// A queue that follows office hours logs its agents out when they close
// and back in when they open, but only those it logged out (#308); a login
// by hand while it is closed is refused with the reason, and a logout by
// hand while it is closed keeps the agent out when it opens.
func TestAQueueFollowsItsOfficeHours(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		var sched int64
		f.tx(func(tx *store.Tx) error {
			var err error
			sched, err = schedules.New(db).Create(f.ctx, tx, schedules.Schedule{DepartmentID: f.dept, Name: "Support hours",
				TimeZone: "UTC", Hours: []schedules.Range{{Day: "monday", Start: "09:00", End: "17:00"}}})
			return err
		})
		a, b, c := f.extension("201"), f.extension("202"), f.extension("203")
		x := Defaults()
		x.Number, x.Name, x.DepartmentID, x.ScheduleID = "801", "Support", f.dept, idText(sched)
		x.Agents = []Agent{{ExtensionID: a, Skill: 1, LoggedIn: true}, {ExtensionID: b, Skill: 1}, {ExtensionID: c, Skill: 1, LoggedIn: true}}
		var q int64
		f.tx(func(tx *store.Tx) error { var err error; q, err = f.s.Store.Create(f.ctx, tx, x); return err })

		loggedIn := func(ext int64) bool {
			var v int
			if err := db.QueryRow(f.ctx, `SELECT logged_in FROM queue_agents WHERE queue_id = ? AND extension_id = ?`, q, ext).Scan(&v); err != nil {
				t.Fatal(err)
			}
			return v == 1
		}
		at := func(when string, wantA, wantB, wantC bool) {
			t.Helper()
			now, _ := time.Parse(time.RFC3339, when)
			f.s.Store.SetClock(func() time.Time { return now })
			f.s.followHours(f.ctx)
			if loggedIn(a) != wantA || loggedIn(b) != wantB || loggedIn(c) != wantC {
				t.Fatalf("at %s: logged in %v %v %v, want %v %v %v", when, loggedIn(a), loggedIn(b), loggedIn(c), wantA, wantB, wantC)
			}
		}
		at("2026-12-14T10:00:00Z", true, false, true)   // Monday, open
		at("2026-12-14T18:00:00Z", false, false, false) // closed: everyone out
		var err error
		f.tx(func(tx *store.Tx) error { _, err = f.s.Store.SetLogin(f.ctx, tx, q, b, true); return nil })
		if !errors.Is(err, ErrQueueClosed) {
			t.Fatalf("a login while closed answered %v, want queue_closed", err)
		}
		f.tx(func(tx *store.Tx) error { _, err := f.s.Store.SetLogin(f.ctx, tx, q, c, false); return err })
		at("2026-12-21T10:00:00Z", true, false, false) // open again: only a comes back

		// Without its schedule the queue is open for good, and a save of
		// the queue in between keeps who comes back
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.Store.SetLogin(f.ctx, tx, q, b, true)
			return err
		})
		at("2026-12-21T18:00:00Z", false, false, false)
		f.tx(func(tx *store.Tx) error {
			cur, err := Get(f.ctx, tx, q)
			if err != nil {
				return err
			}
			cur.ScheduleID = ""
			return f.s.Store.Update(f.ctx, tx, cur)
		})
		at("2026-12-21T19:00:00Z", true, true, false)
	})
}
