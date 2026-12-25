package reports_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
)

// TestACallIsInTheReportOfTheHourItEndedIn: a call to a queue from 09:50 to
// 11:10 and one within 10:00 are each in exactly one hourly report, in the
// call reports and in the queue's, and both in the day's (#2759).
func TestACallIsInTheReportOfTheHourItEndedIn(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		seed(t, db, played{})
		ctx := context.Background()
		queue := engine.Ref{Kind: queues.Kind, ID: "1"}
		call := func(id string, from, answered, to time.Time) engine.CallRecord {
			return engine.CallRecord{ID: id, Direction: engine.DirectionInbound, DepartmentID: "2",
				From: engine.Party{Number: "+493023125501"}, To: engine.Party{Number: "700"}, AnsweredBy: &engine.Party{ExtensionID: "2", Extension: "202"},
				StartedAt: from, AnsweredAt: answered, EndedAt: to, Outcome: engine.OutcomeAnswered,
				Segments: []engine.Segment{{Kind: "queue_offer", ExtensionID: "2", Target: queue, StartedAt: from, EndedAt: answered, Result: "answered"}}}
		}
		recs := []engine.CallRecord{call("long", day.Add(50*time.Minute), day.Add(51*time.Minute), day.Add(130*time.Minute)),
			call("short", day.Add(70*time.Minute), day.Add(71*time.Minute), day.Add(80*time.Minute))}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, recs) }); err != nil {
			t.Fatal(err)
		}
		now := day.Add(6 * time.Hour)
		calls := func(report string, hour int) float64 {
			t.Helper()
			def, _ := reports.Get(report)
			p, err := reports.Parse(def, func(k string) string {
				return map[string]string{"from": "2026-12-07", "to": "2026-12-07"}[k]
			}, now, time.UTC)
			if err != nil {
				t.Fatal(err)
			}
			if hour >= 0 {
				start := day.Add(time.Duration(hour-9) * time.Hour)
				p = p.Within(start, start.Add(time.Hour))
			}
			res, err := reports.Run(ctx, db, def, p, access.Scope{All: true}, 1000, 0, now)
			if err != nil {
				t.Fatal(err)
			}
			sum := 0.0
			for _, r := range res.Rows {
				for _, column := range []string{"calls", "received"} {
					switch v := r[column].(type) {
					case int64:
						sum += float64(v)
					case float64:
						sum += v
					}
				}
			}
			return sum
		}
		for _, report := range []string{"calls_by_direction", "calls_by_hour", "queue_performance"} {
			for hour, want := range map[int]float64{9: 0, 10: 1, 11: 1, 12: 0, -1: 2} {
				if got := calls(report, hour); got != want {
					t.Errorf("%s of hour %d has %v calls, want %v", report, hour, got, want)
				}
			}
		}
	})
}

// TestOneHourlyReportCoversTheHoursTheServerWasAway: the hour is not looked at
// before its last calls are written, one report covers all that were missed,
// and none is left out or covered twice, also when somebody changes the
// schedule in between.
func TestOneHourlyReportCoversTheHoursTheServerWasAway(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := day.Add(10 * time.Minute)
		if _, err := db.Exec(ctx, `INSERT INTO accounts (id, username, email, status, created_at, updated_at) VALUES (5, 'clara', 'clara@fernhill.example', 'active', ?, ?)`,
			store.TimeValue(now), store.TimeValue(now)); err != nil {
			t.Fatal(err)
		}
		s := reports.Schedule{Name: "Hourly", ReportID: "calls_by_direction", Frequency: reports.Hourly, Enabled: true, DepartmentID: 1,
			Recipients: []reports.Recipient{{AccountID: 5}}, TimeZone: "UTC"}
		if err := s.Check(); err != nil {
			t.Fatal(err)
		}
		var id int64
		if err := db.InTx(ctx, func(tx *store.Tx) (err error) {
			id, err = reports.SaveSchedule(ctx, tx, s, 5, now, time.UTC)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		sc := &reports.Scheduler{DB: db, Now: func() time.Time { return now }}
		now = day.Add(time.Hour + 2*time.Second)
		if n, err := sc.RunDue(ctx); err != nil || n != 0 {
			t.Errorf("two seconds after the hour %d reports ran: %v", n, err)
		}
		until := day
		look := func(what string, at time.Duration, want ...time.Duration) {
			t.Helper()
			now = day.Add(at)
			before, _, err := reports.ListRuns(ctx, db, id, 100, 0)
			if err != nil {
				t.Fatal(err)
			}
			for range 3 {
				if _, err := sc.RunDue(ctx); err != nil {
					t.Fatal(err)
				}
			}
			runs, _, err := reports.ListRuns(ctx, db, id, 100, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(runs) != len(before)+len(want) {
				t.Fatalf("%s: %d reports, want %d", what, len(runs)-len(before), len(want))
			}
			for _, to := range want {
				r := runs[0]
				if !r.PeriodFrom.Time.Equal(until) || !r.PeriodTo.Time.Equal(day.Add(to)) {
					t.Errorf("%s: from %v to %v, want from %v to %v", what, r.PeriodFrom.Time.UTC(), r.PeriodTo.Time.UTC(), until, day.Add(to))
				}
				until = r.PeriodTo.Time
			}
		}
		save := func(change func(s *reports.Schedule)) {
			t.Helper()
			change(&s)
			s.ID = id
			if err := db.InTx(ctx, func(tx *store.Tx) error { _, err := reports.SaveSchedule(ctx, tx, s, 5, now, time.UTC); return err }); err != nil {
				t.Fatal(err)
			}
		}
		look("away for two hours", 3*time.Hour+5*time.Minute, 3*time.Hour)
		look("the next hour", 4*time.Hour+time.Minute, 4*time.Hour)
		look("back within seconds of a full hour", 6*time.Hour+10*time.Second, 5*time.Hour)
		look("and once that hour's calls are written", 6*time.Hour+40*time.Second, 6*time.Hour)
		look("away for two days and more", 56*time.Hour+5*time.Minute, 56*time.Hour)
		now = day.Add(58*time.Hour + 10*time.Second)
		save(func(s *reports.Schedule) { s.Name = "Renamed" })
		look("changed before the missed hours went out", 58*time.Hour+time.Minute, 58*time.Hour)
		now = day.Add(58*time.Hour + 10*time.Minute)
		save(func(s *reports.Schedule) { s.TimeZone = "Asia/Kolkata" })
		look("moved to a zone half an hour off", 58*time.Hour+31*time.Minute, 58*time.Hour+30*time.Minute)
		// One from before the column covered the hour before its next run
		if _, err := db.Exec(ctx, `UPDATE report_schedules SET covered_until = NULL`); err != nil {
			t.Fatal(err)
		}
		now = day.Add(58*time.Hour + 40*time.Minute)
		save(func(s *reports.Schedule) { s.TimeZone = "UTC" })
		look("one from before, moved to a full hour's zone", 59*time.Hour+time.Minute, 59*time.Hour)
		now = day.Add(59*time.Hour + 10*time.Minute)
		save(func(s *reports.Schedule) { s.TimeZone = "Asia/Kolkata" })
		// Switched off and on again it begins anew
		save(func(s *reports.Schedule) { s.Enabled = false })
		now = day.Add(80 * time.Hour)
		save(func(s *reports.Schedule) { s.Enabled = true })
		until = day.Add(79*time.Hour + 30*time.Minute)
		look("switched on again", 80*time.Hour+31*time.Minute, 80*time.Hour+30*time.Minute)
	})
}

// TestASaveDuringAReportKeepsWhereTheNextBegins: somebody saves the schedule
// while its report is being sent. The save read where that one began, and must
// not write it back.
func TestASaveDuringAReportKeepsWhereTheNextBegins(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := day.Add(10 * time.Minute)
		if _, err := db.Exec(ctx, `INSERT INTO accounts (id, username, email, status, created_at, updated_at) VALUES (5, 'clara', 'clara@fernhill.example', 'active', ?, ?)`,
			store.TimeValue(now), store.TimeValue(now)); err != nil {
			t.Fatal(err)
		}
		s := reports.Schedule{Name: "Hourly", ReportID: "calls_by_direction", Frequency: reports.Hourly, Enabled: true, DepartmentID: 1,
			Recipients: []reports.Recipient{{AccountID: 5}}, TimeZone: "UTC"}
		if err := s.Check(); err != nil {
			t.Fatal(err)
		}
		save := func() error {
			return db.InTx(ctx, func(tx *store.Tx) (err error) {
				s.ID, err = reports.SaveSchedule(ctx, tx, s, 5, now, time.UTC)
				return err
			})
		}
		if err := save(); err != nil {
			t.Fatal(err)
		}
		saved := make(chan error, 1)
		// The report's transaction holds the schedule; the save has read it and
		// waits, or on SQLite waits to begin
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE report_schedules SET covered_until = ? WHERE id = ?`, store.TimeValue(day.Add(time.Hour)), s.ID); err != nil {
				return err
			}
			change := s
			change.Name = "Renamed"
			go func() {
				saved <- db.InTx(ctx, func(tx *store.Tx) error {
					_, err := reports.SaveSchedule(ctx, tx, change, 5, now, time.UTC)
					return err
				})
			}()
			time.Sleep(500 * time.Millisecond)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := <-saved; err != nil {
			t.Fatal(err)
		}
		now = day.Add(2*time.Hour + time.Minute)
		sc := &reports.Scheduler{DB: db, Now: func() time.Time { return now }}
		if _, err := sc.RunDue(ctx); err != nil {
			t.Fatal(err)
		}
		runs, _, err := reports.ListRuns(ctx, db, s.ID, 10, 0)
		if err != nil || len(runs) != 1 || !runs[0].PeriodFrom.Time.Equal(day.Add(time.Hour)) {
			t.Errorf("the next report: %+v %v, want one from 10:00", runs, err)
		}
	})
}
