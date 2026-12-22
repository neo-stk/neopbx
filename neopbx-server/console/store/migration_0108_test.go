package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0108_outbound_routes_and_take_code changes nothing an
// installation has: its rules show what they showed (#346), no bridge lets
// the other side call out (#443), and the take code (#678) goes in switched
// off where a code of an administrator would start it.
func TestMigration0108ChangesNothingAnInstallationHas(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := -1
		for i, m := range all {
			if m.Version == 108 {
				at = i
			}
		}
		if at < 0 {
			t.Fatal("0108 not found")
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(time.Now().UTC())
		for _, q := range []string{
			`INSERT INTO outbound_rules (name, trunk_ids, created_at, updated_at) VALUES ('All', '["1"]', ?, ?)`,
			`INSERT INTO bridges (name, mode, created_at, updated_at) VALUES ('Hamburg office', 'accept', ?, ?)`,
		} {
			if _, err := db.Exec(ctx, q, now, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(ctx, `UPDATE feature_codes SET code = '*8' WHERE feature = 'pickup'`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatal(err)
		}
		var shown, callerID, code string
		var outside, enabled int
		if err := db.QueryRow(ctx, `SELECT shown, caller_id FROM outbound_rules`).Scan(&shown, &callerID); err != nil || shown != "" || callerID != "" {
			t.Errorf("the rule shows %q %q, %v", shown, callerID, err)
		}
		if err := db.QueryRow(ctx, `SELECT outside_calls FROM bridges`).Scan(&outside); err != nil || outside != 0 {
			t.Errorf("the bridge's outside calls %d, %v", outside, err)
		}
		if err := db.QueryRow(ctx, `SELECT code, enabled FROM feature_codes WHERE feature = 'call.take'`).Scan(&code, &enabled); err != nil || code != "#88#" || enabled != 0 {
			t.Errorf("the take code beside *8 is %s on %d, %v", code, enabled, err)
		}
	})
}

// A fresh installation takes a call with *88.
func TestMigration0108GivesAFreshInstallationTheTakeCode(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		var code string
		var enabled int
		if err := db.QueryRow(context.Background(), `SELECT code, enabled FROM feature_codes WHERE feature = 'call.take'`).Scan(&code, &enabled); err != nil || code != "*88" || enabled != 1 {
			t.Errorf("the take code is %s on %d, %v", code, enabled, err)
		}
	})
}

// The take code finds a free code when an administrator's codes hold *88
// and its spare one too (#2640).
func TestMigration0108FindsAFreeCodeWhenTheSpareIsTaken(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:107]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(time.Now().UTC())
		for feature, code := range map[string]string{"test.a": "*88", "test.b": "#88#"} {
			if _, err := db.Exec(ctx, `INSERT INTO feature_codes (feature, code, enabled, updated_at) VALUES (?, ?, 1, ?)`, feature, code, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.MigrateWith(ctx, all[:108]); err != nil {
			t.Fatalf("migrate 0108: %v", err)
		}
		var code string
		var enabled int
		if err := db.QueryRow(ctx, `SELECT code, enabled FROM feature_codes WHERE feature = 'call.take'`).Scan(&code, &enabled); err != nil || code != "#880#" || enabled != 0 {
			t.Errorf("the take code is %s on %d, %v; want #880# switched off", code, enabled, err)
		}
	})
}
