package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0076_email_confirmed_by_holder counts no address from before as
// its holder's confirmation, and takes back the confirmation of an account
// that holds a system role, which its holder gives again from their own
// session (decision P151e). Other accounts keep theirs.
func TestMigration0076TakesBackTheConfirmationOfSystemRoles(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := -1
		for i, m := range all {
			if m.Version == 76 && m.Name == "email_confirmed_by_holder" {
				at = i
			}
		}
		if at < 0 {
			t.Fatalf("0076_email_confirmed_by_holder not found in %s migrations", db.Dialect())
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatalf("migrate to 0075: %v", err)
		}
		now := store.TimeValue(time.Now().UTC())
		for _, a := range []struct{ name, role string }{{"olivia", "owner"}, {"bea", "system_admin"}, {"carl", ""}} {
			if _, err := db.Exec(ctx, `INSERT INTO accounts (username, email, email_confirmed, system_role, created_at, updated_at)
				VALUES (?, ?, 1, ?, ?, ?)`, a.name, a.name+"@fernhill.test", a.role, now, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0076: %v", err)
		}
		for name, want := range map[string]bool{"olivia": false, "bea": false, "carl": true} {
			var confirmed, byHolder bool
			if err := db.QueryRow(ctx, `SELECT email_confirmed, email_confirmed_by_holder FROM accounts WHERE username = ?`, name).
				Scan(&confirmed, &byHolder); err != nil {
				t.Fatal(err)
			}
			if confirmed != want || byHolder {
				t.Errorf("%s: confirmed %v by the holder %v, want %v and false", name, confirmed, byHolder, want)
			}
		}
	})
}
