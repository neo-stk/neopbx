package ringgroups

import (
	"strconv"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

// A ring group keeps its office hours and their destinations (#316); a
// schedule that does not exist is refused, and the schedule lists the
// group among the things that follow it.
func TestARingGroupKeepsItsOfficeHours(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		member, closed := f.extension("201", f.main), f.extension("202", f.main)
		var sched int64
		f.tx(func(tx *store.Tx) error {
			var err error
			sched, err = schedules.New(db).Create(f.ctx, tx, schedules.Schedule{DepartmentID: f.main, Name: "Support hours", TimeZone: "UTC",
				Hours: []schedules.Range{{Day: "monday", Start: "09:00", End: "17:00"}}})
			return err
		})
		hours := calling.OfficeHours{ScheduleID: strconv.FormatInt(sched, 10),
			ClosedDestination: &calling.Destination{Kind: calling.KindExtension, ID: strconv.FormatInt(closed, 10)}}
		id, err := f.ringGroup(RingGroup{DepartmentID: f.main, Number: "600", Name: "Support", Members: []Member{{ExtensionID: member}},
			OfficeHours: hours})
		if err != nil {
			t.Fatal(err)
		}
		var got RingGroup
		f.tx(func(tx *store.Tx) error { got, err = GetRingGroup(f.ctx, tx, id); return err })
		if got.ScheduleID != hours.ScheduleID || got.ClosedDestination == nil || *got.ClosedDestination != *hours.ClosedDestination ||
			got.BreakDestination != nil || got.HolidayDestination != nil {
			t.Fatalf("office hours %+v, want %+v", got.OfficeHours, hours)
		}
		uses, err := schedules.Uses(f.ctx, db, sched)
		if err != nil || len(uses) != 1 || uses[0].Kind != schedules.UseRingGroup {
			t.Fatalf("uses %+v %v, want the ring group", uses, err)
		}
		_, err = f.ringGroup(RingGroup{DepartmentID: f.main, Number: "601", Name: "Sales",
			OfficeHours: calling.OfficeHours{ScheduleID: "999999"}})
		wantProblem(t, err, calling.ErrScheduleInvalid)
	})
}
