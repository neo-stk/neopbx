package calling

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The log names both outside numbers of a call, finds it by either and
// gives the added one back to a restarted engine; a call the server lost
// counts the added number up to its last sign (#2669).
func TestTheLogKeepsBothOutsideNumbersOfACall(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		start := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
		at := func(m int) time.Time { return start.Add(time.Duration(m) * time.Minute) }
		record := func(id string) engine.CallRecord {
			return engine.CallRecord{ID: id, Direction: engine.DirectionOutbound, TrunkID: "1", StartedAt: start, AnsweredAt: start,
				From: engine.Party{ExtensionID: "7", Extension: "201", Number: "201"}, To: engine.Party{Number: "+493023125010", TrunkID: "1"},
				OutsideFor: "7", OutsideNumber: "+493023125010",
				Legs: []engine.LegRecord{
					{Channel: "a", Role: engine.RoleCaller, ExtensionID: "7", StartedAt: start, AnsweredAt: start},
					{Channel: "b", Role: engine.RoleCallee, TrunkID: "1", Number: "+493023125010", StartedAt: start, AnsweredAt: start},
					{Channel: "c", Role: engine.RoleCallee, TrunkID: "1", Number: "03023125011", StartedAt: at(1), AnsweredAt: at(2),
						OutsideFor: "8", OutsideNumber: "+493023125011"},
				}}
		}
		ended, lost := record("c1"), record("c2")
		ended.EndedAt, ended.Outcome, ended.EndedBy, ended.Cause = at(5), engine.OutcomeAnswered, engine.EndedByCaller, asterisk.CauseNormal
		ended.Legs[2].EndedAt, ended.Legs[2].OutsideTime = at(5), 3*time.Minute
		// The last the journal heard of the lost call: its other leg went
		lost.Legs[1].EndedAt = at(6)
		if err := db.InTx(ctx, func(tx *store.Tx) error { return WriteCalls(ctx, tx, []engine.CallRecord{ended, lost}) }); err != nil {
			t.Fatal(err)
		}
		all := access.Scope{All: true}
		for _, f := range []CallFilter{{Number: "+49 30 23125011"}, {Number: "+493023125011"}, {Query: "23125011"}, {Query: "30 23125011"}, {Query: "23125010"}} {
			got, n, err := ListCalls(ctx, db, all, f, 10, 0)
			if err != nil || n != 2 || len(got) != 2 || !slices.Equal(got[0].AlsoCalled, []string{"+493023125011"}) {
				t.Errorf("%+v finds %d calls, %+v %v", f, n, got, err)
			}
		}
		if c, _, err := GetCall(ctx, db, "c1"); err != nil || c.ToNumber != "+493023125010" || !slices.Equal(c.AlsoCalled, []string{"+493023125011"}) {
			t.Errorf("the call: to %q, also %v, %v", c.ToNumber, c.AlsoCalled, err)
		}
		legs, _, ok, err := NewJournal(db).History(ctx, "c1")
		if err != nil || !ok || legs[2].OutsideFor != "8" || legs[2].OutsideNumber != "+493023125011" || legs[2].OutsideTime != 3*time.Minute {
			t.Errorf("history %+v %v", legs, err)
		}
		if _, err := CloseInterrupted(ctx, db, at(60)); err != nil {
			t.Fatal(err)
		}
		var ms int64
		if err := db.QueryRow(ctx, `SELECT outside_ms FROM call_legs WHERE call_id = 'c2' AND position = 2`).Scan(&ms); err != nil || ms != (4*time.Minute).Milliseconds() {
			t.Errorf("the lost call's added number talked %d ms, %v", ms, err)
		}

		// A first number that left counts by its leg and is no second one
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			left := record("c4")
			left.OutsideFor, left.OutsideNumber = "", ""
			left.Legs[1].OutsideFor, left.Legs[1].OutsideNumber, left.Legs[1].OutsideTime = "7", "+493023125010", time.Minute
			return WriteCalls(ctx, tx, []engine.CallRecord{left})
		}); err != nil {
			t.Fatal(err)
		}
		if c, _, err := GetCall(ctx, db, "c4"); err != nil || !slices.Equal(c.AlsoCalled, []string{"+493023125011"}) {
			t.Errorf("a call whose first number left also names %v, %v", c.AlsoCalled, err)
		}

		// A help line someone added keeps its number out of the leg too
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			help := record("c3")
			help.HelpLine = true
			return WriteCalls(ctx, tx, []engine.CallRecord{help})
		}); err != nil {
			t.Fatal(err)
		}
		if c, _, err := GetCall(ctx, db, "c3"); err != nil || len(c.AlsoCalled) != 0 {
			t.Errorf("the help line call also names %v, %v", c.AlsoCalled, err)
		}
	})
}
