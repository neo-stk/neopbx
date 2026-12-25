package store_test

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Whoever could change the forwarding of others before 0134 still can: roles
// that were given status.edit and API tokens with it hold forwarding.edit too,
// and a role it was taken from does not. The receptionist role sets statuses alone.
func TestMigration0134KeepsForwardingWithWhoeverHadIt(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 134 })
		if at < 0 {
			t.Fatal("migration 0134 not found")
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := db.Exec(ctx, q, args...); err != nil {
				t.Fatal(err)
			}
		}
		now := store.TimeValue(f0)
		for role, granted := range map[string]int{"porter": 1, "user": 1, "manager": 0, "receptionist": 0} {
			exec(`INSERT INTO role_permissions (role, permission, granted) VALUES (?, 'status.edit', ?)`, role, granted)
		}
		exec(`INSERT INTO role_permissions (role, permission, granted) VALUES ('helper', 'presence.view', 1)`)
		exec(`INSERT INTO accounts (id, username, created_at, updated_at) VALUES (1, 'olivia', ?, ?)`, now, now)
		for id, permissions := range map[int]string{1: `["presence.view","status.edit"]`, 2: `["presence.view"]`} {
			exec(`INSERT INTO api_tokens (id, public_id, token_hash, account_id, name, permissions, created_at) VALUES (?, ?, ?, 1, 'script', ?, ?)`,
				id, permissions, permissions, permissions, now)
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0134: %v", err)
		}
		for role, want := range map[string]int{"porter": 1, "user": 1, "manager": 0, "receptionist": -1, "helper": -1} {
			got := -1
			if err := db.QueryRow(ctx, `SELECT COALESCE(MAX(granted), -1) FROM role_permissions WHERE role = ? AND permission = 'forwarding.edit'`, role).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("%s: %d, want %d", role, got, want)
			}
		}
		for id, want := range map[int]string{1: `["presence.view","forwarding.edit","status.edit"]`, 2: `["presence.view"]`} {
			var got string
			if err := db.QueryRow(ctx, `SELECT permissions FROM api_tokens WHERE id = ?`, id).Scan(&got); err != nil || got != want {
				t.Errorf("token %d: %s, %v; want %s", id, got, err, want)
			}
		}
	})
}
