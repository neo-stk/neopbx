package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0050_email_confirmation leaves every address from before
// unconfirmed, so none links a provider's person until an admin or the
// person confirms it; only a directory's address counts as confirmed.
func TestMigration0050ConfirmsOnlyTheDirectorysAddresses(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := -1
		for i, m := range all {
			if m.Version == 50 && m.Name == "email_confirmation" {
				at = i
			}
		}
		if at < 0 {
			t.Fatalf("0050_email_confirmation not found in %s migrations", db.Dialect())
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatalf("migrate to 0049: %v", err)
		}
		now := store.TimeValue(time.Now().UTC())
		for _, a := range []struct{ name, source, email string }{
			{"eve", "local", "mira.novak@fernhill.test"},
			{"lea", "ldap", "lea@fernhill.test"},
			{"nora", "ldap", ""},
			{"sam", "oidc", "sam@fernhill.test"},
		} {
			if _, err := db.Exec(ctx, `INSERT INTO accounts (username, email, identity_source, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
				a.name, a.email, a.source, now, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0050: %v", err)
		}
		for name, want := range map[string]bool{"eve": false, "lea": true, "nora": false, "sam": false} {
			var got bool
			if err := db.QueryRow(ctx, `SELECT email_confirmed FROM accounts WHERE username = ?`, name).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("%s: confirmed %v, want %v", name, got, want)
			}
		}
	})
}
