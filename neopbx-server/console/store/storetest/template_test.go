package storetest

import (
	"context"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// A migrated copy has every migration, and two copies are two databases:
// what a test writes does not reach the template or the next test.
func TestMigratedCopiesHaveEveryMigrationAndShareNothing(t *testing.T) {
	check := func(t *testing.T, open func(testing.TB) *store.DB) {
		ctx := context.Background()
		first := open(t)
		all, err := store.Migrations(first.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		applied, err := first.AppliedMigrations(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(applied) != len(all) || len(all) == 0 {
			t.Fatalf("%d of %d migrations applied", len(applied), len(all))
		}
		if res, err := first.Migrate(ctx); err != nil || len(res.Applied) != 0 {
			t.Fatalf("migrating a copy again applied %d (%v)", len(res.Applied), err)
		}
		if _, err := first.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('storetest', 'x', 'now')`); err != nil {
			t.Fatal(err)
		}
		second := open(t)
		var n int
		if err := second.QueryRow(ctx, `SELECT COUNT(*) FROM server_config WHERE key = 'storetest'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatal("a row written in one copy shows in the next")
		}
	}
	t.Run("sqlite", func(t *testing.T) { check(t, Migrated) })
	t.Run("postgres", func(t *testing.T) { check(t, PostgresMigrated) })
}
