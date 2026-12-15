package reports

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestSchedulesRunAtTheirHourAndCoverThePeriodBefore(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	// Wednesday 2026-12-09, 08:30 in Berlin
	now := time.Date(2026, 12, 9, 7, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		s           Schedule
		next        string
		first, last string
	}{
		{Schedule{Frequency: Daily, Hour: 7}, "2026-12-10 07:00", "2026-12-08", "2026-12-08"},
		{Schedule{Frequency: Daily, Hour: 9}, "2026-12-09 09:00", "2026-12-08", "2026-12-08"},
		{Schedule{Frequency: Weekly, Hour: 7, Weekday: 1}, "2026-12-14 07:00", "2026-11-30", "2026-12-06"},
		{Schedule{Frequency: Weekly, Hour: 9, Weekday: 3}, "2026-12-09 09:00", "2026-11-30", "2026-12-06"},
		{Schedule{Frequency: Monthly, Hour: 7, MonthDay: 1}, "2027-01-01 07:00", "2026-11-01", "2026-11-30"},
		{Schedule{Frequency: Monthly, Hour: 7, MonthDay: 15}, "2026-12-15 07:00", "2026-11-01", "2026-11-30"},
	} {
		if got := c.s.NextRun(now, berlin).In(berlin).Format("2006-01-02 15:04"); got != c.next {
			t.Errorf("%s at %d: next %s, want %s", c.s.Frequency, c.s.Hour, got, c.next)
		}
		first, last := c.s.RunPeriod(now, berlin)
		if f, l := first.Format("2006-01-02"), last.Format("2006-01-02"); f != c.first || l != c.last {
			t.Errorf("%s: period %s to %s, want %s to %s", c.s.Frequency, f, l, c.first, c.last)
		}
	}
	// A recipient in another time zone has another yesterday.
	auckland, _ := time.LoadLocation("Pacific/Auckland")
	first, _ := (&Schedule{Frequency: Daily}).RunPeriod(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC), auckland)
	if got := first.Format("2006-01-02"); got != "2026-12-09" {
		t.Errorf("yesterday in Auckland: %s", got)
	}
}

func TestDueSchedulesRunOnceAndMoveOn(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := time.Date(2026, 12, 9, 7, 0, 30, 0, time.UTC)
		if _, err := db.Exec(ctx, `INSERT INTO accounts (id, username, email, status, created_at, updated_at) VALUES (5, 'clara', 'clara@fernhill.example', 'active', ?, ?)`,
			store.TimeValue(now), store.TimeValue(now)); err != nil {
			t.Fatal(err)
		}
		s := Schedule{Name: "Daily", ReportID: "calls_by_direction", Frequency: Daily, Hour: 7, Enabled: true, DepartmentID: 1,
			Recipients: []Recipient{{AccountID: 5}}, TimeZone: "UTC"}
		if err := s.Check(); err != nil {
			t.Fatal(err)
		}
		var id int64
		err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			id, err = SaveSchedule(ctx, tx, s, 5, now.Add(-24*time.Hour), time.UTC)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		sc := &Scheduler{DB: db, Now: func() time.Time { return now }}
		if n, err := sc.RunDue(ctx); err != nil || n != 1 {
			t.Fatalf("ran %d: %v", n, err)
		}
		if n, _ := sc.RunDue(ctx); n != 0 {
			t.Errorf("ran again at once: %d", n)
		}
		got, err := GetSchedule(ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.NextRunAt == nil || !got.NextRunAt.Time.Equal(time.Date(2026, 12, 10, 7, 0, 0, 0, time.UTC)) {
			t.Errorf("next run %v", got.NextRunAt)
		}
		runs, total, err := ListRuns(ctx, db, id, 10, 0)
		if err != nil || total != 1 {
			t.Fatalf("runs %d: %v", total, err)
		}
		// The owner holds no report permission here, so nothing is sent.
		if runs[0].Status != RunSkipped || runs[0].Error != "owner_no_permission" || runs[0].Kind != "schedule" {
			t.Errorf("run %+v", runs[0])
		}
		if got.LastStatus != RunSkipped {
			t.Errorf("last status %q", got.LastStatus)
		}
	})
}
