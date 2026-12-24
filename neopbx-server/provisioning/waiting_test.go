package provisioning

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
)

// A DECT base's page says since when the base lacks its settings of now:
// after a change of one of its people, also while the base is off and
// changed again, until the base fetched all its files (#1619).
func TestABaseWaitsUntilItFetchedItsConfiguration(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		model, mac, ua string
		files          []string
	}{
		{"snom-m900", "000413aabb01", "Mozilla/69.0 (compatible; Snom M900 4.50.0005 000413AABB01)", []string{"snom-000413AABB01.xml"}},
		{"yealink-w70b", "001565aabb01", "Yealink W70B 146.85.0.10 00:15:65:aa:bb:01", []string{"y000000000146.cfg", "001565aabb01.cfg"}},
	} {
		t.Run(tc.model, func(t *testing.T) {
			e := newTestEnv(t)
			e.store.AddDevice(Device{ID: "19", DepartmentID: 1, Username: "dev-19", Password: "sip-pass-19", Name: "Carla", Extension: "203", Enabled: true})
			ph := e.phone(tc.mac, tc.model, "17")
			ph.Handsets = []Handset{{Slot: 2, DeviceID: "19"}}
			if err := e.store.UpdatePhone(ctx, ph); err != nil {
				t.Fatal(err)
			}
			waiting := func() time.Time {
				t.Helper()
				if err := e.svc.CheckWaiting(ctx); err != nil {
					t.Fatal(err)
				}
				at, err := e.svc.Waiting(ctx, e.set, e.reload(ph.ID))
				if err != nil {
					t.Fatal(err)
				}
				if stored := e.reload(ph.ID).WaitingSince; !stored.Equal(at) {
					t.Errorf("the store says %v, the look %v", stored, at)
				}
				return at
			}
			fetch := func(files ...string) {
				t.Helper()
				for _, f := range files {
					if got := e.get(e.own(e.reload(ph.ID), f, tc.ua)); got.status != 200 {
						t.Fatalf("%s: %d (%s)", f, got.status, e.lastFetch().Reason)
					}
				}
			}
			move := func(name, extension string, department int64) {
				e.store.AddDevice(Device{ID: "19", DepartmentID: department, Username: "dev-19", Password: "sip-pass-19", Name: name, Extension: extension, Enabled: true})
			}

			if at := waiting(); !at.IsZero() {
				t.Errorf("a base that never fetched waits since %v", at)
			}
			fetch(tc.files...)
			if at := waiting(); !at.IsZero() {
				t.Errorf("a base with its configuration waits since %v", at)
			}

			// The handset's person moves to another department while the base
			// is off
			e.clock.Add(time.Hour)
			first := e.clock.Now()
			move("Carla", "203", 2)
			if at := waiting(); !at.Equal(first) {
				t.Errorf("after the move it waits since %v, want %v", at, first)
			}
			// A second change before it is back does not move the time
			e.clock.Add(time.Hour)
			move("Carla Example", "204", 1)
			if at := waiting(); !at.Equal(first) {
				t.Errorf("after a second change it waits since %v, want %v", at, first)
			}
			// A refused request is no fetch
			if got := e.get(e.own(e.reload(ph.ID), tc.files[0], "curl")); got.status == 200 || waiting().IsZero() {
				t.Error("a refused request ended the wait")
			}

			if len(tc.files) > 1 {
				fetch(tc.files[0])
				if waiting().IsZero() {
					t.Error("one of two files ended the wait")
				}
				// A change between the two files: the base has none whole
				move("Carla", "205", 1)
				fetch(tc.files[1:]...)
				if waiting().IsZero() {
					t.Error("two files of different configurations ended the wait")
				}
			}
			fetch(tc.files...)
			if at := waiting(); !at.IsZero() {
				t.Errorf("a base that fetched its configuration waits since %v", at)
			}

			// Changed and changed back: nothing to fetch
			move("Carla", "206", 1)
			if waiting().IsZero() {
				t.Error("the change was not seen")
			}
			move(map[bool]string{true: "Carla", false: "Carla Example"}[len(tc.files) > 1], map[bool]string{true: "205", false: "204"}[len(tc.files) > 1], 1)
			if at := waiting(); !at.IsZero() {
				t.Errorf("with the change taken back it waits since %v", at)
			}
		})
	}
}

// What changes without anybody changing the base's configuration is no
// reason to wait: the firmware it runs, and a certificate from a public
// authority renewed. A new authority of the server's own is one.
func TestABaseWaitsForChangesOfItsConfigurationAlone(t *testing.T) {
	ctx := context.Background()
	e := newTestEnv(t)
	trust := certs.Trust{Public: true}
	e.svc.Trust, e.set.OwnHTTPS = func() certs.Trust { return trust }, true
	ph := e.phone("000413aabb01", "snom-m900", "17")
	ph.Settings.Firmware = &FirmwareSet{URL: "https://pbx.example.com/firmware/m900.fwu", Version: "4.50.0005"}
	if err := e.store.UpdatePhone(ctx, ph); err != nil {
		t.Fatal(err)
	}
	const ua = "Mozilla/69.0 (compatible; Snom M900 4.50.0005 000413AABB01)"
	if got := e.get(e.own(e.reload(ph.ID), "snom-000413AABB01.xml", ua)); got.status != 200 {
		t.Fatalf("%d (%s)", got.status, e.lastFetch().Reason)
	}
	if at, err := e.svc.Waiting(ctx, e.set, e.reload(ph.ID)); err != nil || !at.IsZero() {
		t.Errorf("right after its fetch it waits since %v, %v", at, err)
	}
	yealink := e.phone("001565aabb02", "yealink-w70b", "18")
	for _, f := range []string{"y000000000146.cfg", "001565aabb02.cfg"} {
		if got := e.get(e.own(yealink, f, "Yealink W70B 146.85.0.10 00:15:65:aa:bb:02")); got.status != 200 {
			t.Fatalf("%s: %d (%s)", f, got.status, e.lastFetch().Reason)
		}
	}
	trust = certs.Trust{Authorities: testAuthorities(t, 1)}
	if at, err := e.svc.Waiting(ctx, e.set, e.reload(yealink.ID)); err != nil || at.IsZero() {
		t.Errorf("a base whose file names a new authority does not wait: %v", err)
	}
	if desk := e.phone("001565aabb03", "yealink-t54w", ""); e.svc.Catalog.Model(desk.Model).DECTHandsets != 0 {
		t.Error("a desk phone is a base")
	}
}
