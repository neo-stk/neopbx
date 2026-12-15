package calling

import (
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// An extension that a DID of its company sends calls to does not move to
// another company in multi-company mode; once nothing of the old company
// points at it, it may (#384).
func TestARecordInUseDoesNotMoveToAnotherCompany(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			d, _, _ := access.GetDepartment(f.ctx, tx, f.main)
			d.NumberRangeStart, d.NumberRangeEnd = "200", "299"
			return access.UpdateDepartment(f.ctx, tx, d)
		})
		x := f.extension("201", f.main)
		_, did, _ := f.pointAtExtension(x)
		move := func() error {
			return f.try(func(tx *store.Tx) error {
				e, err := GetExtension(f.ctx, tx, x)
				if err != nil {
					return err
				}
				e.Number, e.DepartmentID = "301", f.sales
				_, err = f.s.UpdateExtension(f.ctx, tx, e)
				return err
			})
		}
		// Single-company mode: departments are no companies.
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, false) })
		if err := move(); err != nil {
			t.Fatalf("single-company move: %v", err)
		}
		f.tx(func(tx *store.Tx) error {
			e, _ := GetExtension(f.ctx, tx, x)
			e.Number, e.DepartmentID = "201", f.main
			_, err := f.s.UpdateExtension(f.ctx, tx, e)
			return err
		})
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		wantProblem(t, move(), ErrUsedByAnotherCompany)
		// A number change inside the company is no move.
		f.tx(func(tx *store.Tx) error {
			e, _ := GetExtension(f.ctx, tx, x)
			e.Number = "202"
			_, err := f.s.UpdateExtension(f.ctx, tx, e)
			return err
		})
		// The DID and its rule let go of the extension: the move goes through.
		f.tx(func(tx *store.Tx) error {
			if _, err := tx.Exec(f.ctx, `DELETE FROM inbound_rules WHERE did_id = ?`, did); err != nil {
				return err
			}
			d, err := GetDID(f.ctx, tx, did)
			if err != nil {
				return err
			}
			d.Destination = nil
			return f.s.UpdateDID(f.ctx, tx, d)
		})
		if err := move(); err != nil {
			t.Fatalf("move without uses: %v", err)
		}
	})
}

// An SMS number of the chat that sends its messages to an extension keeps
// the extension in its company like a DID does.
func TestAnExtensionAnSMSNumberUsesDoesNotMoveToAnotherCompany(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		f.tx(func(tx *store.Tx) error {
			d, _, _ := access.GetDepartment(f.ctx, tx, f.main)
			d.NumberRangeStart, d.NumberRangeEnd = "200", "299"
			return access.UpdateDepartment(f.ctx, tx, d)
		})
		x := f.extension("201", f.main)
		_, did, _ := f.pointAtExtension(x)
		// Only the chat points at the extension: the DID itself calls nowhere.
		f.tx(func(tx *store.Tx) error {
			if _, err := tx.Exec(f.ctx, `DELETE FROM inbound_rules WHERE did_id = ?`, did); err != nil {
				return err
			}
			d, err := GetDID(f.ctx, tx, did)
			if err != nil {
				return err
			}
			d.Destination = nil
			if err := f.s.UpdateDID(f.ctx, tx, d); err != nil {
				return err
			}
			_, err = tx.Exec(f.ctx, `INSERT INTO chat_sms_numbers (did_id, department_id, destination_kind, destination_id, created_at, updated_at)
				VALUES (?, ?, 'extension', ?, ?, ?)`, did, f.main, strconv.FormatInt(x, 10), store.TimeValue(time.Now()), store.TimeValue(time.Now()))
			return err
		})
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		move := func() error {
			return f.try(func(tx *store.Tx) error {
				e, err := GetExtension(f.ctx, tx, x)
				if err != nil {
					return err
				}
				e.Number, e.DepartmentID = "301", f.sales
				_, err = f.s.UpdateExtension(f.ctx, tx, e)
				return err
			})
		}
		wantProblem(t, move(), ErrUsedByAnotherCompany)
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `DELETE FROM chat_sms_numbers WHERE did_id = ?`, did)
			return err
		})
		if err := move(); err != nil {
			t.Fatalf("move without the SMS number: %v", err)
		}
	})
}
