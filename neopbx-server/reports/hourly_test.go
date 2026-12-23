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

// TestHourlyReportsMakeUpForTheHoursTheServerWasAway: the hour is not looked
// at before its last calls are written, and none is left out.
func TestHourlyReportsMakeUpForTheHoursTheServerWasAway(t *testing.T) {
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
		now = day.Add(3*time.Hour + 5*time.Minute)
		for range 5 {
			if _, err := sc.RunDue(ctx); err != nil {
				t.Fatal(err)
			}
		}
		runs, _, err := reports.ListRuns(ctx, db, id, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		got := map[time.Time]int{}
		for _, r := range runs {
			got[r.PeriodFrom.Time.UTC()]++
		}
		if len(runs) != 3 || got[day] != 1 || got[day.Add(time.Hour)] != 1 || got[day.Add(2*time.Hour)] != 1 {
			t.Errorf("runs over %v, want one each from 09:00, 10:00 and 11:00", got)
		}
	})
}
