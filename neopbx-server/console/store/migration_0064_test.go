package store_test

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// On a database that main's migrations brought to 0063, 0064 gives the
// faxes sent or received before their pages as pages done and leaves the
// others, which went out with none whole or wait in the queue, at 0.
func TestMigration0064CountsThePagesOfFaxesFromBefore(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 64 })
		if at < 0 {
			t.Fatal("migration 0064 not found")
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(f0)
		var main int64
		if err := db.QueryRow(ctx, `SELECT id FROM departments WHERE is_default = 1`).Scan(&main); err != nil {
			t.Fatal(err)
		}
		box, err := db.Insert(ctx, `INSERT INTO fax_boxes (department_id, name, kind, created_at, updated_at) VALUES (?, 'Office', 'department', ?, ?)`,
			main, now, now)
		if err != nil {
			t.Fatal(err)
		}
		ids := map[string]int64{}
		for _, x := range []struct{ direction, status string }{{"in", "received"}, {"out", "sent"}, {"out", "failed"}, {"out", "queued"}, {"in", "receiving"}} {
			id, err := db.Insert(ctx, `INSERT INTO faxes (box_id, department_id, direction, status, pages, created_at) VALUES (?, ?, ?, ?, 4, ?)`,
				box, main, x.direction, x.status, now)
			if err != nil {
				t.Fatal(err)
			}
			ids[x.status] = id
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0064: %v", err)
		}
		for status, want := range map[string]int{"received": 4, "sent": 4, "failed": 0, "queued": 0, "receiving": 0} {
			var done, pages int
			if err := db.QueryRow(ctx, `SELECT pages_done, pages FROM faxes WHERE id = ?`, ids[status]).Scan(&done, &pages); err != nil {
				t.Fatal(err)
			}
			if done != want || pages != 4 {
				t.Errorf("a fax %s before: pages_done %d, pages %d; want %d and 4", status, done, pages, want)
			}
		}
	})
}
