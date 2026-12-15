package calling

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The directory names the department of every extension and number, so
// the engine keeps companies apart at call time (#365, #368, #493).
func TestTheDirectoryGivesTheEngineEveryDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			d, _, _ := access.GetDepartment(f.ctx, tx, f.main)
			d.NumberRangeStart, d.NumberRangeEnd = "200", "299"
			return access.UpdateDepartment(f.ctx, tx, d)
		})
		alice := f.extension("201", f.main)
		bob := f.extension("202", f.main)
		carol := f.extension("301", f.sales)
		hours := f.schedule("Sales hours", f.sales)
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		f.s.Changed()
		dir := f.s.Directory()
		r, err := dir.Routing(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		ref := func(id int64) engine.Ref { return engine.Ref{Kind: engine.DestinationExtension, ID: idText(id)} }
		if r.Departments[ref(alice)] != idText(f.main) || r.Departments[ref(carol)] != idText(f.sales) {
			t.Fatalf("departments %v", r.Departments)
		}
		if !r.DepartmentKinds[engine.DestinationExtension] {
			t.Fatalf("kinds %v", r.DepartmentKinds)
		}
		if !r.DepartmentKinds[engine.DestinationSchedule] || r.Departments[engine.Ref{Kind: engine.DestinationSchedule, ID: hours}] != idText(f.sales) {
			t.Error("office hours missing from the department checks")
		}
		from, err := dir.Extension(f.ctx, idText(alice))
		if err != nil {
			t.Fatal(err)
		}
		if d, err := engine.Decide(f.ctx, dir, r, from, engine.Device{}, "301", false); err != nil || d.Kind != engine.DecideUnknown {
			t.Fatalf("Alice dials Sales' 301: %+v %v", d, err)
		}
		if d, err := engine.Decide(f.ctx, dir, r, from, engine.Device{}, "202", false); err != nil || d.Kind != engine.DecideInternal ||
			d.Destination.ID != idText(bob) {
			t.Fatalf("Alice dials 202: %+v %v", d, err)
		}
	})
}
