package forwarding

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// When an extension goes to another person, the previous person's mobile
// number and their forwards to their own numbers go with them; a forward
// to another extension is the extension's and stays.
func TestAPersonsOwnForwardingLeavesWithThem(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		cs, err := calling.New(db, "test-only-secret-0123456789abcdef")
		if err != nil {
			t.Fatal(err)
		}
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(time.Now())
		var ada, ben, xid int64
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		must(db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			if ada, err = tx.Insert(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('ada', ?, ?)`, now, now); err != nil {
				return err
			}
			if ben, err = tx.Insert(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('ben', ?, ?)`, now, now); err != nil {
				return err
			}
			for _, id := range []int64{ada, ben} {
				if _, err := tx.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, id, dept, now); err != nil {
					return err
				}
			}
			xid, err = cs.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Desk 201", Enabled: true, AccountID: &ada})
			return err
		}))
		must(db.InTx(ctx, func(tx *store.Tx) error {
			for _, q := range []struct {
				sql  string
				args []any
			}{
				{`INSERT INTO extension_status (extension_id, status, message, mobile_number, mobile_confirm, changed_at, updated_at)
					VALUES (?, 'away', 'At the dentist', '+493023125077', 1, ?, ?)`, []any{xid, now, now}},
				{`INSERT INTO status_profiles (extension_id, status, ring_mobile, updated_at) VALUES (?, 'available', 1, ?)`, []any{xid, now}},
				{`INSERT INTO status_forwards (extension_id, status, condition, caller, target_kind, target_id) VALUES (?, 'available', 'no_answer', '', 'external_number', '+493023125078')`, []any{xid}},
				{`INSERT INTO status_forwards (extension_id, status, condition, caller, target_kind, target_id) VALUES (?, 'available', 'busy', '', 'my_mobile', '')`, []any{xid}},
				{`INSERT INTO status_forwards (extension_id, status, condition, caller, target_kind, target_id) VALUES (?, 'away', 'always', '', 'extension', '7')`, []any{xid}},
			} {
				if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
					return err
				}
			}
			return nil
		}))
		x, err := calling.GetExtension(ctx, db, xid)
		must(err)
		x.AccountID = &ben
		must(db.InTx(ctx, func(tx *store.Tx) error { _, err := cs.UpdateExtension(ctx, tx, x); return err }))

		var status, message, mobile string
		var ringMobile int
		must(db.QueryRow(ctx, `SELECT status, message, mobile_number FROM extension_status WHERE extension_id = ?`, xid).Scan(&status, &message, &mobile))
		must(db.QueryRow(ctx, `SELECT ring_mobile FROM status_profiles WHERE extension_id = ?`, xid).Scan(&ringMobile))
		if status != "available" || message != "" || mobile != "" || ringMobile != 0 {
			t.Errorf("status %q %q, mobile %q, ring mobile %d", status, message, mobile, ringMobile)
		}
		rows, err := db.Query(ctx, `SELECT target_kind FROM status_forwards WHERE extension_id = ?`, xid)
		must(err)
		var kinds []string
		for rows.Next() {
			var k string
			must(rows.Scan(&k))
			kinds = append(kinds, k)
		}
		rows.Close()
		if len(kinds) != 1 || kinds[0] != "extension" {
			t.Errorf("forwards left %v, want the one to another extension", kinds)
		}
	})
}
