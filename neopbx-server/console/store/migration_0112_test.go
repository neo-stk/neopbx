package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// No bridge an installation has shares the states of its extensions after
// migration 0112 (#445).
func TestMigration0112SharesNothing(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := -1
		for i, m := range all {
			if m.Version == 112 {
				at = i
			}
		}
		if at < 0 {
			t.Fatal("0112 not found")
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(time.Now().UTC())
		if _, err := db.Exec(ctx, `INSERT INTO bridges (name, mode, created_at, updated_at) VALUES ('Hamburg office', 'accept', ?, ?)`, now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatal(err)
		}
		var share int
		if err := db.QueryRow(ctx, `SELECT share_presence FROM bridges`).Scan(&share); err != nil || share != 0 {
			t.Errorf("the bridge shares %d, %v", share, err)
		}
	})
}
