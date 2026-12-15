package main

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
)

// The seed gives the reports pages something to show: the support queue
// over the last week, the ring group, the menu, the agents' states, the
// server's events and the scheduled reports.
func TestTheReportsSampleWeekFillsTheReports(t *testing.T) {
	t.Parallel()
	db := storetest.Migrated(t)
	ctx := context.Background()
	if err := mark(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, testSecret, filepath.Join(t.TempDir(), "secrets"), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	run := func(id string) *reports.Result {
		def, _ := reports.Get(id)
		p, err := reports.Parse(def, func(string) string { return "" }, time.Now(), time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		res, err := reports.Run(ctx, db, def, p, access.Scope{All: true}, 100, 0, time.Now())
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		return res
	}
	byKey := func(res *reports.Result, key, value string) reports.Row {
		for _, r := range res.Rows {
			if r[key] == value {
				return r
			}
		}
		t.Fatalf("%s has no %s %s: %v", res.Def.ID, key, value, res.Rows)
		return nil
	}
	// Six days of eight queue calls: five answered, two abandoned, one callback.
	q := byKey(run("queue_performance"), "queue", "700")
	if q["received"] != int64(48) || q["handled"] != int64(30) || q["abandoned"] != int64(12) || q["callbacks_booked"] != int64(6) {
		t.Errorf("the support queue: %v", q)
	}
	cb := byKey(run("queue_callbacks"), "queue", "700")
	if cb["callbacks_answered"] != int64(3) || cb["callbacks_failed"] != int64(3) {
		t.Errorf("callbacks: %v", cb)
	}
	g := byKey(run("ring_groups"), "ring_group", "600")
	if g["calls"] != int64(18) || g["answered"] != int64(6) || g["abandoned"] != int64(6) {
		t.Errorf("ring group 600: %v", g)
	}
	if res := run("ivr_paths"); res.Total < 4 {
		t.Errorf("menu paths: %v", res.Rows)
	}
	states := byKey(run("agent_states"), "extension", "202")
	if states["on_break_ms"] != int64(6*30*60*1000) {
		t.Errorf("agent 202: %v", states)
	}
	if res := run("agent_logins"); res.Total != 4 {
		t.Errorf("%d login entries", res.Total)
	}
	events, total, err := eventlog.List(ctx, db, eventlog.Filter{}, 50, 0)
	if err != nil || total < 9 || events[len(events)-1].Code != eventlog.CodeServerStarted {
		t.Errorf("%d events: %v", total, err)
	}
	list, n, err := reports.ListSchedules(ctx, db, "1=1", nil, 10, 0)
	if err != nil || n != 2 || len(list[0].Recipients) == 0 {
		t.Errorf("schedules %d %+v: %v", n, list, err)
	}
}

// The sample weeks lie in the reports' default period, the last seven days
// in the seeded server's time zone, at any hour of the day (#783).
func TestTheSampleWeeksLieInTheReportsPeriodAtAnyHour(t *testing.T) {
	t.Parallel()
	berlin, err := time.LoadLocation(seedTimeZone)
	if err != nil {
		t.Skip("no time zone data")
	}
	def, _ := reports.Get("calls_by_direction")
	for _, now := range []time.Time{
		time.Date(2026, 12, 6, 23, 6, 0, 0, time.UTC),  // Berlin is a day ahead in winter
		time.Date(2026, 7, 6, 22, 30, 0, 0, time.UTC),  // and in summer
		time.Date(2026, 12, 7, 0, 30, 0, 0, time.UTC),  // both on the new day
		time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),  // midday
		time.Date(2026, 3, 29, 23, 30, 0, 0, time.UTC), // the night the clocks change
	} {
		p, err := reports.Parse(def, func(string) string { return "" }, now, berlin)
		if err != nil {
			t.Fatal(err)
		}
		day0 := sampleDay0(now)
		// The weeks' calls start between 8:00 and 17:00 UTC, one to six days back
		for d := 1; d <= 6; d++ {
			for _, h := range []int{8, 17} {
				at := day0.AddDate(0, 0, -d).Add(time.Duration(h) * time.Hour)
				y, m, dd := at.In(berlin).Date()
				local := time.Date(y, m, dd, 0, 0, 0, 0, berlin)
				if local.Before(p.FromDay) || local.After(p.ToDay) || at.After(now) {
					t.Errorf("read at %s: a call at %s is outside %s to %s", now, at, p.FromDay, p.ToDay)
				}
			}
		}
	}
}
