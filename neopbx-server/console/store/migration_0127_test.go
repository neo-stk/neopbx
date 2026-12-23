package store_test

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A lookup provider an admin signs in at before 0127 keeps the redirect
// address that is registered there; one the server signs in at by itself
// has none to keep. Each gets an address of its own.
func TestMigration0127KeepsTheRegisteredRedirectAddress(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 127 })
		if at < 0 {
			t.Fatal("migration 0127 not found")
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(f0)
		for id, grant := range map[int]string{3: "authorization_code", 4: "client_credentials"} {
			if _, err := db.Exec(ctx, `INSERT INTO lookup_providers (id, name, template, position, base_url, auth_kind, mapping, created_at, updated_at)
				VALUES (?, ?, 'custom', ?, 'https://crm.example.com', 'oauth2', '{}', ?, ?)`, id, grant, id, now, now); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ctx, `INSERT INTO lookup_provider_oauth (provider_id, grant_kind, client_id, token_url) VALUES (?, ?, 'x', 'https://crm.example.com/token')`,
				id, grant); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0127: %v", err)
		}
		for id, want := range map[int]struct {
			key string
			old int
		}{3: {"3", 1}, 4: {"4", 0}} {
			var key string
			var old, limit int
			if err := db.QueryRow(ctx, `SELECT o.redirect_key, o.old_redirect, p.search_limit FROM lookup_provider_oauth o
				JOIN lookup_providers p ON p.id = o.provider_id WHERE p.id = ?`, id).Scan(&key, &old, &limit); err != nil {
				t.Fatal(err)
			}
			if key != want.key || old != want.old || limit != 200 {
				t.Errorf("provider %d: key %q, old %d, limit %d", id, key, old, limit)
			}
		}
	})
}
