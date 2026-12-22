package security

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The talk with the emergency service counts toward no daily minutes:
// Lena's 12-minute call to a mobile, 10 minutes of it with the emergency
// service after a merge, counts 2 of her 5 mobile minutes. The journal
// writes the time, the limits read it back.
func TestTheTalkWithTheEmergencyServiceCountsTowardNoDailyMinutes(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		now := clk.Now()
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			return SaveServerLimits(ctx, tx, now, Limits{DailyMobileMinutes: 5})
		}); err != nil {
			t.Fatal(err)
		}
		call := func(id string, talk, emergency time.Duration) engine.CallRecord {
			start := now.Add(-time.Hour)
			return engine.CallRecord{ID: id, Direction: engine.DirectionOutbound, TrunkID: "1",
				StartedAt: start, AnsweredAt: start.Add(time.Second), EndedAt: start.Add(time.Second + talk),
				Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCaller, Cause: asterisk.CauseNormal,
				From:       engine.Party{ExtensionID: "lena", Extension: "201", Name: "Lena"},
				To:         engine.Party{Number: "+491713920000", TrunkID: "1"},
				OutsideFor: "lena", OutsideNumber: "+491713920000", EmergencyTime: emergency}
		}
		write := func(recs ...engine.CallRecord) {
			if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, recs) }); err != nil {
				t.Fatal(err)
			}
		}
		write(call("c1", 12*time.Minute, 10*time.Minute))
		g := NewCallLimits(db, clk.Now, nil)
		if err := g.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		lena := engine.Extension{ID: "lena"}
		if got := g.Used("lena")[ClassMobile]; got != 2 {
			t.Errorf("used %d minutes, want 2", got)
		}
		if got := g.Admit(lena, "+491713920001", nil); got != "" {
			t.Errorf("2 of 5 minutes used: %q", got)
		}
		// Three more ordinary minutes make five.
		write(call("c2", 3*time.Minute, 0))
		if err := g.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		if got := g.Admit(lena, "+491713920001", nil); got != engine.GuardDailyMinutes {
			t.Errorf("5 of 5 minutes used: %q", got)
		}
	})
}

// A call that is still up counts its talk so far against the minutes of
// the day of its class (#407): Lena's 2 journal minutes and a live call of
// 3 minutes to a mobile spend her 5; a live call to a national number,
// one that only rings and one that started yesterday do not.
func TestLiveCallsCountAgainstTheDailyMinutes(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		now := clk.Now()
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			if err := SaveServerLimits(ctx, tx, now, Limits{DailyMobileMinutes: 5}); err != nil {
				return err
			}
			start := now.Add(-time.Hour)
			return calling.WriteCalls(ctx, tx, []engine.CallRecord{{ID: "c1", Direction: engine.DirectionOutbound, TrunkID: "1",
				StartedAt: start, AnsweredAt: start.Add(time.Second), EndedAt: start.Add(time.Second + 2*time.Minute),
				Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCaller, Cause: asterisk.CauseNormal,
				From:       engine.Party{ExtensionID: "lena", Extension: "201", Name: "Lena"},
				To:         engine.Party{Number: "+491713920000", TrunkID: "1"},
				OutsideFor: "lena", OutsideNumber: "+491713920000"}})
		}); err != nil {
			t.Fatal(err)
		}
		g := NewCallLimits(db, clk.Now, nil)
		if err := g.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		lena := engine.Extension{ID: "lena"}
		today := now.Add(-10 * time.Minute)
		for _, c := range []struct {
			name string
			live engine.LiveOutside
			want string
		}{
			{"a mobile call up for 3 minutes", engine.LiveOutside{Number: "+491713920002", StartedAt: today, Talk: 3 * time.Minute}, engine.GuardDailyMinutes},
			{"a mobile call up for 2 minutes", engine.LiveOutside{Number: "+491713920002", StartedAt: today, Talk: 2 * time.Minute}, ""},
			{"a national call", engine.LiveOutside{Number: "+493023125002", StartedAt: today, Talk: 3 * time.Minute}, ""},
			{"a ringing mobile call", engine.LiveOutside{Number: "+491713920002", StartedAt: today}, ""},
			{"a mobile call from yesterday", engine.LiveOutside{Number: "+491713920002", StartedAt: now.Add(-25 * time.Hour), Talk: 3 * time.Minute}, ""},
		} {
			if got := g.Admit(lena, "+491713920001", []engine.LiveOutside{c.live}); got != c.want {
				t.Errorf("%s: %q, want %q", c.name, got, c.want)
			}
		}
	})
}

// A call counts toward the minutes of the day from the moment it ends,
// once: before the journal is read again, and after (#2582).
func TestACallThatJustEndedCountsAgainstTheDailyMinutes(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		clk := newClock()
		now := clk.Now()
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			return SaveServerLimits(ctx, tx, now, Limits{DailyMobileMinutes: 10})
		}); err != nil {
			t.Fatal(err)
		}
		g := NewCallLimits(db, clk.Now, nil)
		refresh := func() {
			if err := g.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
		}
		refresh()
		lena, ben := engine.Extension{ID: "lena"}, engine.Extension{ID: "ben"}
		start := now.Add(-time.Hour)
		used := func(what string, want int64) {
			t.Helper()
			if got := g.Used("lena")[ClassMobile]; got != want {
				t.Errorf("%s: used %d minutes, want %d", what, got, want)
			}
		}
		g.OutsideEnded("c1", "lena", engine.LiveOutside{Number: "+491713920000", StartedAt: start, Talk: 6 * time.Minute})
		used("just ended", 6)
		refresh()
		used("read before the journal wrote it", 6)
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			return calling.WriteCalls(ctx, tx, []engine.CallRecord{{ID: "c1", Direction: engine.DirectionOutbound, TrunkID: "1",
				StartedAt: start, AnsweredAt: start.Add(time.Second), EndedAt: start.Add(time.Second + 6*time.Minute),
				Outcome: engine.OutcomeAnswered, EndedBy: engine.EndedByCaller, Cause: asterisk.CauseNormal,
				From:       engine.Party{ExtensionID: "lena", Extension: "201", Name: "Lena"},
				To:         engine.Party{Number: "+491713920000", TrunkID: "1"},
				OutsideFor: "lena", OutsideNumber: "+491713920000"}})
		}); err != nil {
			t.Fatal(err)
		}
		refresh()
		used("in the journal", 6)
		g.OutsideEnded("c2", "lena", engine.LiveOutside{Number: "+491713920000", StartedAt: start, Talk: 4 * time.Minute})
		if got := g.Admit(lena, "+491713920001", nil); got != engine.GuardDailyMinutes {
			t.Errorf("10 of 10 minutes used: %q", got)
		}
		if got := g.Admit(ben, "+491713920001", nil); got != "" {
			t.Errorf("ben used none: %q", got)
		}
	})
}
