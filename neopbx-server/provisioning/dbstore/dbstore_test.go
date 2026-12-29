package dbstore

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

const testSecret = "test-only-server-secret-of-some-length"

type fixture struct {
	t     *testing.T
	ctx   context.Context
	db    *store.DB
	calls *calling.Store
	s     *Store
	main  int64
	sales int64
}

func newFixture(t *testing.T, db *store.DB) *fixture {
	t.Helper()
	ctx := context.Background()
	calls, err := calling.New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(db, calls, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, ctx: ctx, db: db, calls: calls, s: s}
	if f.main, err = access.DefaultDepartment(ctx, db); err != nil {
		t.Fatal(err)
	}
	f.tx(func(tx *store.Tx) error {
		f.sales, err = access.CreateDepartment(ctx, tx, access.Department{Name: "Sales", NumberRangeStart: "300", NumberRangeEnd: "399"})
		return err
	})
	return f
}

func (f *fixture) tx(fn func(tx *store.Tx) error) {
	f.t.Helper()
	if err := f.db.InTx(f.ctx, fn); err != nil {
		f.t.Fatal(err)
	}
}

// device makes an extension with a desk phone device and returns the
// device's id and its SIP password.
func (f *fixture) device(number string, dept int64, language string) (string, string) {
	f.t.Helper()
	var id int64
	var password string
	f.tx(func(tx *store.Tx) error {
		var account any
		if language != "" {
			now := store.TimeValue(time.Now())
			a, err := tx.Insert(f.ctx, `INSERT INTO accounts (username, language, created_at, updated_at) VALUES (?, ?, ?, ?)`,
				"user"+number, language, now, now)
			if err != nil {
				return err
			}
			account = a
		}
		ext, err := f.calls.CreateExtension(f.ctx, tx, calling.Extension{Number: number, DepartmentID: dept, Name: "Mia Lorenz " + number, Enabled: true})
		if err != nil {
			return err
		}
		if account != nil {
			if _, err := tx.Exec(f.ctx, `UPDATE extensions SET account_id = ? WHERE id = ?`, account, ext); err != nil {
				return err
			}
		}
		id, password, err = f.calls.CreateDevice(f.ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true})
		return err
	})
	return strconv.FormatInt(id, 10), password
}

func (f *fixture) phone(mac, device string) prov.Phone {
	f.t.Helper()
	now := time.Now().UTC().Truncate(time.Millisecond)
	p, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: mac, Model: "snom-d385", DeviceID: device, AdminPassword: "admin-" + mac,
		CreatedAt: now, UpdatedAt: now, WindowUntil: now.Add(time.Hour)})
	if err != nil {
		f.t.Fatalf("create phone %s: %v", mac, err)
	}
	return p
}

func TestPhonesAreStoredWithTheirDepartmentAndSealedAdminPassword(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dev, _ := f.device("201", f.main, "")
		now := time.Now().UTC().Truncate(time.Millisecond)
		in := prov.Phone{MAC: "000413a1b2c3", Model: "snom-d385", DeviceID: dev, AdminPassword: "phone-admin-password",
			Keys:     []prov.Key{{Index: 1, Kind: prov.KeyBLF, Value: "202", Label: "Jonas"}},
			Settings: prov.PhoneSettings{Language: "de", TimeZone: "Europe/Berlin"}, TokenGeneration: 3,
			WindowUntil: now.Add(time.Hour), WindowAddress: "192.0.2.10", Redirect: prov.RedirectYealinkRPS,
			CreatedAt: now, UpdatedAt: now}
		p, err := f.s.CreatePhone(f.ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		got, err := f.s.Phone(f.ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.MAC != in.MAC || got.DeviceID != dev || got.DepartmentID != f.main || got.AdminPassword != in.AdminPassword ||
			got.TokenGeneration != 3 || !got.WindowUntil.Equal(in.WindowUntil) || got.WindowAddress != "192.0.2.10" ||
			got.Redirect != prov.RedirectYealinkRPS || len(got.Keys) != 1 || got.Keys[0].Value != "202" ||
			got.Settings.Language != "de" || got.LastFetch != nil || !got.CreatedAt.Equal(now) ||
			got.DeviceName != "Desk" || got.ExtensionNumber != "201" || got.ExtensionName != "Mia Lorenz 201" {
			t.Fatalf("phone read back: %+v", got)
		}
		var sealed string
		if err := db.QueryRow(f.ctx, `SELECT admin_password FROM phones WHERE id = ?`, p.ID).Scan(&sealed); err != nil {
			t.Fatal(err)
		}
		if sealed == "" || strings.Contains(sealed, in.AdminPassword) {
			t.Fatalf("the admin password is not sealed in the table: %q", sealed)
		}
		byMAC, err := f.s.PhoneByMAC(f.ctx, in.MAC)
		if err != nil || byMAC.ID != p.ID {
			t.Fatalf("by MAC: %v %+v", err, byMAC)
		}
		if _, err := f.s.Phone(f.ctx, "999"); !errors.Is(err, prov.ErrNotFound) {
			t.Fatalf("unknown phone: %v", err)
		}
		if _, err := f.s.Phone(f.ctx, "01"); !errors.Is(err, prov.ErrNotFound) {
			t.Fatalf("an id that is not canonical: %v", err)
		}
	})
}

func TestPhoneMACAndDeviceAreUniqueAndTheDeviceMustExist(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dev1, _ := f.device("201", f.main, "")
		dev2, _ := f.device("202", f.main, "")
		a := f.phone("000413000001", dev1)
		now := time.Now()
		if _, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "000413000001", Model: "snom-d385", CreatedAt: now, UpdatedAt: now}); !errors.Is(err, prov.ErrMACTaken) {
			t.Fatalf("same MAC: %v", err)
		}
		if _, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "000413000002", Model: "snom-d385", DeviceID: dev1, CreatedAt: now, UpdatedAt: now}); !errors.Is(err, prov.ErrDeviceTaken) {
			t.Fatalf("same device: %v", err)
		}
		if _, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "000413000002", Model: "snom-d385", DeviceID: "9999", CreatedAt: now, UpdatedAt: now}); !errors.Is(err, prov.ErrNotFound) {
			t.Fatalf("missing device: %v", err)
		}
		b := f.phone("000413000002", dev2)
		b.DeviceID = dev1
		if err := f.s.UpdatePhone(f.ctx, b); !errors.Is(err, prov.ErrDeviceTaken) {
			t.Fatalf("update to a taken device: %v", err)
		}
		b.DeviceID, b.MAC = dev2, a.MAC
		if err := f.s.UpdatePhone(f.ctx, b); !errors.Is(err, prov.ErrMACTaken) {
			t.Fatalf("update to a taken MAC: %v", err)
		}
		b.ID = "999"
		if err := f.s.UpdatePhone(f.ctx, b); !errors.Is(err, prov.ErrPhoneChanged) {
			t.Fatalf("a versioned copy that disappeared: %v", err)
		}
		b.Version = time.Time{}
		if err := f.s.UpdatePhone(f.ctx, b); !errors.Is(err, prov.ErrNotFound) {
			t.Fatalf("update of a missing phone: %v", err)
		}
		// A deleted device leaves the phone without a device and department
		f.tx(func(tx *store.Tx) error {
			n, _ := strconv.ParseInt(dev1, 10, 64)
			return f.calls.DeleteDevice(f.ctx, tx, signinproof.ForTest(), n)
		})
		got, err := f.s.Phone(f.ctx, a.ID)
		if err != nil || got.DeviceID != "" || got.DepartmentID != 0 {
			t.Fatalf("after the device's delete: %v %+v", err, got)
		}
		if err := f.s.DeletePhone(f.ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		if err := f.s.DeletePhone(f.ctx, a.ID); !errors.Is(err, prov.ErrNotFound) {
			t.Fatalf("second delete: %v", err)
		}
	})
}

func TestPhoneListFiltersByDepartmentVendorAndMAC(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		mainDev, _ := f.device("201", f.main, "")
		salesDev, _ := f.device("301", f.sales, "")
		f.phone("000413000001", mainDev)
		f.phone("000413000002", salesDev)
		now := time.Now()
		if _, err := f.s.CreatePhone(f.ctx, prov.Phone{MAC: "805ec0000003", Model: "yealink-t54w", CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		macs := func(filter prov.PhoneFilter, limit, offset int) (string, int) {
			t.Helper()
			items, total, err := f.s.Phones(f.ctx, filter, limit, offset)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, p := range items {
				out = append(out, p.MAC[10:])
			}
			return strings.Join(out, ","), total
		}
		for _, c := range []struct {
			name   string
			filter prov.PhoneFilter
			want   string
			total  int
		}{
			{"system role", prov.PhoneFilter{AllDepartments: true}, "01,02,03", 3},
			{"every department, no phones without a device", prov.PhoneFilter{}, "01,02", 2},
			{"sales only", prov.PhoneFilter{Departments: []int64{f.sales}}, "02", 1},
			{"no department", prov.PhoneFilter{Departments: []int64{}}, "", 0},
			{"vendor", prov.PhoneFilter{AllDepartments: true, Vendor: "yealink"}, "03", 1},
			{"model", prov.PhoneFilter{AllDepartments: true, Model: "snom-d385"}, "01,02", 2},
			{"search", prov.PhoneFilter{AllDepartments: true, Search: "0002"}, "02", 1},
			{"search with a LIKE character", prov.PhoneFilter{AllDepartments: true, Search: "%"}, "", 0},
		} {
			if got, total := macs(c.filter, 50, 0); got != c.want || total != c.total {
				t.Errorf("%s: %q of %d, want %q of %d", c.name, got, total, c.want, c.total)
			}
		}
		if got, total := macs(prov.PhoneFilter{AllDepartments: true}, 1, 1); got != "02" || total != 3 {
			t.Errorf("second page: %q of %d", got, total)
		}
	})
}

func TestRecordPhoneFetchKeepsEightAddressesAndChangesNothingElse(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dev, _ := f.device("201", f.main, "")
		p := f.phone("000413000001", dev)
		// An admin rotates the URL while a fetch is answered: the fetch
		// must not put generation 0 back
		p.TokenGeneration = 5
		if err := f.s.UpdatePhone(f.ctx, p); err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 12, 5, 10, 0, 0, 123e6, time.UTC)
		for i := 1; i <= 10; i++ {
			if err := f.s.RecordPhoneFetch(f.ctx, p.ID, prov.LastFetch{At: at, Address: "192.0.2.1", UserAgent: "ua", Firmware: "10.1"},
				"192.0.2."+strconv.Itoa(i)); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.s.RecordPhoneFetch(f.ctx, p.ID, prov.LastFetch{At: at, Address: "192.0.2.10", IPUIs: []string{"02A1B2C3D4", "02A1B2C3D5"}}, "192.0.2.10"); err != nil {
			t.Fatal(err)
		}
		got, err := f.s.Phone(f.ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got.KnownAddresses, ",") != "192.0.2.3,192.0.2.4,192.0.2.5,192.0.2.6,192.0.2.7,192.0.2.8,192.0.2.9,192.0.2.10" {
			t.Fatalf("known addresses: %v", got.KnownAddresses)
		}
		if got.TokenGeneration != 5 || got.LastFetch == nil || !got.LastFetch.At.Equal(at) || got.LastFetch.Address != "192.0.2.10" || !slices.Equal(got.LastFetch.IPUIs, []string{"02A1B2C3D4", "02A1B2C3D5"}) {
			t.Fatalf("after the fetches: %+v %+v", got, got.LastFetch)
		}
		if err := f.s.RecordPhoneFetch(f.ctx, "999", prov.LastFetch{At: at}, ""); !errors.Is(err, prov.ErrNotFound) {
			t.Fatalf("unknown phone: %v", err)
		}
	})
}

// The mark of what a phone took is the fetch's that took it: a request
// answered beside it, which read the phone before, leaves the mark alone.
func TestRecordPhoneFetchKeepsTheMarkOfTheFetchThatTookIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dev, _ := f.device("201", f.main, "")
		p := f.phone("000413000001", dev)
		record := func(config string, settles bool, want string) {
			t.Helper()
			if err := f.s.RecordPhoneFetch(f.ctx, p.ID, prov.LastFetch{At: time.Now(), Address: "192.0.2.1", Config: config, Settles: settles}, ""); err != nil {
				t.Fatal(err)
			}
			got, err := f.s.Phone(f.ctx, p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.LastFetch.Config != want {
				t.Errorf("after %q (%t): %q, want %q", config, settles, got.LastFetch.Config, want)
			}
		}
		record("", false, "")
		record("own-folder", true, "own-folder")
		record("", false, "own-folder")
		record("an older mark", false, "own-folder")
		record("own-folder and more", true, "own-folder and more")
	})
}

// Another MAC address is another phone: nothing of what the one before
// fetched stays, while any other change keeps it.
func TestAnotherMACAddressHasFetchedNothing(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dev, _ := f.device("201", f.main, "")
		id := f.phone("000413000001", dev).ID
		phone := func() prov.Phone {
			t.Helper()
			p, err := f.s.Phone(f.ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}
		if err := f.s.RecordPhoneFetch(f.ctx, id, prov.LastFetch{At: time.Now(), Address: "192.0.2.1", UserAgent: "ua", Firmware: "10.1", IPUIs: []string{"02A1B2C3D4"},
			Authorities: []string{"ab"}, Hosts: []string{"pbx.example.com"}, Config: "own-folder", Settles: true}, "192.0.2.1"); err != nil {
			t.Fatal(err)
		}
		if err := f.s.SetWaiting(f.ctx, id, "own-folder", time.Now()); err != nil {
			t.Fatal(err)
		}
		p := phone()
		p.TokenGeneration++
		if err := f.s.UpdatePhone(f.ctx, p); err != nil {
			t.Fatal(err)
		}
		if p = phone(); p.LastFetch == nil || p.LastFetch.Firmware != "10.1" || p.WaitingSince.IsZero() {
			t.Fatalf("a new URL lost the last fetch: %+v", p.LastFetch)
		}
		p.MAC = "000413000002"
		if err := f.s.UpdatePhone(f.ctx, p); err != nil {
			t.Fatal(err)
		}
		if p = phone(); p.LastFetch != nil || !p.Replaced || !p.WaitingSince.IsZero() || !slices.Equal(p.KnownAddresses, []string{"192.0.2.1"}) {
			t.Fatalf("the new phone has %+v, waits since %s, known %v", p.LastFetch, p.WaitingSince, p.KnownAddresses)
		}
		if err := f.s.RecordPhoneFetch(f.ctx, id, prov.LastFetch{At: time.Now()}, ""); err != nil {
			t.Fatal(err)
		}
		if p = phone(); p.Replaced {
			t.Error("it still counts as not having fetched")
		}
		if lf := p.LastFetch; lf == nil || lf.Config != "" || len(lf.IPUIs)+len(lf.Authorities)+len(lf.Hosts) != 0 {
			t.Fatalf("its first fetch brought back %+v", lf)
		}
	})
}

func TestRecordPhoneFetchesAtOnceLoseNoAddress(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dev, _ := f.device("201", f.main, "")
		p := f.phone("000413000001", dev)
		var wg sync.WaitGroup
		errs := make(chan error, 6)
		for i := 1; i <= 6; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- f.s.RecordPhoneFetch(f.ctx, p.ID, prov.LastFetch{At: time.Now()}, "198.51.100."+strconv.Itoa(i))
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		got, _ := f.s.Phone(f.ctx, p.ID)
		if len(got.KnownAddresses) != 6 {
			t.Fatalf("known addresses after six fetches at once: %v", got.KnownAddresses)
		}
	})
}

func TestDeviceLookupUnsealsThePasswordAndReadsTheExtensionAndKeys(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		target, _ := f.device("202", f.main, "")
		dev, password := f.device("201", f.main, "de")
		_ = target
		n, _ := strconv.ParseInt(dev, 10, 64)
		var targetExt int64
		if err := db.QueryRow(f.ctx, `SELECT id FROM extensions WHERE number = '202'`).Scan(&targetExt); err != nil {
			t.Fatal(err)
		}
		f.tx(func(tx *store.Tx) error {
			keys, err := presence.CheckKeys([]presence.Key{
				{Kind: presence.KeyBLF, Label: "Jonas", ExtensionID: &targetExt},
				{Kind: presence.KeySpeedDial, Value: "+493023125001"},
				{Kind: presence.KeyStatus, Value: "away", Label: "Away"},
				{Kind: presence.KeyLine, Line: 1},
				{Kind: presence.KeyQueueLogin, Value: "801", Label: "Support"},
				{Kind: presence.KeyQueueLogin, Label: "All queues"},
				{Kind: presence.KeyStatus, Value: "dnd", Label: "Do not disturb"},
				{Kind: presence.KeyStatus, Value: "custom_1", Label: "Lunch"},
				{Kind: presence.KeyStatus, Value: "unheard_of", Label: "Unknown"},
				{Kind: presence.KeyBridge, Value: "95201", Label: "Hanna"},
			}, func(int64) bool { return true })
			if err != nil {
				return err
			}
			// The code of custom_1 is off: its key stays empty
			if _, err := tx.Exec(f.ctx, `UPDATE feature_codes SET enabled = 0 WHERE feature = 'status.custom_1'`); err != nil {
				return err
			}
			return presence.SetKeys(f.ctx, tx, n, keys)
		})
		d, err := f.s.Device(f.ctx, dev)
		if err != nil {
			t.Fatal(err)
		}
		if d.Password != password || password == "" || d.Username != "dev-"+dev || d.Extension != "201" ||
			d.Name != "Mia Lorenz 201" || d.Language != "de" || !d.Enabled || d.DepartmentID != f.main || d.Kind != calling.DeviceDeskPhone {
			t.Fatalf("device: %+v", d)
		}
		want := []prov.Key{
			{Index: 1, Kind: prov.KeyBLF, Value: "202", Label: "Jonas"},
			{Index: 2, Kind: prov.KeySpeedDial, Value: "+493023125001"},
			// A status key dials the code of its status (#294); do not
			// disturb dials the one that also ends it
			{Index: 3, Kind: prov.KeySpeedDial, Value: "*31", Label: "Away"},
			{Index: 4, Kind: prov.KeyLine, Line: 1},
			// A queue login key watches and dials *64<queue>*<own number>
			// (#308)
			{Index: 5, Kind: prov.KeyBLF, Value: "*64801*201", Label: "Support"},
			{Index: 6, Kind: prov.KeyBLF, Value: "*64*201", Label: "All queues"},
			{Index: 7, Kind: prov.KeySpeedDial, Value: "*35", Label: "Do not disturb"},
			{Index: 8, Kind: prov.KeyNone},
			{Index: 9, Kind: prov.KeyNone},
			// The number of another server's extension as dialled here (#445)
			{Index: 10, Kind: prov.KeyBLF, Value: "95201", Label: "Hanna"},
		}
		if len(d.Keys) != len(want) {
			t.Fatalf("keys: %+v", d.Keys)
		}
		for i := range want {
			if d.Keys[i] != want[i] {
				t.Errorf("key %d: %+v, want %+v", i+1, d.Keys[i], want[i])
			}
		}
		// The phone's own do not disturb button dials the status codes, and
		// nothing when one of the two cannot be dialled (#2624)
		if d.DNDOn != "*32" || d.DNDOff != "*30" {
			t.Errorf("the do not disturb button dials %q and %q", d.DNDOn, d.DNDOff)
		}
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE feature_codes SET enabled = 0 WHERE feature = 'status.available'`)
			return err
		})
		if d, err := f.s.Device(f.ctx, dev); err != nil || d.DNDOn != "" || d.DNDOff != "" {
			t.Errorf("without a code that ends it the button dials %q and %q, %v", d.DNDOn, d.DNDOff, err)
		}
		if d.Country != "" {
			t.Fatalf("a device at no site has the country %q", d.Country)
		}
		// A device at no site of a department whose sites are in Austria
		// plays Austria's tones (P156a); one at a site without a country
		// plays the server's.
		other, _ := f.device("203", f.main, "")
		f.tx(func(tx *store.Tx) error {
			now := store.TimeValue(time.Now())
			if _, err := tx.Insert(f.ctx, `INSERT INTO sites (name, department_id, country, created_at, updated_at) VALUES ('Graz', ?, 'AT', ?, ?)`,
				f.main, now, now); err != nil {
				return err
			}
			plain, err := tx.Insert(f.ctx, `INSERT INTO sites (name, created_at, updated_at) VALUES ('Plain', ?, ?)`, now, now)
			if err != nil {
				return err
			}
			on, _ := strconv.ParseInt(other, 10, 64)
			_, err = tx.Exec(f.ctx, `INSERT INTO site_devices (device_id, site_id) VALUES (?, ?)`, on, plain)
			return err
		})
		if d, err := f.s.Device(f.ctx, dev); err != nil || d.Country != "AT" {
			t.Fatalf("a device of the Austrian department at no site: %+v %v", d, err)
		}
		if d, err := f.s.Device(f.ctx, other); err != nil || d.Country != "" {
			t.Fatalf("a device at a site without a country: %+v %v", d, err)
		}
		// A device at a site with its own country plays its tones (P156)
		f.tx(func(tx *store.Tx) error {
			now := store.TimeValue(time.Now())
			site, err := tx.Insert(f.ctx, `INSERT INTO sites (name, department_id, country, created_at, updated_at) VALUES ('Vienna', ?, 'AT', ?, ?)`,
				f.main, now, now)
			if err != nil {
				return err
			}
			_, err = tx.Exec(f.ctx, `INSERT INTO site_devices (device_id, site_id) VALUES (?, ?)`, n, site)
			return err
		})
		if d, err := f.s.Device(f.ctx, dev); err != nil || d.Country != "AT" {
			t.Fatalf("the device at a site in Austria: %+v %v", d, err)
		}
		// A disabled extension disables the device for provisioning
		if _, err := db.Exec(f.ctx, `UPDATE extensions SET enabled = 0 WHERE number = '201'`); err != nil {
			t.Fatal(err)
		}
		if d, _ := f.s.Device(f.ctx, dev); d.Enabled {
			t.Fatal("a device of a disabled extension is enabled")
		}
		if _, err := f.s.Device(f.ctx, "999"); !errors.Is(err, prov.ErrNotFound) {
			t.Fatalf("unknown device: %v", err)
		}
	})
}

func TestTheFetchLogIsScopedNewestFirstAndKeptThirtyDays(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		mainDev, _ := f.device("201", f.main, "")
		salesDev, _ := f.device("301", f.sales, "")
		a := f.phone("000413000001", mainDev)
		b := f.phone("000413000002", salesDev)
		now := time.Now().UTC().Truncate(time.Millisecond)
		add := func(at time.Time, p *prov.Phone, file string) {
			t.Helper()
			x := prov.Fetch{At: at, File: file, Status: 200, Result: "served", Reason: prov.ReasonConfig, Secure: true, Certificate: prov.CertVerified}
			if p != nil {
				x.PhoneID, x.DepartmentID, x.MAC = p.ID, p.DepartmentID, p.MAC
			}
			if err := f.s.RecordFetch(f.ctx, x); err != nil {
				t.Fatal(err)
			}
		}
		add(now.Add(-40*24*time.Hour), &a, "old")
		add(now.Add(-2*time.Minute), &a, "a1")
		add(now.Add(-1*time.Minute), &b, "b1")
		add(now, nil, "scan")
		add(now, &prov.Phone{ID: "999"}, "gone")
		files := func(filter prov.FetchFilter) string {
			t.Helper()
			items, total, err := f.s.Fetches(f.ctx, filter, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, x := range items {
				out = append(out, x.File)
			}
			if total != len(items) {
				t.Fatalf("total %d for %d lines", total, len(items))
			}
			return strings.Join(out, ",")
		}
		if got := files(prov.FetchFilter{AllDepartments: true}); got != "gone,scan,b1,a1,old" {
			t.Fatalf("all: %s", got)
		}
		if got := files(prov.FetchFilter{Departments: []int64{f.main}}); got != "a1,old" {
			t.Fatalf("main: %s", got)
		}
		if got := files(prov.FetchFilter{Departments: nil}); got != "" {
			t.Fatalf("no departments: %s", got)
		}
		if got := files(prov.FetchFilter{AllDepartments: true, PhoneID: b.ID}); got != "b1" {
			t.Fatalf("one phone: %s", got)
		}
		if got := files(prov.FetchFilter{AllDepartments: true, Since: now.Add(-90 * time.Second)}); got != "gone,scan,b1" {
			t.Fatalf("since: %s", got)
		}
		items, _, _ := f.s.Fetches(f.ctx, prov.FetchFilter{AllDepartments: true, PhoneID: a.ID}, 1, 0)
		if x := items[0]; !x.Secure || x.Certificate != prov.CertVerified || x.Status != 200 || x.DepartmentID != f.main || !x.At.Equal(now.Add(-2*time.Minute)) {
			t.Fatalf("a line read back: %+v", x)
		}
		house := housekeeping.New(db)
		house.Add(FetchRule())
		if _, err := house.RunOnce(f.ctx); err != nil {
			t.Fatal(err)
		}
		if got := files(prov.FetchFilter{AllDepartments: true}); got != "gone,scan,b1,a1" {
			t.Fatalf("after housekeeping: %s", got)
		}
		// A deleted phone's lines stay, without the phone
		if err := f.s.DeletePhone(f.ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		items, _, _ = f.s.Fetches(f.ctx, prov.FetchFilter{Departments: []int64{f.main}}, 50, 0)
		if len(items) != 1 || items[0].PhoneID != "" {
			t.Fatalf("lines of a deleted phone: %+v", items)
		}
	})
}

// In multi-company mode a phone's blf and intercom keys to an extension of
// another company are left empty, also for an extension whose person moved
// to another company since (#766).
func TestAPhoneWatchesNoExtensionOfAnotherCompany(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		dev, _ := f.device("201", f.main, "de")
		f.device("202", f.main, "de")
		f.device("301", f.sales, "de")
		// Each person is a member of their extension's department; the
		// phone of 201 watches 202 and Sales' 301
		f.tx(func(tx *store.Tx) error {
			if _, err := tx.Exec(f.ctx, `INSERT INTO memberships (account_id, department_id, role, created_at)
				SELECT account_id, department_id, 'user', ? FROM extensions`, store.TimeValue(time.Now())); err != nil {
				return err
			}
			var keys []presence.Key
			for _, n := range []string{"202", "301"} {
				var id int64
				if err := tx.QueryRow(f.ctx, `SELECT id FROM extensions WHERE number = ?`, n).Scan(&id); err != nil {
					return err
				}
				keys = append(keys, presence.Key{Kind: presence.KeyBLF, ExtensionID: &id})
			}
			keys, err := presence.CheckKeys(keys, func(int64) bool { return true })
			if err != nil {
				return err
			}
			n, _ := strconv.ParseInt(dev, 10, 64)
			return presence.SetKeys(f.ctx, tx, n, keys)
		})
		if err := db.SetConfig(f.ctx, access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		set := prov.DefaultSettings()
		set.SIPHost = "pbx.example"
		svc, err := prov.NewService(f.s, prov.NewTokens(testSecret), func(context.Context) (prov.Settings, error) { return set, nil })
		if err != nil {
			t.Fatal(err)
		}
		ph := f.phone("000413aabb01", dev)
		keys := func() string {
			p, err := svc.Profile(f.ctx, set, ph)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, k := range p.Keys {
				out = append(out, string(k.Kind)+":"+k.Value)
			}
			return strings.Join(out, " ")
		}
		// Read: the key to Sales' 301 is empty, the one to 202 stays
		if got := keys(); got != "blf:202 none:" {
			t.Errorf("keys: %s", got)
		}
		// Moved: 202's person moves to Sales
		f.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE memberships SET department_id = ? WHERE account_id = (SELECT account_id FROM extensions WHERE number = '202')`, f.sales)
			return err
		})
		if got := keys(); got != "none: none:" {
			t.Errorf("keys after the move: %s", got)
		}
	})
}
