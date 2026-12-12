package fax

import (
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// In multi-company mode a fax to another company's box number is refused
// and reaches nobody; in single-company mode it arrives (#493).
func TestAFaxDoesNotReachAnotherCompanysBox(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		jana, b := f.sender()
		f.tx(func(tx *store.Tx) error {
			for id, r := range map[int64][2]string{f.main: {"200", "899"}, f.sales: {"900", "999"}} {
				d, _, err := access.GetDepartment(f.ctx, tx, id)
				if err != nil {
					return err
				}
				d.NumberRangeStart, d.NumberRangeEnd = r[0], r[1]
				if err := access.UpdateDepartment(f.ctx, tx, d); err != nil {
					return err
				}
			}
			return nil
		})
		sales := f.box(Box{DepartmentID: f.sales, Name: "Sales fax", Kind: KindDepartment, Number: "988", MailTo: []string{"sales@fernhill.example"}})
		if x, err := f.submit(jana, b, "988", pngUpload(t), false); err != nil || x.Status != StatusSent {
			t.Fatalf("single-company mode: %+v %v", x, err)
		}
		f.tx(func(tx *store.Tx) error { return access.SetMultiCompany(f.ctx, tx, true) })
		if _, err := f.submit(jana, b, "988", pngUpload(t), false); !errors.Is(err, ErrRecipientInvalid) {
			t.Fatalf("a fax to another company's box: %v", err)
		}
		in, _, _ := ListFaxes(f.ctx, db, FaxFilter{Scope: access.Scope{All: true}, BoxID: sales.ID}, 10, 0)
		if len(in) != 1 {
			t.Fatalf("the sales box holds %d faxes, want the one from single-company mode", len(in))
		}
	})
}
