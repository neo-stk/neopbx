package calling

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// When an extension changes hands, the previous person's own devices go
// with them: their web callers and the apps they set up themselves. Phone
// apps and SIP devices an administrator set up stay with the extension
// with a new SIP password; desk phones stay as they are.
func TestAnExtensionThatChangesHandsKeepsNoneOfThePreviousPersonsDevices(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ada, ben := f.account("ada", f.main), f.account("ben", f.main)
		xid := f.extension("201", f.main)
		x, err := GetExtension(f.ctx, db, xid)
		if err != nil {
			t.Fatal(err)
		}
		x.AccountID = &ada
		f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, x); return err })

		ids := map[string]int64{}
		f.tx(func(tx *store.Tx) error {
			for _, d := range []Device{
				{Name: "Web caller", Kind: DeviceWeb, Transport: "ws"},
				{Name: "Her phone", Kind: DeviceApp, Transport: "ws"},
				{Name: "Desk", Kind: DeviceDeskPhone},
				{Name: "Softphone", Kind: DeviceSIP},
				{Name: "Office app", Kind: DeviceApp},
			} {
				d.ExtensionID, d.Enabled = xid, true
				id, _, err := f.s.CreateDevice(f.ctx, tx, d)
				if err != nil {
					return err
				}
				ids[d.Name] = id
			}
			// The phone she set up herself carries its client's id.
			_, err := tx.Exec(f.ctx, `UPDATE devices SET client_id = 'client-0123456789abcdef' WHERE id = ?`, ids["Her phone"])
			return err
		})
		sealed := map[string]string{}
		for name, id := range ids {
			d, err := GetDevice(f.ctx, db, id)
			if err != nil {
				t.Fatal(err)
			}
			sealed[name] = d.sealed
		}

		x.AccountID = &ben
		var effect MoveEffect
		f.tx(func(tx *store.Tx) error {
			var err error
			effect, err = f.s.UpdateExtension(f.ctx, tx, x)
			return err
		})
		for _, name := range []string{"Web caller", "Her phone"} {
			if _, err := GetDevice(f.ctx, db, ids[name]); err == nil {
				t.Errorf("%s stayed with the extension", name)
			}
			if _, err := f.s.WebDevice(f.ctx, ben, idText(ids[name])); err == nil {
				t.Errorf("%s is the new person's web device", name)
			}
		}
		for name, renewed := range map[string]bool{"Desk": false, "Softphone": true, "Office app": true} {
			d, err := GetDevice(f.ctx, db, ids[name])
			if err != nil {
				t.Fatalf("%s went: %v", name, err)
			}
			if (d.sealed != sealed[name]) != renewed {
				t.Errorf("%s: new password %v, want %v", name, d.sealed != sealed[name], renewed)
			}
		}
		if len(effect.Removed) != 2 || len(effect.Renewed) != 2 {
			t.Errorf("effect %+v", effect)
		}

		// A change that keeps the person changes no device.
		before := map[string]string{}
		for _, name := range []string{"Desk", "Softphone", "Office app"} {
			d, _ := GetDevice(f.ctx, db, ids[name])
			before[name] = d.sealed
		}
		x.Name = "Front desk"
		f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, x); return err })
		for name, s := range before {
			if d, _ := GetDevice(f.ctx, db, ids[name]); d.sealed != s {
				t.Errorf("%s got a new password without a change of hands", name)
			}
		}
	})
}
