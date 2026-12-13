package main

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning/dbstore"
)

// The phones step: the store reads the seeded phones back with their
// devices, sealed admin passwords and fetch log.
func TestSeedGivesFernhillDeskPhonesOfFourVendors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := storetest.SQLite(t)
	migrated(t, db)
	if err := mark(ctx, db); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := seed(ctx, db, testSecret, filepath.Join(t.TempDir(), "secrets"), &out); err != nil {
		t.Fatal(err)
	}
	calls, err := calling.New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	phones, err := dbstore.New(db, calls, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	all, total, err := phones.Phones(ctx, prov.PhoneFilter{AllDepartments: true}, 50, 0)
	if err != nil || total != 4 {
		t.Fatalf("phones: %d %v", total, err)
	}
	withDevice, fetched := 0, 0
	for _, p := range all {
		if p.CertificateBound() != (p.Model == "snom-d385") {
			t.Error("only the phone with a verified fetch should require its certificate")
		}
		if p.AdminPassword == "" {
			t.Errorf("%s has no admin password", p)
		}
		if p.DeviceID != "" {
			withDevice++
			if _, err := phones.Device(ctx, p.DeviceID); err != nil {
				t.Errorf("%s: device %v", p, err)
			}
		}
		if p.LastFetch != nil {
			fetched++
		}
	}
	if withDevice != 3 || fetched != 2 {
		t.Errorf("%d phones with a device, %d fetched", withDevice, fetched)
	}
	log, n, err := phones.Fetches(ctx, prov.FetchFilter{AllDepartments: true}, 50, 0)
	if err != nil || n != 6 || log[0].Reason != prov.ReasonUnknownPhone {
		t.Errorf("fetch log: %d %v %+v", n, err, log)
	}
	if raw, ok, _ := db.GetConfig(ctx, "provisioning.settings"); !ok || raw == "" {
		t.Error("no provisioning settings")
	}
}
