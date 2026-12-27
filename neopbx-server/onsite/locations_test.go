package onsite

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// An emergency call finds its phone's location in memory: the main office's or
// the site's address, none for an app, and the last known one while the
// database does not answer.
func TestLocationsAreAtHandWithoutTheDatabase(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx, now := context.Background(), store.TimeValue(time.Now())
		boston := Location{HouseNumber: "1", Street: "Beacon Street", City: "Boston", State: "MA", PostalCode: "02108", Country: "US"}
		var ids [3]string
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			dept, err := tx.Insert(ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES ('Sales', ?, ?)`, now, now)
			if err != nil {
				return err
			}
			ext, err := tx.Insert(ctx, `INSERT INTO extensions (number, department_id, name, enabled, created_at, updated_at) VALUES ('201', ?, 'Anna', 1, ?, ?)`, dept, now, now)
			if err != nil {
				return err
			}
			site, err := tx.Insert(ctx, `INSERT INTO sites (name, created_at, updated_at) VALUES ('Boston', ?, ?)`, now, now)
			if err != nil {
				return err
			}
			for i, kind := range []string{"desk_phone", "desk_phone", "app"} {
				id, err := tx.Insert(ctx, `INSERT INTO devices (extension_id, name, kind, enabled, sip_password, created_at, updated_at) VALUES (?, ?, ?, 1, 'x', ?, ?)`, ext, kind+string(rune('0'+i)), kind, now, now)
				if err != nil {
					return err
				}
				ids[i] = idText(id)
				if i == 1 {
					if _, err := tx.Exec(ctx, `INSERT INTO site_devices (site_id, device_id) VALUES (?, ?)`, site, id); err != nil {
						return err
					}
				}
			}
			if err := SavePlace(ctx, tx, 0, Place{Location: office()}, time.Now()); err != nil {
				return err
			}
			return SavePlace(ctx, tx, site, Place{Location: boston}, time.Now())
		}); err != nil {
			t.Fatal(err)
		}
		l := NewLocations(db)
		if l.Of(ids[0]) != "" {
			t.Error("a location before the first reading")
		}
		if err := l.Read(ctx); err != nil {
			t.Fatal(err)
		}
		check := func(when string) {
			t.Helper()
			if l.Of(ids[0]) != office().CivicAddress() || l.Of(ids[1]) != boston.CivicAddress() || l.Of(ids[2]) != "" {
				t.Errorf("%s: %q, %q, %q", when, l.Of(ids[0]), l.Of(ids[1]), l.Of(ids[2]))
			}
		}
		check("after the reading")
		gone, cancel := context.WithCancel(ctx)
		cancel()
		if l.Read(gone) == nil {
			t.Error("a reading that failed says nothing")
		}
		check("while the database does not answer")
	})
}
