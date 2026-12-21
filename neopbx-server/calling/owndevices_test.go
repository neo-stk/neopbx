package calling

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// personWithExtension makes an account with extension 201.
func personWithExtension(f *fixture) (account, extension int64) {
	f.t.Helper()
	account = f.account("clara", f.main)
	f.tx(func(tx *store.Tx) error {
		var err error
		extension, err = f.s.CreateExtension(f.ctx, tx, Extension{Number: "201", DepartmentID: f.main, AccountID: &account, Name: "Clara", Enabled: true})
		return err
	})
	return account, extension
}

func countDevices(f *fixture, extension int64) int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow(f.ctx, `SELECT COUNT(*) FROM devices WHERE extension_id = ?`, extension).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// Every browser of a person is a device of its own: two clients get two
// devices with their own logins, and one client gets its own device back
// (#270).
func TestEachClientIsADeviceOfItsOwn(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
		f.s.now = func() time.Time { return now }
		clara, ext := personWithExtension(f)
		office := Client{ID: "office-browser-0001", Kind: ClientWeb, Name: "Chrome on Windows"}
		laptop := Client{ID: "laptop-browser-0002", Kind: ClientWeb, Name: "Chrome on Windows"}
		app := Client{ID: "desktop-app-000003", Kind: ClientDesktop, Name: "Desktop app on clara-laptop"}
		phone := Client{ID: "phone-app-00000004", Kind: ClientMobile, Name: "Phone app on Pixel 8"}

		c1, err := f.s.IssueWebCredential(f.ctx, clara, office, 10, nil)
		if err != nil || !c1.Created || !c1.Issued || c1.DeviceName != "Chrome on Windows" || c1.ClientKind != ClientWeb {
			t.Fatalf("office %+v %v", c1, err)
		}
		c2, err := f.s.IssueWebCredential(f.ctx, clara, laptop, 10, nil)
		if err != nil || c2.DeviceID == c1.DeviceID || c2.Password == c1.Password || c2.DeviceName != "Chrome on Windows (2)" {
			t.Fatalf("laptop %+v %v", c2, err)
		}
		c3, err := f.s.IssueWebCredential(f.ctx, clara, app, 10, nil)
		if err != nil || c3.ClientKind != ClientDesktop {
			t.Fatalf("desktop app %+v %v", c3, err)
		}
		c4, err := f.s.IssueWebCredential(f.ctx, clara, phone, 10, nil)
		if err != nil {
			t.Fatal(err)
		}
		id4, _ := parseID(c4.DeviceID)
		if d, _ := GetDevice(f.ctx, db, id4); d.Kind != DeviceApp || d.Transport != "ws" {
			t.Fatalf("a phone app is an app device on ws: %+v", d)
		}
		// An admin-made app device without a client id is not accepted on /ws/sip.
		var adminApp int64
		f.tx(func(tx *store.Tx) error {
			var err error
			adminApp, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: ext, Name: "Admin app", Kind: DeviceApp, Transport: "ws", Enabled: true})
			return err
		})
		if _, err := f.s.WebDevice(f.ctx, clara, idText(adminApp)); !errors.Is(err, ErrNotYourWebDevice) {
			t.Fatalf("admin-made app device: %v", err)
		}
		// Switching a phone app device off WebSocket refuses /ws/sip and credential issue.
		f.tx(func(tx *store.Tx) error {
			d, err := GetDevice(f.ctx, tx, id4)
			if err != nil {
				return err
			}
			d.Transport = "udp"
			return f.s.UpdateDevice(f.ctx, tx, d)
		})
		if _, err := f.s.WebDevice(f.ctx, clara, c4.DeviceID); !errors.Is(err, ErrNotYourWebDevice) {
			t.Fatalf("app device on udp: %v", err)
		}
		if _, err := f.s.IssueWebCredential(f.ctx, clara, phone, 10, nil); !errors.Is(err, ErrWebDeviceDisabled) {
			t.Fatalf("issuing credentials for app device on udp: %v", err)
		}
		f.tx(func(tx *store.Tx) error {
			d, err := GetDevice(f.ctx, tx, id4)
			if err != nil {
				return err
			}
			d.Transport = "ws"
			return f.s.UpdateDevice(f.ctx, tx, d)
		})
		// The office browser again: its own device and password.
		now = now.Add(time.Hour)
		again, err := f.s.IssueWebCredential(f.ctx, clara, office, 10, nil)
		if err != nil || again.DeviceID != c1.DeviceID || again.Created || again.Issued || again.Password != c1.Password {
			t.Fatalf("office again %+v %v", again, err)
		}
		if n := countDevices(f, ext); n != 5 {
			t.Fatalf("%d devices, want 5", n)
		}
		// Both browsers pass the socket's check, the phone app too.
		for _, id := range []string{c1.DeviceID, c2.DeviceID, c4.DeviceID} {
			if _, err := f.s.WebDevice(f.ctx, clara, id); err != nil {
				t.Fatalf("device %s: %v", id, err)
			}
		}
		// ExpireCredentials expires app devices alongside web devices.
		now = c4.ExpiresAt
		if expired, err := f.s.ExpireCredentials(f.ctx); err != nil || expired != 4 {
			t.Fatalf("expired %d, want 4: %v", expired, err)
		}
		if _, err := f.s.WebDevice(f.ctx, clara, c4.DeviceID); !errors.Is(err, ErrCredentialExpired) {
			t.Fatalf("expired app device: %v", err)
		}
		id1, _ := parseID(c1.DeviceID)
		d1, _ := GetDevice(f.ctx, db, id1)
		if d1.LastSeenAt == nil || !d1.LastSeenAt.Equal(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)) || d1.ClientKind != ClientWeb || !d1.IsOwn() {
			t.Fatalf("office device %+v", d1)
		}
	})
}

// The limit holds for devices clients made; a client that has a device
// keeps it at the limit, and removing one makes room.
func TestTheDeviceLimit(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		clara, ext := personWithExtension(f)
		// A desk phone an admin made does not count.
		f.tx(func(tx *store.Tx) error {
			_, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: ext, Name: "Desk phone", Kind: DeviceDeskPhone, Enabled: true})
			return err
		})
		a := Client{ID: "browser-a-0000000", Kind: ClientWeb, Name: "A"}
		b := Client{ID: "browser-b-0000000", Kind: ClientWeb, Name: "B"}
		c := Client{ID: "browser-c-0000000", Kind: ClientWeb, Name: "C"}
		ca, err := f.s.IssueWebCredential(f.ctx, clara, a, 2, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.IssueWebCredential(f.ctx, clara, b, 2, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.IssueWebCredential(f.ctx, clara, c, 2, nil); !errors.Is(err, ErrDeviceLimit) {
			t.Fatalf("a third client at a limit of two: %v", err)
		}
		if _, err := f.s.IssueWebCredential(f.ctx, clara, a, 2, nil); err != nil {
			t.Fatalf("a client that has its device at the limit: %v", err)
		}
		id, _ := parseID(ca.DeviceID)
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.DeleteOwnDevice(f.ctx, tx, signinproof.ForTest(), clara, id)
			return err
		})
		if _, err := f.s.IssueWebCredential(f.ctx, clara, c, 2, nil); err != nil {
			t.Fatalf("after removing one: %v", err)
		}
	})
}

// Two requests of the same person at once make one device and hand out
// one password that works (#328). On PostgreSQL the transactions run
// side by side; without the lock both found no device.
func TestTwoCredentialRequestsAtOnceMakeOneDevice(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		clara, ext := personWithExtension(f)
		for _, client := range []Client{{}, {ID: "same-browser-00001", Kind: ClientWeb, Name: "Firefox on Linux"}} {
			const n = 8
			var wg sync.WaitGroup
			creds := make([]WebCredential, n)
			errs := make([]error, n)
			for i := 0; i < n; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					creds[i], errs[i] = f.s.IssueWebCredential(context.Background(), clara, client, 10, nil)
				}(i)
			}
			wg.Wait()
			for i, err := range errs {
				if err != nil {
					t.Fatalf("client %q request %d: %v", client.ID, i, err)
				}
			}
			for _, c := range creds[1:] {
				if c.DeviceID != creds[0].DeviceID || c.Password != creds[0].Password {
					t.Fatalf("client %q: requests at once got different devices or passwords: %+v and %+v", client.ID, creds[0], c)
				}
			}
			id, _ := parseID(creds[0].DeviceID)
			d, _ := GetDevice(f.ctx, db, id)
			if got, _ := f.s.RevealPassword(d); got != creds[0].Password {
				t.Fatalf("client %q: the stored password is not the one handed out", client.ID)
			}
		}
		// The client took over the device the requests without an id made.
		if n := countDevices(f, ext); n != 1 {
			t.Fatalf("%d devices, want one", n)
		}
	})
}

// The web device the web caller made before clients had ids becomes the
// first client's; later clients get their own.
func TestTheOldWebDeviceGoesToTheFirstClient(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		clara, ext := personWithExtension(f)
		old, err := f.s.IssueWebCredential(f.ctx, clara, Client{}, 10, nil)
		if err != nil || old.DeviceName != WebCallerName {
			t.Fatalf("old %+v %v", old, err)
		}
		first, err := f.s.IssueWebCredential(f.ctx, clara, Client{ID: "first-browser-0001", Kind: ClientWeb, Name: "Safari on macOS"}, 10, nil)
		if err != nil || first.DeviceID != old.DeviceID || !first.Issued || first.Password == old.Password || first.DeviceName != "Safari on macOS" {
			t.Fatalf("first client %+v %v", first, err)
		}
		second, err := f.s.IssueWebCredential(f.ctx, clara, Client{ID: "second-browser-001", Kind: ClientWeb, Name: "Edge on Windows"}, 10, nil)
		if err != nil || second.DeviceID == old.DeviceID {
			t.Fatalf("second client %+v %v", second, err)
		}
		if n := countDevices(f, ext); n != 2 {
			t.Fatalf("%d devices", n)
		}
	})
}

// A person renames and removes the devices their clients made, and only
// those: a desk phone stays the admin's, another person's device is not
// found.
func TestOwnDevicesAreTheirClients(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		clara, ext := personWithExtension(f)
		ben := f.account("ben", f.main)
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.CreateExtension(f.ctx, tx, Extension{Number: "202", DepartmentID: f.main, AccountID: &ben, Name: "Ben", Enabled: true})
			return err
		})
		var desk int64
		f.tx(func(tx *store.Tx) error {
			var err error
			desk, _, err = f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: ext, Name: "Desk phone", Kind: DeviceDeskPhone, Enabled: true})
			return err
		})
		if ValidClientID("app_0123456789abcdef0123456789abcdef") {
			t.Fatal("ValidClientID accepted reserved app_ prefix")
		}
		if _, err := f.s.IssueWebCredential(f.ctx, clara, Client{ID: "app_0123456789abcdef0123456789abcdef", Kind: ClientWeb, Name: "Spoof"}, 10, nil); !errors.Is(err, ErrNotYourWebDevice) {
			t.Fatalf("IssueWebCredential with app_ client_id: %v", err)
		}
		c, err := f.s.IssueWebCredential(f.ctx, clara, Client{ID: "browser-000000001", Kind: ClientWeb, Name: "Chrome on Linux"}, 10, nil)
		if err != nil {
			t.Fatal(err)
		}
		web, _ := parseID(c.DeviceID)
		list, x, found, err := OwnDevices(f.ctx, db, clara)
		if err != nil || !found || x.ID != ext || len(list) != 2 || list[0].IsOwn() || !list[1].IsOwn() {
			t.Fatalf("list %+v %v", list, err)
		}
		var renamed Device
		f.tx(func(tx *store.Tx) error {
			var err error
			renamed, err = f.s.RenameOwnDevice(f.ctx, tx, clara, web, "Office PC")
			return err
		})
		if renamed.Name != "Office PC" {
			t.Fatalf("renamed %+v", renamed)
		}
		err = f.try(func(tx *store.Tx) error { _, err := f.s.RenameOwnDevice(f.ctx, tx, clara, desk, "Mine"); return err })
		if !errors.Is(err, ErrDeviceNotOwn) {
			t.Fatalf("renaming the desk phone: %v", err)
		}
		err = f.try(func(tx *store.Tx) error { _, err := f.s.RenameOwnDevice(f.ctx, tx, clara, web, "bad<name"); return err })
		if !errors.Is(err, ErrNameInvalid) {
			t.Fatalf("a name with <: %v", err)
		}
		err = f.try(func(tx *store.Tx) error {
			_, err := f.s.DeleteOwnDevice(f.ctx, tx, signinproof.ForTest(), ben, web)
			return err
		})
		if !errors.Is(err, ErrDeviceNotFound) {
			t.Fatalf("another person removing it: %v", err)
		}
		err = f.try(func(tx *store.Tx) error {
			_, err := f.s.DeleteOwnDevice(f.ctx, tx, signinproof.ForTest(), clara, desk)
			return err
		})
		if !errors.Is(err, ErrDeviceNotOwn) {
			t.Fatalf("removing the desk phone: %v", err)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := f.s.DeleteOwnDevice(f.ctx, tx, signinproof.ForTest(), clara, web)
			return err
		})
		if _, err := GetDevice(f.ctx, db, web); !errors.Is(err, ErrDeviceNotFound) {
			t.Fatalf("removed device: %v", err)
		}
	})
}

func TestCleanName(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"clara-laptop", "clara-laptop"},
		{"  two   spaces ", "two spaces"},
		{"a<b>\"c\";d\\e", "a b c d e"},
		{"line\nbreak\x7f", "line break"},
		{"0123456789 0123456789", "0123456789 01"},
		{"\xff", ""},
	} {
		if got := CleanName(c.in, 13); got != c.want {
			t.Errorf("CleanName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A client not seen for the unseen span stops counting towards the limit,
// and the hourly job removes its device with an audit entry; a desk phone
// and a client seen within the span stay (#700, decision P125).
func TestUnseenClientDevicesStopCountingAndGo(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
		f.s.now = func() time.Time { return now }
		f.s.SetUnseenAfter(func() time.Duration { return 30 * 24 * time.Hour })
		clara, ext := personWithExtension(f)
		f.tx(func(tx *store.Tx) error {
			_, _, err := f.s.CreateDevice(f.ctx, tx, Device{ExtensionID: ext, Name: "Desk phone", Kind: DeviceDeskPhone, Enabled: true})
			return err
		})
		a := Client{ID: "browser-a-0000000", Kind: ClientWeb, Name: "A"}
		b := Client{ID: "browser-b-0000000", Kind: ClientWeb, Name: "B"}
		c := Client{ID: "browser-c-0000000", Kind: ClientWeb, Name: "C"}
		ca, err := f.s.IssueWebCredential(f.ctx, clara, a, 2, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.IssueWebCredential(f.ctx, clara, b, 2, nil); err != nil {
			t.Fatal(err)
		}
		now = now.Add(10 * 24 * time.Hour)
		if _, err := f.s.IssueWebCredential(f.ctx, clara, b, 2, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.IssueWebCredential(f.ctx, clara, c, 2, nil); !errors.Is(err, ErrDeviceLimit) {
			t.Fatalf("a third client while both are seen: %v", err)
		}
		if removed, err := f.s.RemoveUnseenDevices(f.ctx); err != nil || len(removed) != 0 {
			t.Fatalf("removed %v while all are seen: %v", removed, err)
		}
		// A was last seen 31 days ago, B 21 days ago.
		now = now.Add(21 * 24 * time.Hour)
		if _, err := f.s.IssueWebCredential(f.ctx, clara, c, 2, nil); err != nil {
			t.Fatalf("a third client after A went unseen: %v", err)
		}
		removed, err := f.s.RemoveUnseenDevices(f.ctx)
		if err != nil || len(removed) != 1 || idText(removed[0].ID) != ca.DeviceID {
			t.Fatalf("removed %v, want only A's device %s: %v", removed, ca.DeviceID, err)
		}
		if n := countDevices(f, ext); n != 3 {
			t.Fatalf("%d devices left, want the desk phone, B and C", n)
		}
		if n, _ := count(f.ctx, db, `SELECT COUNT(*) FROM audit_log WHERE action = 'device.removed_unseen' AND target_id = ?`, ca.DeviceID); n != 1 {
			t.Fatalf("%d audit entries for the removed device", n)
		}
	})
}
