package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0101 stores the company of the groups without a department on
// a server already in multi-company mode (#766): the creator's department,
// as switching the mode on does.
func TestMigration0101StoresGroupCompaniesWithTheModeOn(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		idx := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 101 })
		if idx < 0 {
			t.Fatalf("0101 not found in %s migrations", db.Dialect())
		}
		if _, err := db.MigrateWith(ctx, all[:idx]); err != nil {
			t.Fatal(err)
		}
		var dept, group int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			now := store.TimeValue(time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC))
			var err error
			if dept, err = tx.Insert(ctx, `INSERT INTO departments (name, published, created_at, updated_at) VALUES ('Sales 0101', 1, ?, ?)`, now, now); err != nil {
				return err
			}
			account, err := tx.Insert(ctx, `INSERT INTO accounts (username, email, created_at, updated_at) VALUES ('ana0101', 'ana0101@example.org', ?, ?)`, now, now)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, ?, 'user', ?)`, account, dept, now); err != nil {
				return err
			}
			if group, err = tx.Insert(ctx, `INSERT INTO chat_conversations (kind, title, created_by, state, created_at, updated_at)
				VALUES ('group', 'Launch', ?, 'open', ?, ?)`, account, now, now); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES ('accounts.multi_company', '1', ?)
				ON CONFLICT (key) DO UPDATE SET value = '1'`, now)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:idx+1]); err != nil {
			t.Fatal(err)
		}
		var company *int64
		if err := db.QueryRow(ctx, `SELECT company_id FROM chat_conversations WHERE id = ?`, group).Scan(&company); err != nil {
			t.Fatal(err)
		}
		if company == nil || *company != dept {
			t.Errorf("the group's company after 0101: %v, want %d", company, dept)
		}
	})
}
