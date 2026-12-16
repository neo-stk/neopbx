package calling

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Web devices get credentials that expire, are handed out again while
// they have more than half their time left, and stop working once they
// ran out (#214).
func TestWebCredentialsExpireAndAreRenewed(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
		f.s.now = func() time.Time { return now }
		applies := 0
		f.s.SetApply(func(context.Context) error { applies++; return nil })
		ben := f.account("ben", f.main)
		nobody := f.account("nobody", f.main)
		issue := func(account int64) (WebCredential, int, error) {
			audits := 0
			c, err := f.s.IssueWebCredential(f.ctx, account, Client{}, 0, func(tx *store.Tx, c WebCredential) error {
				audits++
				return nil
			})
			return c, audits, err
		}
		if _, _, err := issue(nobody); !errors.Is(err, ErrNoExtension) {
			t.Fatalf("an account without an extension: %v", err)
		}
		x := Extension{Number: "201", DepartmentID: f.main, AccountID: &ben, Name: "Ben", Enabled: true}
		var ext int64
		f.tx(func(tx *store.Tx) error { var err error; ext, err = f.s.CreateExtension(f.ctx, tx, x); return err })
		desk := f.extension("202", f.main)
		var deskDev int64
		f.tx(func(tx *store.Tx) error {
			var err error
			deskDev, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: desk, Name: "Desk", Kind: DeviceDeskPhone, Enabled: true})
			return err
		})

		// The first issue makes the web device.
		c1, audits, err := issue(ben)
		if err != nil || !c1.Issued || audits != 1 || applies != 1 || len(c1.Password) != 40 || c1.Extension != "201" ||
			!c1.ExpiresAt.Equal(now.Add(CredentialTTL)) {
			t.Fatalf("first issue %+v audits %d applies %d %v", c1, audits, applies, err)
		}
		id, _ := parseID(c1.DeviceID)
		d, err := GetDevice(f.ctx, db, id)
		if err != nil || d.Kind != DeviceWeb || d.Transport != "ws" || d.Name != WebCallerName || d.ExtensionID != ext {
			t.Fatalf("web device %+v %v", d, err)
		}
		if got, _ := f.s.RevealPassword(d); got != c1.Password {
			t.Fatal("the stored password is not the issued one")
		}
		// An hour later the same credentials, nothing applied.
		now = now.Add(time.Hour)
		c2, audits, err := issue(ben)
		if err != nil || c2.Issued || c2.Password != c1.Password || audits != 0 || applies != 1 || c2.DeviceID != c1.DeviceID {
			t.Fatalf("reuse %+v audits %d applies %d %v", c2, audits, applies, err)
		}
		// With less than half the time left, new ones.
		now = now.Add(6 * time.Hour)
		c3, audits, err := issue(ben)
		if err != nil || !c3.Issued || c3.Password == c1.Password || audits != 1 || applies != 2 || !c3.ExpiresAt.Equal(now.Add(CredentialTTL)) {
			t.Fatalf("renewal %+v audits %d applies %d %v", c3, audits, applies, err)
		}

		// The socket's check.
		if dev, err := f.s.WebDevice(f.ctx, ben, c3.DeviceID); err != nil || dev.Username != "dev-"+c3.DeviceID || !dev.ExpiresAt.Equal(c3.ExpiresAt) {
			t.Fatalf("web device %+v %v", dev, err)
		}
		for _, c := range []struct {
			account int64
			device  string
		}{{nobody, c3.DeviceID}, {ben, idText(deskDev)}, {ben, "999"}, {ben, "x"}} {
			if _, err := f.s.WebDevice(f.ctx, c.account, c.device); !errors.Is(err, ErrNotYourWebDevice) {
				t.Errorf("account %d, device %s: %v", c.account, c.device, err)
			}
		}
		f.tx(func(tx *store.Tx) error {
			d, _ := GetDevice(f.ctx, tx, id)
			d.Enabled = false
			return f.s.UpdateDevice(f.ctx, tx, d)
		})
		if _, err := f.s.WebDevice(f.ctx, ben, c3.DeviceID); !errors.Is(err, ErrWebDeviceDisabled) {
			t.Fatalf("disabled device: %v", err)
		}
		if _, _, err := issue(ben); !errors.Is(err, ErrWebDeviceDisabled) {
			t.Fatalf("issue for a disabled device: %v", err)
		}
		f.tx(func(tx *store.Tx) error {
			d, _ := GetDevice(f.ctx, tx, id)
			d.Enabled = true
			return f.s.UpdateDevice(f.ctx, tx, d)
		})

		// Once they ran out the socket refuses them, and the job replaces
		// the password with one nobody has.
		now = c3.ExpiresAt
		if _, err := f.s.WebDevice(f.ctx, ben, c3.DeviceID); !errors.Is(err, ErrCredentialExpired) {
			t.Fatalf("expired credentials: %v", err)
		}
		n, err := f.s.ExpireCredentials(f.ctx)
		if err != nil || n != 1 {
			t.Fatalf("expired %d %v", n, err)
		}
		d, _ = GetDevice(f.ctx, db, id)
		if got, _ := f.s.RevealPassword(d); got == c3.Password || d.CredentialExpiresAt != nil {
			t.Fatalf("after the job: expires %v, password kept %v", d.CredentialExpiresAt, got == c3.Password)
		}
		if n, _ := count(f.ctx, db, `SELECT COUNT(*) FROM audit_log WHERE action = 'device.credentials_expired' AND target_id = ?`, c3.DeviceID); n != 1 {
			t.Fatalf("%d audit entries for the expiry", n)
		}
		if n, err := f.s.ExpireCredentials(f.ctx); err != nil || n != 0 {
			t.Fatalf("a second run changed %d devices: %v", n, err)
		}
		// The desk phone keeps its password and has no expiry.
		desk1, _ := GetDevice(f.ctx, db, deskDev)
		if desk1.CredentialExpiresAt != nil {
			t.Fatalf("a desk phone got an expiry: %v", desk1.CredentialExpiresAt)
		}
		// The next issue starts again.
		if c, _, err := issue(ben); err != nil || !c.Issued || c.DeviceID != c3.DeviceID {
			t.Fatalf("issue after the expiry %+v %v", c, err)
		}
	})
}

// A web or app device an admin makes, or gives a new password, keeps it
// without an end: only the web caller's credentials expire (decision
// P42), and the expiry job leaves the admin's password alone.
func TestPasswordsAnAdminSetsDoNotExpire(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
		f.s.now = func() time.Time { return now }
		ben := f.account("ben", f.main)
		var x int64
		f.tx(func(tx *store.Tx) error {
			var err error
			x, err = f.s.CreateExtension(f.ctx, tx, Extension{Number: "201", DepartmentID: f.main, AccountID: &ben, Name: "Ben", Enabled: true})
			return err
		})
		var app, web int64
		f.tx(func(tx *store.Tx) error {
			var err error
			if app, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Phone app", Kind: DeviceApp, Enabled: true}); err != nil {
				return err
			}
			web, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: x, Name: "Browser", Kind: DeviceWeb, Enabled: true})
			return err
		})
		for _, id := range []int64{app, web} {
			if d, _ := GetDevice(f.ctx, db, id); d.CredentialExpiresAt != nil {
				t.Fatalf("device %d made by an admin expires %v", id, d.CredentialExpiresAt)
			}
		}
		// The web caller's credentials expire; a new password from an
		// admin takes the expiry away again.
		c, err := f.s.IssueWebCredential(f.ctx, ben, Client{}, 0, nil)
		if err != nil || c.DeviceID != idText(web) || !c.ExpiresAt.Equal(now.Add(CredentialTTL)) {
			t.Fatalf("issue %+v %v", c, err)
		}
		f.tx(func(tx *store.Tx) error { _, err := f.s.RegeneratePassword(f.ctx, tx, web); return err })
		if d, _ := GetDevice(f.ctx, db, web); d.CredentialExpiresAt != nil {
			t.Fatalf("a password an admin set expires %v", d.CredentialExpiresAt)
		}
		now = now.Add(48 * time.Hour)
		if n, err := f.s.ExpireCredentials(f.ctx); err != nil || n != 0 {
			t.Fatalf("the job replaced %d passwords an admin set: %v", n, err)
		}
		if d, _ := GetDevice(f.ctx, db, app); d.CredentialExpiresAt != nil {
			t.Fatalf("app device expires %v", d.CredentialExpiresAt)
		}
		if err := f.try(func(tx *store.Tx) error { _, err := f.s.RegeneratePassword(f.ctx, tx, 999999); return err }); !errors.Is(err, ErrDeviceNotFound) {
			t.Fatalf("a new password for a device that does not exist: %v", err)
		}
	})
}

// The first browser with a client id takes over the device the web caller
// made before clients had ids, keys and all; a new browser's device gets
// the account's favourites. Copying the favourites onto the taken-over
// device answered 500 (a key position twice) once the account had
// favourites of its own.
func TestATakenOverWebDeviceKeepsItsKeysAndANewOneGetsTheFavourites(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		ben := f.account("ben", f.main)
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "201", DepartmentID: f.main, AccountID: &ben, Name: "Ben", Enabled: true})
			return err
		})
		lea, jonas := f.extension("202", f.main), f.extension("203", f.main)
		old, err := f.s.IssueWebCredential(f.ctx, ben, Client{}, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error {
			for i, x := range []int64{lea, jonas} {
				if _, err := tx.Exec(f.ctx, `INSERT INTO device_keys (device_id, position, kind, label, extension_id, value, line) VALUES (?, ?, 'blf', '', ?, '', 1)`,
					old.DeviceID, i+1, x); err != nil {
					return err
				}
				if _, err := tx.Exec(f.ctx, `INSERT INTO account_favourites (account_id, position, extension_id, label) VALUES (?, ?, ?, '')`,
					ben, i+1, x); err != nil {
					return err
				}
			}
			return nil
		})
		keys := func(dev string) int {
			var n int
			if err := db.QueryRow(f.ctx, `SELECT COUNT(*) FROM device_keys WHERE device_id = ?`, dev).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		taken, err := f.s.IssueWebCredential(f.ctx, ben, Client{ID: "browser-0000000001", Kind: "web", Name: "Browser"}, 0, nil)
		if err != nil || taken.DeviceID != old.DeviceID {
			t.Fatalf("the first browser should take over device %s: %+v %v", old.DeviceID, taken, err)
		}
		if n := keys(taken.DeviceID); n != 2 {
			t.Errorf("the taken-over device has %d keys, want its 2", n)
		}
		fresh, err := f.s.IssueWebCredential(f.ctx, ben, Client{ID: "browser-0000000002", Kind: "web", Name: "Browser"}, 0, nil)
		if err != nil || fresh.DeviceID == old.DeviceID {
			t.Fatalf("a second browser should get a device of its own: %+v %v", fresh, err)
		}
		if n := keys(fresh.DeviceID); n != 2 {
			t.Errorf("the new device has %d keys, want the account's 2 favourites", n)
		}
	})
}
