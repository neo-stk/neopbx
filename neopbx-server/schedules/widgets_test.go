package schedules

import (
	"context"
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Office hours a live chat widget follows are in use: they cannot be
// deleted, and in multi-company mode they do not move to another company
// (#627).
func TestOfficeHoursALiveChatWidgetFollowsAreInUse(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		main, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		var sales int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			sales, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales"})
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
		now := store.TimeValue(at("2027-03-03 09:00"))
		if _, err := db.Exec(ctx, `INSERT INTO chat_widgets (department_id, name, public_key, schedule_id, created_at, updated_at)
			VALUES (?, 'Website', 'k1', ?, ?, ?)`, main, idText(id), now, now); err != nil {
			t.Fatal(err)
		}
		uses, err := Uses(ctx, db, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(uses) != 1 || uses[0].Kind != UseLiveChatWidget || uses[0].Name != "Website" {
			t.Errorf("uses %+v", uses)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Delete(ctx, tx, id) }); !errors.Is(err, ErrInUse) {
			t.Errorf("delete while a widget follows them: %v", err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return access.SetMultiCompany(ctx, tx, true) }); err != nil {
			t.Fatal(err)
		}
		y := x
		y.DepartmentID = sales
		if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Update(ctx, tx, y) }); !errors.Is(err, ErrUsedElsewhere) {
			t.Errorf("move to another company while Main's widget follows them: %v", err)
		}
		if _, err := db.Exec(ctx, `UPDATE chat_widgets SET schedule_id = ''`); err != nil {
			t.Fatal(err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return s.Delete(ctx, tx, id) }); err != nil {
			t.Errorf("delete without uses: %v", err)
		}
	})
}
