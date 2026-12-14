package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0070_directory_dn_unique keeps a directory DN with the oldest
// account that has it, in any spelling; a later account that shared it
// gives it up. Accounts of a single sign-on provider keep theirs.
func TestMigration0070LeavesEachDirectoryDNToOneAccount(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := -1
		for i, m := range all {
			if m.Version == 70 && m.Name == "directory_dn_unique" {
				at = i
			}
		}
		if at < 0 {
			t.Fatalf("0070_directory_dn_unique not found in %s migrations", db.Dialect())
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatalf("migrate to 0069: %v", err)
		}
		now := store.TimeValue(time.Now().UTC())
		const dn = "uid=lea,ou=people,dc=fernhill,dc=test"
		for _, a := range []struct{ name, source, dn string }{
			{"lea", "ldap", dn}, {"lea2", "ldap", "UID=lea,ou=people,dc=fernhill,dc=test"}, {"mia", "ldap", "uid=mia,ou=people,dc=fernhill,dc=test"},
			{"sso1", "oidc", "same-sub"}, {"sso2", "oidc", "same-sub-2"},
		} {
			if _, err := db.Exec(ctx, `INSERT INTO accounts (username, password_hash, first_name, last_name, email, status, system_role,
				identity_source, external_id, created_at, updated_at) VALUES (?, '', '', '', '', 'active', '', ?, ?, ?, ?)`,
				a.name, a.source, a.dn, now, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0070: %v", err)
		}
		want := map[string]string{"lea": dn, "lea2": "", "mia": "uid=mia,ou=people,dc=fernhill,dc=test", "sso1": "same-sub", "sso2": "same-sub-2"}
		for name, dn := range want {
			var got string
			if err := db.QueryRow(ctx, `SELECT external_id FROM accounts WHERE username = ?`, name).Scan(&got); err != nil || got != dn {
				t.Errorf("%s: %q, want %q (%v)", name, got, dn, err)
			}
		}
	})
}
