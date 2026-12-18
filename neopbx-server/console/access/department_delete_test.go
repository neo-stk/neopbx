package access

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A department that still owns an extension is refused with its own error,
// not a failed foreign key (a 500); once the extension went, it goes
// (#366).
func TestADepartmentThatOwnsAnExtensionIsRefused(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		now := store.TimeValue(time.Now())
		ext, err := db.Insert(w.ctx, `INSERT INTO extensions (number, department_id, name, created_at, updated_at) VALUES ('301', ?, 'Front desk', ?, ?)`, w.d2, now, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.tx(func(tx *store.Tx) error { return DeleteDepartment(w.ctx, tx, w.d2) }); !errors.Is(err, ErrDepartmentInUse) {
			t.Fatalf("delete answered %v, want ErrDepartmentInUse", err)
		}
		if _, err := db.Exec(w.ctx, `DELETE FROM extensions WHERE id = ?`, ext); err != nil {
			t.Fatal(err)
		}
		if err := w.tx(func(tx *store.Tx) error { return DeleteDepartment(w.ctx, tx, w.d2) }); err != nil {
			t.Fatalf("the empty department was not deleted: %v", err)
		}
	})
}

// departmentParts names every table whose foreign key to departments keeps
// the department: a new one must be added, or its rows make a delete fail
// with a 500 again.
func TestDepartmentPartsAreTheSchemasKeepingForeignKeys(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := t.Context()
	rows, err := db.Query(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	var keeping []string
	for _, table := range tables {
		fks, err := db.Query(ctx, `SELECT "table", "from", on_delete FROM pragma_foreign_key_list(?)`, table)
		if err != nil {
			t.Fatal(err)
		}
		for fks.Next() {
			var target, from, onDelete string
			if err := fks.Scan(&target, &from, &onDelete); err != nil {
				t.Fatal(err)
			}
			if target != "departments" || onDelete == "CASCADE" || onDelete == "SET NULL" || table == "memberships" {
				continue
			}
			if from != "department_id" {
				t.Errorf("%s keeps its department through %s; DeleteDepartment counts department_id only", table, from)
			}
			keeping = append(keeping, table)
		}
		fks.Close()
	}
	slices.Sort(keeping)
	keeping = slices.Compact(keeping)
	if !slices.Equal(keeping, departmentParts) {
		t.Errorf("tables keeping a department: %v\ndepartmentParts: %v", keeping, departmentParts)
	}
}
