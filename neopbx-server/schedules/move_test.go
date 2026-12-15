package schedules

import (
	"context"
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Office hours that a DID of one company follows do not move to another
// company in multi-company mode (#384).
func TestOfficeHoursInUseDoNotMoveToAnotherCompany(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		main, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		var sales int64
		now := at("2027-03-03 09:00")
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			d, _, _ := access.GetDepartment(ctx, tx, main)
			d.NumberRangeStart, d.NumberRangeEnd = "200", "299"
			if err := access.UpdateDepartment(ctx, tx, d); err != nil {
				return err
			}
			sales, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales", NumberRangeStart: "300", NumberRangeEnd: "399"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		s := New(db)
		x := office()
		x.DepartmentID, x.TimeZone = main, "Europe/Berlin"
		var id int64
		if err := db.InTx(ctx, func(tx *store.Tx) error { id, err = s.Create(ctx, tx, x); return err }); err != nil {
			t.Fatal(err)
		}
		x.ID = id
		if _, err := db.Exec(ctx, `INSERT INTO trunks (name, created_at, updated_at) VALUES ('T', ?, ?)`,
			store.TimeValue(now), store.TimeValue(now)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO dids (number, trunk_id, department_id, name, schedule_id, created_at, updated_at)
			VALUES ('+493023125100', (SELECT MAX(id) FROM trunks), ?, 'Main line', ?, ?, ?)`, main, idText(id), store.TimeValue(now), store.TimeValue(now)); err != nil {
			t.Fatal(err)
		}
		move := func() error {
			y := x
			y.DepartmentID = sales
			return db.InTx(ctx, func(tx *store.Tx) error { return s.Update(ctx, tx, y) })
		}
		if err := move(); err != nil {
			t.Fatalf("single-company move: %v", err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			if err := s.Update(ctx, tx, x); err != nil {
				return err
			}
			return access.SetMultiCompany(ctx, tx, true)
		}); err != nil {
			t.Fatal(err)
		}
		if err := move(); !errors.Is(err, ErrUsedElsewhere) {
			t.Fatalf("move while Main's DID follows it: %v", err)
		}
		// A change that keeps the department is no move.
		if err := db.InTx(ctx, func(tx *store.Tx) error { y := x; y.Name = "Front desk"; return s.Update(ctx, tx, y) }); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `UPDATE dids SET schedule_id = ''`); err != nil {
			t.Fatal(err)
		}
		if err := move(); err != nil {
			t.Fatalf("move without uses: %v", err)
		}
	})
}
