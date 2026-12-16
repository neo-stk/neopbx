package dbstore

import (
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// TestHandsetsAreStoredAndADeviceIsOnOnePhoneOrHandset: a DECT base keeps
// its handsets with their devices' names, a device on a handset cannot
// be another phone's or another handset's, a deleted device takes its
// handset with it, and the list reads the handsets too.
func TestHandsetsAreStoredAndADeviceIsOnOnePhoneOrHandset(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		base, _ := f.device("201", f.main, "")
		h2, _ := f.device("202", f.main, "")
		h3, _ := f.device("203", f.main, "")
		now := time.Now().UTC().Truncate(time.Millisecond)
		p, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "00005e005302", Model: "grandstream-dp752", DeviceID: base,
			Handsets:  []prov.Handset{{Slot: 3, DeviceID: h3}, {Slot: 2, DeviceID: h2}},
			CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Handsets) != 2 || p.Handsets[0].Slot != 2 || p.Handsets[0].DeviceID != h2 || p.Handsets[0].ExtensionNumber != "202" ||
			p.Handsets[0].DepartmentID != f.main || p.Handsets[0].DeviceName != "Desk" || p.Handsets[1].Slot != 3 {
			t.Fatalf("handsets read back: %+v", p.Handsets)
		}
		if _, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "000413000009", Model: "snom-d385", DeviceID: h2, CreatedAt: now, UpdatedAt: now}); !errors.Is(err, prov.ErrDeviceTaken) {
			t.Errorf("a phone on a handset's device: %v", err)
		}
		other, _ := f.device("204", f.main, "")
		if _, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "00005e005303", Model: "grandstream-dp750", DeviceID: other,
			Handsets: []prov.Handset{{Slot: 2, DeviceID: h3}}, CreatedAt: now, UpdatedAt: now}); !errors.Is(err, prov.ErrDeviceTaken) {
			t.Errorf("another base's handset on a handset's device: %v", err)
		}
		mine := p
		mine.Handsets = []prov.Handset{{Slot: 2, DeviceID: base}}
		if err := f.s.UpdatePhone(f.ctx, mine); !errors.Is(err, prov.ErrDeviceTaken) {
			t.Errorf("the base's device on its own handset: %v", err)
		}
		gone := p
		gone.Handsets = []prov.Handset{{Slot: 2, DeviceID: "999999"}}
		if err := f.s.UpdatePhone(f.ctx, gone); !errors.Is(err, prov.ErrNotFound) {
			t.Errorf("a handset on a device that does not exist: %v", err)
		}
		// A refused update changed nothing
		if got, _ := f.s.Phone(f.ctx, p.ID); len(got.Handsets) != 2 {
			t.Fatalf("a refused update changed the handsets: %+v", got.Handsets)
		}
		n, _ := strconv.ParseInt(h3, 10, 64)
		f.tx(func(tx *store.Tx) error { return f.calls.DeleteDevice(f.ctx, tx, signinproof.ForTest(), n) })
		got, err := f.s.Phone(f.ctx, p.ID)
		if err != nil || len(got.Handsets) != 1 || got.Handsets[0].DeviceID != h2 {
			t.Fatalf("after its device was deleted: %v %+v", err, got.Handsets)
		}
		list, _, err := f.s.Phones(f.ctx, prov.PhoneFilter{AllDepartments: true}, 10, 0)
		if err != nil || len(list) != 1 || len(list[0].Handsets) != 1 {
			t.Fatalf("the list: %v %+v", err, list)
		}
		got.Handsets = nil
		if err := f.s.UpdatePhone(f.ctx, got); err != nil {
			t.Fatal(err)
		}
		if got, _ := f.s.Phone(f.ctx, p.ID); len(got.Handsets) != 0 {
			t.Fatalf("handsets after they were all removed: %+v", got.Handsets)
		}
	})
}

// TestAWriteOnAnOlderCopyOfAPhoneIsRefused (#1119): UpdatePhone refuses a
// copy whose Version is not the stored updated_at, so a change made on a
// copy read before a handset's removal cannot write the handset back, and
// every write moves updated_at, also within one clock tick.
func TestAWriteOnAnOlderCopyOfAPhoneIsRefused(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		base, _ := f.device("201", f.main, "")
		h2, _ := f.device("202", f.main, "")
		now := time.Now().UTC().Truncate(time.Millisecond)
		p, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "00005e005302", Model: "grandstream-dp752", DeviceID: base,
			Handsets: []prov.Handset{{Slot: 2, DeviceID: h2}}, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		first, _ := f.s.Phone(f.ctx, p.ID)
		second, _ := f.s.Phone(f.ctx, p.ID)
		// The first copy removes the handset, with the same updated_at as
		// before: the write still moves it
		first.Handsets = nil
		if err := f.s.UpdatePhone(f.ctx, first); err != nil {
			t.Fatal(err)
		}
		second.TokenGeneration++
		second.UpdatedAt = now.Add(time.Second)
		if err := f.s.UpdatePhone(f.ctx, second); !errors.Is(err, prov.ErrPhoneChanged) {
			t.Fatalf("a write on the copy read before the removal: %v", err)
		}
		got, _ := f.s.Phone(f.ctx, p.ID)
		if len(got.Handsets) != 0 || got.TokenGeneration != p.TokenGeneration || !got.UpdatedAt.After(now) {
			t.Fatalf("after the refused write: %+v", got)
		}
		// The current copy goes through, and a copy without a Version too
		got.TokenGeneration++
		if err := f.s.UpdatePhone(f.ctx, got); err != nil {
			t.Fatalf("the current copy: %v", err)
		}
		got.Version = time.Time{}
		if err := f.s.UpdatePhone(f.ctx, got); err != nil {
			t.Fatalf("a copy without a Version: %v", err)
		}
	})
}

// TestAWriteWithinAMillisecondStillMovesThePhone (#1119): updated_at is
// stored in milliseconds, so a write less than one after the stored time
// must still move it, or a copy read before that write passes the check
// and brings a removed handset back.
func TestAWriteWithinAMillisecondStillMovesThePhone(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		base, _ := f.device("201", f.main, "")
		h2, _ := f.device("202", f.main, "")
		now := time.Now().UTC().Truncate(time.Millisecond)
		p, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "00005e005302", Model: "grandstream-dp752", DeviceID: base,
			Handsets: []prov.Handset{{Slot: 2, DeviceID: h2}}, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		edit, _ := f.s.Phone(f.ctx, p.ID)
		removal, _ := f.s.Phone(f.ctx, p.ID)
		removal.Handsets = nil
		removal.UpdatedAt = now.Add(400 * time.Microsecond)
		if err := f.s.UpdatePhone(f.ctx, removal); err != nil {
			t.Fatal(err)
		}
		edit.TokenGeneration++
		edit.UpdatedAt = now.Add(800 * time.Microsecond)
		if err := f.s.UpdatePhone(f.ctx, edit); !errors.Is(err, prov.ErrPhoneChanged) {
			t.Fatalf("a write on the copy read before the removal: %v", err)
		}
		if got, _ := f.s.Phone(f.ctx, p.ID); len(got.Handsets) != 0 {
			t.Fatalf("the removed handset is back: %+v", got.Handsets)
		}
	})
}

// TestAHandsetLeavesItsBaseWithItsExtension (#1118): an extension that
// moves to another department takes its devices along, so a handset on
// one of them leaves a base of the department it left, and a base on one
// of them leaves the handsets that stay. The device is free in its new
// department at once; handsets of the same department stay.
func TestAHandsetLeavesItsBaseWithItsExtension(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		base, _ := f.device("201", f.main, "")
		h2, _ := f.device("202", f.main, "")
		h3, _ := f.device("203", f.main, "")
		now := time.Now().UTC().Truncate(time.Millisecond)
		p, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "00005e005302", Model: "grandstream-dp752", DeviceID: base,
			Handsets: []prov.Handset{{Slot: 2, DeviceID: h2}, {Slot: 3, DeviceID: h3}}, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		// sealed reads a device's stored SIP password, to see it change
		sealed := func(device string) string {
			t.Helper()
			var v string
			if err := db.QueryRow(f.ctx, `SELECT sip_password FROM devices WHERE id = ?`, device).Scan(&v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		// move moves a device's extension and says whose SIP login it ended,
		// keeping the bases it changed in bases
		var bases []calling.MovedPhone
		move := func(device string, dept int64, number string) (ended []int64) {
			t.Helper()
			f.tx(func(tx *store.Tx) error {
				var ext int64
				if err := tx.QueryRow(f.ctx, `SELECT extension_id FROM devices WHERE id = ?`, device).Scan(&ext); err != nil {
					return err
				}
				x, err := calling.GetExtension(f.ctx, tx, ext)
				if err != nil {
					return err
				}
				x.DepartmentID, x.Number = dept, number
				moved, err := f.calls.UpdateExtension(f.ctx, tx, x)
				ended, bases = moved.Devices, moved.Phones
				return err
			})
			return ended
		}
		ids := func(devices ...string) (out []int64) {
			for _, d := range devices {
				id, _ := strconv.ParseInt(d, 10, 64)
				out = append(out, id)
			}
			return out
		}
		// Handset 2's extension moves to Sales: handset 2 leaves the base,
		// and its device gets a new SIP password, since the base holds the
		// old one (#1246)
		was2, was3, wasBase := sealed(h2), sealed(h3), sealed(base)
		if ended := move(h2, f.sales, "302"); !slices.Equal(ended, ids(h2)) {
			t.Errorf("the move ended the logins of %v, want handset 2's device %s", ended, h2)
		}
		// The base is told to fetch again, which drops the account (#1382)
		if len(bases) != 1 || bases[0].ID != p.ID || bases[0].DeviceID != base || bases[0].Version.IsZero() {
			t.Error("the move must name the affected base and its current assignment")
		}
		if sealed(h2) == was2 || sealed(h3) != was3 || sealed(base) != wasBase {
			t.Errorf("after handset 2's move: its password changed %v, handset 3's %v, the base's %v",
				sealed(h2) != was2, sealed(h3) != was3, sealed(base) != wasBase)
		}
		got, _ := f.s.Phone(f.ctx, p.ID)
		if len(got.Handsets) != 1 || got.Handsets[0].Slot != 3 || !got.UpdatedAt.After(p.UpdatedAt) {
			t.Fatalf("after handset 2's extension moved: %+v", got.Handsets)
		}
		// Its device is free in Sales: a Sales phone takes it
		if _, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "000413000009", Model: "snom-d385", DeviceID: h2, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatalf("the moved device on a Sales phone: %v", err)
		}
		// The base's own extension moves to Sales: handset 3 stays behind,
		// and its device, which the base still holds, gets a new password.
		// The base keeps its own login: it moved with it
		wasBase = sealed(base)
		if ended := move(base, f.sales, "301"); !slices.Equal(ended, ids(h3)) || sealed(h3) == was3 || sealed(base) != wasBase {
			t.Errorf("the base's move ended the logins of %v, want handset 3's device %s", ended, h3)
		}
		if got, _ := f.s.Phone(f.ctx, p.ID); len(got.Handsets) != 0 {
			t.Fatalf("after the base's extension moved: %+v", got.Handsets)
		}
		// A move inside one department keeps the handsets
		other, _ := f.device("304", f.sales, "")
		h5, _ := f.device("305", f.sales, "")
		q, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "00005e005303", Model: "grandstream-dp750", DeviceID: other,
			Handsets: []prov.Handset{{Slot: 2, DeviceID: h5}}, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		was5 := sealed(h5)
		if ended := move(h5, f.sales, "306"); len(ended) != 0 || len(bases) != 0 || sealed(h5) != was5 {
			t.Errorf("a number change inside Sales ended the logins of %v", ended)
		}
		if got, _ := f.s.Phone(f.ctx, q.ID); len(got.Handsets) != 1 {
			t.Fatalf("a number change inside Sales took the handset off: %+v", got.Handsets)
		}
	})
}

// TestTheMigrationDropsHandsetsLeftInAnotherDepartment: migration 0056
// drops handset rows a move left behind before #1118 and keeps the rest.
func TestTheMigrationDropsHandsetsLeftInAnotherDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		base, _ := f.device("201", f.main, "")
		h2, _ := f.device("202", f.main, "")
		h3, _ := f.device("203", f.main, "")
		now := time.Now().UTC().Truncate(time.Millisecond)
		p, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "00005e005302", Model: "grandstream-dp752", DeviceID: base,
			Handsets: []prov.Handset{{Slot: 2, DeviceID: h2}, {Slot: 3, DeviceID: h3}}, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		// Handset 3's extension in Sales, as an old move left it
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE extensions SET department_id = ? WHERE id = (SELECT extension_id FROM devices WHERE id = ?)`, f.sales, h3)
			return err
		})
		f.tx(func(tx *store.Tx) error {
			all, err := store.Migrations(tx.Dialect())
			if err != nil {
				return err
			}
			i := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 56 })
			if i < 0 || all[i].Name != "handsets_in_their_department" {
				return fmt.Errorf("migration 0056 is missing")
			}
			_, err = tx.Exec(f.ctx, all[i].SQL)
			return err
		})
		got, _ := f.s.Phone(f.ctx, p.ID)
		if len(got.Handsets) != 1 || got.Handsets[0].Slot != 2 {
			t.Fatalf("after the migration: %+v", got.Handsets)
		}
	})
}
