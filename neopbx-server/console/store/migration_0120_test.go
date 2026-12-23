package store_test

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// On a database that main's migrations brought to 0119, 0120 takes the
// outbound rule off the calls to a help line, since a rule may be there for
// that one number (decision P86), and leaves every other call's.
func TestMigration0120TakesTheRuleOffHelpLineCalls(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 120 })
		if at < 0 {
			t.Fatal("migration 0120 not found")
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(f0)
		for id, help := range map[string]int{"help": 1, "other": 0} {
			if _, err := db.Exec(ctx, `INSERT INTO calls (id, department_id, direction, outbound_rule_id, help_line, started_at) VALUES (?, 1, 'outbound', '5', ?, ?)`, id, help, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0120: %v", err)
		}
		for id, want := range map[string]string{"help": "", "other": "5"} {
			var rule string
			if err := db.QueryRow(ctx, `SELECT outbound_rule_id FROM calls WHERE id = ?`, id).Scan(&rule); err != nil {
				t.Fatal(err)
			}
			if rule != want {
				t.Errorf("call %s keeps the rule %q, want %q", id, rule, want)
			}
		}
	})
}
