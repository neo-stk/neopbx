package hotdesk

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// When an extension goes to another person, the previous person's hot-desk
// PIN goes and the extension is logged out of the shared phones it is
// logged in at.
func TestAPersonsHotDeskPINAndLoginLeaveWithThem(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		cs, err := calling.New(db, "test-only-secret-0123456789abcdef")
		must(err)
		dept, err := access.DefaultDepartment(ctx, db)
		must(err)
		now := store.TimeValue(time.Now())
		var ada, ben, xid, shared, other int64
		must(db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			for _, p := range []*int64{&ada, &ben} {
				name := "ada"
				if p == &ben {
					name = "ben"
				}
				if *p, err = tx.Insert(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES (?, ?, ?)`, name, now, now); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, *p, dept, now); err != nil {
					return err
				}
			}
			if xid, err = cs.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Desk 201", Enabled: true, AccountID: &ada}); err != nil {
				return err
			}
			hall, err := cs.CreateExtension(ctx, tx, calling.Extension{Number: "290", DepartmentID: dept, Name: "Hall", Enabled: true})
			if err != nil {
				return err
			}
			if shared, _, err = cs.CreateDevice(ctx, tx, calling.Device{ExtensionID: hall, Name: "Shared", Kind: calling.DeviceDeskPhone, Enabled: true}); err != nil {
				return err
			}
			if other, _, err = cs.CreateDevice(ctx, tx, calling.Device{ExtensionID: hall, Name: "Other", Kind: calling.DeviceDeskPhone, Enabled: true}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO hotdesk_users (extension_id, allowed, pin_hash, failures, updated_at) VALUES (?, 1, 'hash', 2, ?)`, xid, now); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO hotdesk_devices (device_id, extension_id, logged_in_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, shared, xid, now, now, now); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO hotdesk_devices (device_id, created_at, updated_at) VALUES (?, ?, ?)`, other, now, now)
			return err
		}))
		x, err := calling.GetExtension(ctx, db, xid)
		must(err)
		x.AccountID = &ben
		must(db.InTx(ctx, func(tx *store.Tx) error { _, err := cs.UpdateExtension(ctx, tx, x); return err }))

		var pin string
		var failures int
		must(db.QueryRow(ctx, `SELECT pin_hash, failures FROM hotdesk_users WHERE extension_id = ?`, xid).Scan(&pin, &failures))
		if pin != "" || failures != 0 {
			t.Errorf("the PIN stayed: %q, %d failures", pin, failures)
		}
		var at *int64
		must(db.QueryRow(ctx, `SELECT extension_id FROM hotdesk_devices WHERE device_id = ?`, shared).Scan(&at))
		if at != nil {
			t.Errorf("the shared phone is still logged in as extension %d", *at)
		}
	})
}
