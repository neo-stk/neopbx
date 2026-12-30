package calling

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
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

// A softphone an administrator set up that was on an emergency call within the
// hour leaves with the person who called, so the call back still reaches their
// login; the extension gets one like it with a login of its own (#2854).
func TestADeviceOfAnEmergencyCallLeavesWithThePersonWhoCalled(t *testing.T) {
	for _, tc := range []struct {
		name     string
		ended    time.Duration // before the hand-over, 0 while the call is up
		ordinary bool
		replaced bool
	}{
		{"during the call", 0, false, true},
		{"within the hour", 59 * time.Minute, false, true},
		{"after the hour", 61 * time.Minute, false, false},
		{"an ordinary call", time.Minute, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				f := newFixture(t, db)
				x, _, ben, ids := handOverSetup(t, f)
				soft := ids["Softphone"]
				rec := journalCall("e"+tc.name, f.s.now().Add(-90*time.Minute))
				rec.Emergency = !tc.ordinary
				rec.Legs = []engine.LegRecord{{Channel: "e-1", Role: engine.RoleCaller, ExtensionID: idText(x.ID), DeviceID: idText(soft), StartedAt: rec.StartedAt}}
				if tc.ended > 0 {
					rec.EndedAt = f.s.now().Add(-tc.ended)
				}
				f.tx(func(tx *store.Tx) error {
					if _, err := tx.Exec(f.ctx, `INSERT INTO device_media (device_id, codecs, updated_at) VALUES (?, 'alaw', ?)`, soft, store.TimeValue(f.s.now())); err != nil {
						return err
					}
					return writeCall(f.ctx, tx, rec)
				})
				x.AccountID = &ben
				var effect MoveEffect
				f.tx(func(tx *store.Tx) error {
					var err error
					effect, err = f.s.UpdateExtension(f.ctx, tx, x)
					return err
				})
				_, gone := GetDevice(f.ctx, db, soft)
				if (gone != nil) != tc.replaced {
					t.Fatalf("the device that called: %v, want it to leave: %v", gone, tc.replaced)
				}
				// The phone app beside it only gets a new login
				newLogin := effect.Renewed
				if tc.replaced {
					if len(effect.Renewed) != 0 || len(effect.Added) != 1 || effect.Added[0].ID == soft {
						t.Fatalf("renewed %v, added %+v, the device that called is %d", effect.Renewed, effect.Added, soft)
					}
					newLogin = []int64{effect.Added[0].ID}
				} else if len(effect.Renewed) != 1 || effect.Renewed[0] != soft || len(effect.Added) != 0 {
					t.Fatalf("renewed %v, added %+v, the device that called is %d", effect.Renewed, effect.Added, soft)
				}
				d, err := GetDevice(f.ctx, db, newLogin[0])
				if err != nil || d.Name != "Softphone" || d.Kind != DeviceSIP || !d.Enabled || d.ExtensionID != x.ID {
					t.Errorf("the extension's device: %+v, %v", d, err)
				}
				var codecs string
				if err := db.QueryRow(f.ctx, `SELECT codecs FROM device_media WHERE device_id = ?`, d.ID).Scan(&codecs); err != nil || codecs != "alaw" {
					t.Errorf("its audio settings: %q, %v", codecs, err)
				}
			})
		})
	}
}

// Replacing a device waits for whoever saves its keys, who holds the device
// first and then the keys, and the two never wait for each other.
func TestReplacingADeviceWaitsForASaveOfItsKeys(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		x, _, ben, ids := handOverSetup(t, f)
		soft := ids["Softphone"]
		rec := journalCall("e", f.s.now().Add(-time.Minute))
		rec.Emergency = true
		rec.Legs = []engine.LegRecord{{Channel: "e-1", Role: engine.RoleCaller, ExtensionID: idText(x.ID), DeviceID: idText(soft), StartedAt: rec.StartedAt}}
		f.tx(func(tx *store.Tx) error {
			if _, err := tx.Exec(f.ctx, `INSERT INTO device_keys (device_id, position, kind, label) VALUES (?, 1, 'line', 'before')`, soft); err != nil {
				return err
			}
			return writeCall(f.ctx, tx, rec)
		})
		x.AccountID = &ben
		var effect MoveEffect
		replaced := make(chan error, 1)
		err := db.InTx(f.ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(f.ctx, `SELECT id FROM devices WHERE id = ?`+tx.Pick("", " FOR UPDATE"), soft); err != nil {
				return err
			}
			go func() {
				replaced <- db.InTx(f.ctx, func(tx *store.Tx) (err error) {
					effect, err = f.s.UpdateExtension(f.ctx, tx, x)
					return err
				})
			}()
			time.Sleep(400 * time.Millisecond)
			_, err := tx.Exec(f.ctx, `UPDATE device_keys SET label = 'saved' WHERE device_id = ?`, soft)
			return err
		})
		if other := <-replaced; err != nil || other != nil {
			t.Fatalf("the save: %v; the replacement: %v", err, other)
		}
		var label string
		if len(effect.Added) != 1 {
			t.Fatalf("added %+v", effect.Added)
		}
		if err := db.QueryRow(f.ctx, `SELECT label FROM device_keys WHERE device_id = ?`, effect.Added[0].ID).Scan(&label); err != nil || label != "saved" {
			t.Errorf("the new device's key: %q %v, want the saved one", label, err)
		}
	})
}
