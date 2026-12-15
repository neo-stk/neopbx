package calling

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

func (f *fixture) schedule(name string, dept int64) string {
	f.t.Helper()
	var id int64
	f.tx(func(tx *store.Tx) error {
		var err error
		id, err = f.s.Schedules().Create(f.ctx, tx, schedules.Schedule{Name: name, DepartmentID: dept})
		return err
	})
	return idText(id)
}

func TestDIDsAndInboundRulesKeepTheirOfficeHours(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		alice := f.extension("201", f.main)
		bob := f.extension("202", f.main)
		trunk := f.genericTrunk("Carrier")
		sched := f.schedule("Office", f.main)
		closed := &Destination{Kind: KindExtension, ID: idText(bob)}
		did := DID{Number: "+493023125100", TrunkID: trunk, DepartmentID: f.main,
			Destination: &Destination{Kind: KindExtension, ID: idText(alice)},
			OfficeHours: OfficeHours{ScheduleID: sched, ClosedDestination: closed}}
		var didID int64
		f.tx(func(tx *store.Tx) error {
			var err error
			didID, err = f.s.CreateDID(f.ctx, tx, did)
			return err
		})
		got, err := GetDID(f.ctx, db, didID)
		if err != nil || got.ScheduleID != sched || got.ClosedDestination == nil || *got.ClosedDestination != *closed ||
			got.BreakDestination != nil {
			t.Fatalf("read back %+v %v", got, err)
		}
		// A destination for closed hours needs a schedule, and the
		// schedule must exist.
		bad := did
		bad.Number, bad.ScheduleID = "+493023125101", ""
		wantProblem(t, f.try(func(tx *store.Tx) error { _, err := f.s.CreateDID(f.ctx, tx, bad); return err }), ErrScheduleInvalid)
		bad.ScheduleID = "999999"
		wantProblem(t, f.try(func(tx *store.Tx) error { _, err := f.s.CreateDID(f.ctx, tx, bad); return err }), ErrScheduleInvalid)
		bad.ScheduleID, bad.HolidayDestination = sched, &Destination{Kind: KindExtension, ID: "999999"}
		wantProblem(t, f.try(func(tx *store.Tx) error { _, err := f.s.CreateDID(f.ctx, tx, bad); return err }), ErrDestinationInvalid)

		rule := InboundRule{DIDID: didID, CallerPattern: "*", Destination: Destination{Kind: KindExtension, ID: idText(bob)},
			OfficeHours: OfficeHours{ScheduleID: sched}}
		var ruleID int64
		f.tx(func(tx *store.Tx) error {
			var err error
			ruleID, err = f.s.CreateInboundRule(f.ctx, tx, rule)
			return err
		})
		if r, _ := GetInboundRule(f.ctx, db, ruleID); r.ScheduleID != sched {
			t.Fatalf("rule %+v", r)
		}
		uses, err := schedules.Uses(f.ctx, db, mustID(t, sched))
		if err != nil || len(uses) != 2 {
			t.Fatalf("uses %+v %v", uses, err)
		}

		// The engine's routing data carries the hours and the source.
		f.s.Changed()
		r, err := f.s.Directory().Routing(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		ed := r.DIDs["+493023125100"]
		if ed.Hours.Schedule != sched || ed.Hours.Closed != (engine.Ref{Kind: engine.DestinationExtension, ID: idText(bob)}) {
			t.Fatalf("engine DID %+v", ed)
		}
		if len(r.Inbound) != 1 || r.Inbound[0].Hours.Schedule != sched || r.Hours == nil {
			t.Fatalf("engine rules %+v, hours %v", r.Inbound, r.Hours)
		}
		if st, err := r.Hours.HoursState(f.ctx, sched, time.Now()); err != nil || st != engine.HoursClosed {
			t.Fatalf("a schedule without hours is closed: %s %v", st, err)
		}
	})
}

func TestTheDirectoryResolvesNumbersOfOtherKinds(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error { return Reserve(f.ctx, tx, "500", "ivr_menu", 7, f.main, time.Now) })
		f.s.Changed()
		d, err := f.s.Directory().ResolveNumber(f.ctx, "500")
		if err != nil || d.Kind != "ivr_menu" || d.ID != "7" || d.Number != "500" {
			t.Fatalf("%+v %v", d, err)
		}
	})
}

func mustID(t *testing.T, s string) int64 {
	t.Helper()
	id, ok := parseID(s)
	if !ok {
		t.Fatalf("id %q", s)
	}
	return id
}
