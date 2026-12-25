package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0138 (#3188) leaves every extension with the server's setting and
// switches other numbers on for the lines of the two products whose provider
// always takes them, and for no other line.
func TestMigration0138SwitchesOnlyTheTwoProductsOn(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:137]); err != nil {
			t.Fatal(err)
		}
		now := store.TimeValue(time.Now().UTC())
		for _, template := range []string{"generic", "htp-business-flex-pure", "htp-business-flex-smart", "colt-sip-trunking"} {
			if _, err := db.Exec(ctx, `INSERT INTO trunks (name, template_id, created_at, updated_at) VALUES (?, ?, ?, ?)`, template, template, now, now); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(ctx, `INSERT INTO extensions (number, name, department_id, created_at, updated_at) SELECT '201', 'Uma', MIN(id), ?, ? FROM departments`, now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:138]); err != nil {
			t.Fatal(err)
		}
		for template, want := range map[string]int{"generic": 0, "htp-business-flex-pure": 1, "htp-business-flex-smart": 1, "colt-sip-trunking": 0} {
			var on int
			if err := db.QueryRow(ctx, `SELECT foreign_numbers FROM trunks WHERE template_id = ?`, template).Scan(&on); err != nil || on != want {
				t.Errorf("%s has it %d, %v; want %d", template, on, err, want)
			}
		}
		var shown string
		if err := db.QueryRow(ctx, `SELECT forwarded_caller FROM extensions`).Scan(&shown); err != nil || shown != "server" {
			t.Errorf("the extension has %q, %v", shown, err)
		}
	})
}
