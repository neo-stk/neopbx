package security

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func intp(n int) *int { return &n }

func TestCallLimitsFollowTheServerAndTheDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		now := clk.Now()
		dept, err := db.Insert(ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES ('Support', ?, ?)`, store.TimeValue(now), store.TimeValue(now))
		if err != nil {
			t.Fatal(err)
		}
		other := idText(dept + 1000)
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			if err := SaveServerLimits(ctx, tx, now, Limits{AllowedCountries: []string{"43", "41"}, MaxOutboundCalls: 2,
				MaxCallSeconds: 600, MaxInternalCallSeconds: 7200, DailyInternationalMinutes: 10}); err != nil {
				return err
			}
			return SaveDepartmentLimits(ctx, tx, now, dept, DepartmentLimits{AllowedCountries: &[]string{"44"}, MaxOutboundCalls: intp(1),
				MaxInternalCallSeconds: intp(0), DailyMobileMinutes: intp(5)})
		}); err != nil {
			t.Fatal(err)
		}
		// Today: Lena (in Support) talked 6 minutes to a mobile; Max 11
		// minutes abroad, and an hour yesterday that does not count.
		for _, c := range []struct {
			id, ext, number string
			start           time.Time
			talk            time.Duration
		}{
			{"c1", "lena", "+4915123125000", now.Add(-time.Hour), 6 * time.Minute},
			{"c2", "max", "+43123125000", now.Add(-2 * time.Hour), 11 * time.Minute},
			{"c3", "max", "+43123125001", now.Add(-24 * time.Hour), time.Hour},
		} {
			// The journal names whom an outside call counts for (#461).
			if _, err := db.Exec(ctx, `INSERT INTO calls (id, department_id, direction, from_extension_id, to_number, started_at, talk_ms,
				outside_for, outside_number) VALUES (?, ?, 'outbound', ?, ?, ?, ?, ?, ?)`, c.id, dept, c.ext, c.number, store.TimeValue(c.start),
				c.talk.Milliseconds(), c.ext, c.number); err != nil {
				t.Fatal(err)
			}
		}
		g := NewCallLimits(db, clk.Now, nil)
		if err := g.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		lena := engine.Extension{ID: "lena", DepartmentID: idText(dept)}
		max := engine.Extension{ID: "max", DepartmentID: other}
		nora := engine.Extension{ID: "nora", DepartmentID: other}
		for _, c := range []struct {
			u      engine.Extension
			number string
			want   bool
		}{
			{lena, "+493023125000", true}, // the own country always
			{lena, "+442071231250", true},
			{lena, "+43123125000", false}, // the department's list replaces the server's
			{max, "+43123125000", true},
			{max, "+33123125000", false},
		} {
			if got := g.CountryAllowed(c.u, c.number); got != c.want {
				t.Errorf("%s calls %s: %v, want %v", c.u.ID, c.number, got, c.want)
			}
		}
		for _, c := range []struct {
			u      engine.Extension
			number string
			live   int
			want   string
		}{
			{lena, "+493023125000", 1, engine.GuardTooManyCalls},
			{lena, "+493023125000", 0, ""},
			{lena, "+4915123125001", 0, engine.GuardDailyMinutes},
			{max, "+43123125000", 0, engine.GuardDailyMinutes},
			{max, "+493023125000", 1, ""},
			{max, "+493023125000", 2, engine.GuardTooManyCalls},
			{nora, "+43123125000", 0, ""},
		} {
			if got := g.Admit(c.u, c.number, make([]engine.LiveOutside, c.live)); got != c.want {
				t.Errorf("%s calls %s with %d up: %q, want %q", c.u.ID, c.number, c.live, got, c.want)
			}
		}
		if g.MaxDuration(lena) != 10*time.Minute {
			t.Errorf("max duration %s", g.MaxDuration(lena))
		}
		// The department's 0 lifts the server's longest internal call (#406).
		if g.MaxInternalDuration(lena) != 0 || g.MaxInternalDuration(max) != 2*time.Hour {
			t.Errorf("longest internal call %s and %s", g.MaxInternalDuration(lena), g.MaxInternalDuration(max))
		}
		// The next day the minutes start again.
		clk.Add(24 * time.Hour)
		if got := g.Admit(max, "+43123125000", nil); got != "" {
			t.Errorf("a new day: %q", got)
		}
		// A department whose values are all nil loses its own limits.
		if err := db.InTx(ctx, func(tx *store.Tx) error { return SaveDepartmentLimits(ctx, tx, now, dept, DepartmentLimits{}) }); err != nil {
			t.Fatal(err)
		}
		if list, _ := ListDepartmentLimits(ctx, db); len(list) != 0 {
			t.Errorf("rows left: %+v", list)
		}
	})
}

func TestCallLimitsRefuseValuesOutOfRange(t *testing.T) {
	for _, l := range []Limits{{AllowedCountries: []string{"999"}}, {AllowedCountries: []string{"49", "49"}}, {MaxOutboundCalls: -1}, {DailyMobileMinutes: MaxDailyMinutes + 1}} {
		if l.Check() == nil {
			t.Errorf("%+v passed", l)
		}
	}
	if (DepartmentLimits{MaxCallSeconds: intp(MaxCallSecondsLimit + 1)}).Check() == nil {
		t.Error("a department's duration out of range passed")
	}
}
