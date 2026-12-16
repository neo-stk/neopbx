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

// handOverSetup gives extension 201 to ada with her devices.
func handOverSetup(t *testing.T, f *fixture) (x Extension, ada, ben int64, ids map[string]int64) {
	t.Helper()
	ada, ben = f.account("ada", f.main), f.account("ben", f.main)
	f.tx(func(tx *store.Tx) error {
		_, err := tx.Exec(f.ctx, `UPDATE accounts SET first_name = 'Ada', last_name = 'Lang' WHERE id = ?`, ada)
		if err == nil {
			_, err = tx.Exec(f.ctx, `UPDATE accounts SET first_name = 'Ben', last_name = 'Kohl' WHERE id = ?`, ben)
		}
		return err
	})
	xid := f.extension("201", f.main)
	x, err := GetExtension(f.ctx, f.db, xid)
	if err != nil {
		t.Fatal(err)
	}
	x.AccountID, x.Name = &ada, "Ada Lang"
	f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, x); return err })
	ids = map[string]int64{}
	f.tx(func(tx *store.Tx) error {
		for _, d := range []Device{{Name: "Web caller", Kind: DeviceWeb, Transport: "ws"}, {Name: "Softphone", Kind: DeviceSIP}} {
			d.ExtensionID, d.Enabled = xid, true
			id, _, err := f.s.CreateDevice(f.ctx, tx, d)
			if err != nil {
				return err
			}
			ids[d.Name] = id
		}
		return nil
	})
	return x, ada, ben, ids
}

// The extension's name follows the new person when it was the previous
// person's name; a name that is no person's stays.
func TestTheNameFollowsTheNewPersonWhenItWasThePreviousPersons(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		x, _, ben, _ := handOverSetup(t, f)
		x.AccountID = &ben
		f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, x); return err })
		if got, _ := GetExtension(f.ctx, db, x.ID); got.Name != "Ben Kohl" {
			t.Fatalf("name %q, want the new person's", got.Name)
		}
		got, _ := GetExtension(f.ctx, db, x.ID)
		got.Name, got.AccountID = "Reception", nil
		f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, got); return err })
		ada := f.account("ada2", f.main)
		got.AccountID = &ada
		f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, got); return err })
		if again, _ := GetExtension(f.ctx, db, x.ID); again.Name != "Reception" {
			t.Fatalf("a role's name became %q", again.Name)
		}
	})
}

// An account that is deleted lets its extension go first, as an unassign:
// its devices are gone or renewed before the extension goes to the next
// person, who gets none of them.
func TestAnExtensionOfADeletedAccountKeepsNoneOfItsDevices(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		x, ada, ben, ids := handOverSetup(t, f)
		soft, _ := GetDevice(f.ctx, db, ids["Softphone"])
		var effect MoveEffect
		f.tx(func(tx *store.Tx) error {
			var err error
			_, effect, _, err = f.s.HandOverAccount(f.ctx, tx, ada)
			if err != nil {
				return err
			}
			_, err = tx.Exec(f.ctx, `DELETE FROM accounts WHERE id = ?`, ada)
			return err
		})
		if len(effect.Removed) != 1 || len(effect.Renewed) != 1 || effect.PreviousAccount == nil || *effect.PreviousAccount != ada {
			t.Fatalf("effect %+v", effect)
		}
		got, _ := GetExtension(f.ctx, db, x.ID)
		got.AccountID = &ben
		f.tx(func(tx *store.Tx) error { _, err := f.s.UpdateExtension(f.ctx, tx, got); return err })
		if _, err := GetDevice(f.ctx, db, ids["Web caller"]); err == nil {
			t.Error("the deleted person's web caller went to the next person")
		}
		if d, _ := GetDevice(f.ctx, db, ids["Softphone"]); d.sealed == soft.sealed {
			t.Error("the softphone kept the deleted person's password")
		}
	})
}

// The devices a change of person removed reach the OnDevicesRemoved hooks
// (the web caller's sockets close at once).
func TestRemovedDevicesReachTheHooks(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		x, _, ben, ids := handOverSetup(t, f)
		var dropped []string
		f.s.OnDevicesRemoved(func(id string) { dropped = append(dropped, id) })
		x.AccountID = &ben
		var effect MoveEffect
		f.tx(func(tx *store.Tx) error {
			var err error
			effect, err = f.s.UpdateExtension(f.ctx, tx, x)
			return err
		})
		f.s.DevicesRemoved(effect.Removed)
		if len(dropped) != 1 || dropped[0] != idText(ids["Web caller"]) {
			t.Fatalf("dropped %v", dropped)
		}
	})
}
