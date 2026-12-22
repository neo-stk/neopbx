package ivr

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// An extension an admin hides in the phonebook is hidden from dial by name.
func TestTheStoreKnowsWhoIsHiddenInThePhonebook(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		cs, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		var shown, hidden int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			if shown, err = cs.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Anna", Enabled: true}); err != nil {
				return err
			}
			hidden, err = cs.CreateExtension(ctx, tx, calling.Extension{Number: "202", DepartmentID: dept, Name: "Bernd", Enabled: true, HideInPhonebook: true})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		got, err := New(db).Hidden(ctx)
		if err != nil || !got[idText(hidden)] || got[idText(shown)] {
			t.Errorf("hidden %v %v", got, err)
		}
	})
}
