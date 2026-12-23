package store_test

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Every lookup provider from before 0127 gets a redirect address of its
// own. An admin signs in again where they did before; one the server signs
// in at by itself goes on.
func TestMigration0127GivesEachProviderItsRedirectAddress(t *testing.T) {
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
			if _, err := db.Exec(ctx, `INSERT INTO lookup_provider_oauth (provider_id, grant_kind, client_id, token_url, tokens, signed_in_at, signed_in_by, error, revision)
				VALUES (?, ?, 'x', 'https://crm.example.com/token', 'sealed', ?, 'olivia', '', 7)`, id, grant, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0127: %v", err)
		}
		for id, want := range map[int]struct {
			key, tokens, by string
			revision        int
		}{3: {"3", "", "", 8}, 4: {"4", "sealed", "olivia", 7}} {
			var got = want
			var at *string
			var limit int
			if err := db.QueryRow(ctx, `SELECT o.redirect_key, o.tokens, o.signed_in_by, o.revision, o.signed_in_at, p.search_limit FROM lookup_provider_oauth o
				JOIN lookup_providers p ON p.id = o.provider_id WHERE p.id = ?`, id).Scan(&got.key, &got.tokens, &got.by, &got.revision, &at, &limit); err != nil {
				t.Fatal(err)
			}
			if got != want || (at == nil) != (want.by == "") || limit != 200 {
				t.Errorf("provider %d: %+v, want %+v, limit %d", id, got, want, limit)
			}
		}
	})
}
