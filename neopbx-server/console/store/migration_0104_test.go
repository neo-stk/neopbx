package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0104_dial_codes_in_one_table makes intercom and office hours
// rows of the dial code table (#395, P121). An installation keeps the
// intercom code people dial today, *9 or the one saved; a fresh one gets
// *90. Office hours move to *51*, *52* and *53* everywhere; a code another
// code equals, starts or is started by goes in switched off.
func TestMigration0104KeepsTheIntercomCodeOfAnInstallation(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := -1
		for i, m := range all {
			if m.Version == 104 && m.Name == "dial_codes_in_one_table" {
				at = i
			}
		}
		if at < 0 {
			t.Fatalf("0104_dial_codes_in_one_table not found in %s migrations", db.Dialect())
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatalf("migrate to 0103: %v", err)
		}
		now := store.TimeValue(time.Now().UTC())
		if _, err := db.Exec(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('ada', ?, ?)`, now, now); err != nil {
			t.Fatal(err)
		}
		// An admin moved a status code onto the new office hours code, and
		// pick-up onto *53, which *53*<code> would run as pick-up.
		if _, err := db.Exec(ctx, `UPDATE feature_codes SET code = '*52*' WHERE feature = 'status.custom_2'`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `UPDATE feature_codes SET code = '*53' WHERE feature = 'pickup'`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0104: %v", err)
		}
		// Run again, it changes nothing and fails on nothing.
		if _, err := db.Exec(ctx, all[at].SQL); err != nil {
			t.Fatalf("0104 a second time: %v", err)
		}
		for feature, want := range map[string]struct {
			code    string
			enabled bool
		}{
			"intercom":           {"*9", true},
			"officehours.open":   {"*51*", true},
			"officehours.closed": {"#52#", false},
			"officehours.resume": {"#53#", false},
			"status.custom_2":    {"*52*", true},
			"pickup":             {"*53", true},
		} {
			var code string
			var enabled int
			if err := db.QueryRow(ctx, `SELECT code, enabled FROM feature_codes WHERE feature = ?`, feature).Scan(&code, &enabled); err != nil {
				t.Fatalf("%s: %v", feature, err)
			}
			if code != want.code || (enabled != 0) != want.enabled {
				t.Errorf("%s: %s on %v, want %s on %v", feature, code, enabled != 0, want.code, want.enabled)
			}
		}
	})
}

// A fresh installation and one whose intercom code was saved.
func TestMigration0104GivesAFreshInstallationTheNewIntercomCode(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all); err != nil {
			t.Fatal(err)
		}
		var code string
		if err := db.QueryRow(ctx, `SELECT code FROM feature_codes WHERE feature = 'intercom'`).Scan(&code); err != nil || code != "*90" {
			t.Fatalf("a fresh installation's intercom code %q %v, want *90", code, err)
		}
	})
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := 0
		for i, m := range all {
			if m.Version == 104 {
				at = i
			}
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(time.Now().UTC())
		if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('paging.intercom_code', '#77', ?)`, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all); err != nil {
			t.Fatal(err)
		}
		var code string
		var n int
		if err := db.QueryRow(ctx, `SELECT code FROM feature_codes WHERE feature = 'intercom'`).Scan(&code); err != nil || code != "#77" {
			t.Fatalf("a saved intercom code %q %v, want #77", code, err)
		}
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM server_config WHERE key = 'paging.intercom_code'`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("the old setting is left: %d %v", n, err)
		}
	})
}

// An admin's codes hold the new codes and their spare ones too: the update
// goes through, and each feature goes in switched off with the first free
// code (#2640).
func TestMigration0104FindsAFreeCodeWhenTheSpareIsTaken(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:103]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(time.Now().UTC())
		if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('paging.intercom_code', '*77', ?)`, now); err != nil {
			t.Fatal(err)
		}
		for i, code := range []string{"*77", "#90#", "*51*", "#51#", "#510#"} {
			if _, err := db.Exec(ctx, `INSERT INTO feature_codes (feature, code, enabled, updated_at) VALUES (?, ?, 1, ?)`,
				"test."+string(rune('a'+i)), code, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.MigrateWith(ctx, all[:104]); err != nil {
			t.Fatalf("migrate 0104: %v", err)
		}
		for feature, want := range map[string]string{"intercom": "#900#", "officehours.open": "#511#"} {
			var code string
			var enabled int
			if err := db.QueryRow(ctx, `SELECT code, enabled FROM feature_codes WHERE feature = ?`, feature).Scan(&code, &enabled); err != nil || code != want || enabled != 0 {
				t.Errorf("%s: %s, enabled %d, %v; want %s switched off", feature, code, enabled, err, want)
			}
		}
	})
}
