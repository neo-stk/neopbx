package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0096 moves a contact's SMS opt-out to the pair of our number
// and the person's number (#2231): every number the contact had a
// conversation on keeps it, with the earliest time when two departments'
// contacts of one person opted out; a contact with no SMS conversation
// left keeps it for every SMS number of its department; and a contact who
// did not opt out gives no row.
func TestMigration0096KeepsEveryOptOutPerNumber(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		idx := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 96 })
		if idx < 0 {
			t.Fatalf("0096 not found in %s migrations", db.Dialect())
		}
		if _, err := db.MigrateWith(ctx, all[:idx]); err != nil {
			t.Fatal(err)
		}
		early := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
		late := early.Add(48 * time.Hour)
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			now := store.TimeValue(early)
			main, err := tx.Insert(ctx, `INSERT INTO departments (name, published, created_at, updated_at) VALUES ('Sales 0096', 1, ?, ?)`, now, now)
			if err != nil {
				return err
			}
			support, err := tx.Insert(ctx, `INSERT INTO departments (name, published, created_at, updated_at) VALUES ('Support 0096', 1, ?, ?)`, now, now)
			if err != nil {
				return err
			}
			contact := func(dept int64, address string, out *time.Time, numbers ...string) error {
				var at any
				if out != nil {
					at = store.TimeValue(*out)
				}
				id, err := tx.Insert(ctx, `INSERT INTO chat_contacts (department_id, channel, address, opted_out_at, created_at, updated_at)
					VALUES (?, 'sms', ?, ?, ?, ?)`, dept, address, at, now, now)
				if err != nil {
					return err
				}
				for _, n := range numbers {
					if _, err := tx.Insert(ctx, `INSERT INTO chat_conversations (kind, department_id, channel, channel_address, contact_id, state,
						created_at, updated_at) VALUES ('external', ?, 'sms', ?, ?, 'closed', ?, ?)`, dept, n, id, now, now); err != nil {
						return err
					}
				}
				return nil
			}
			if err := contact(main, "+493023125901", &late, "+493023125005", "+493023125005", "+493023125006"); err != nil {
				return err
			}
			if err := contact(support, "+493023125901", &early, "+493023125005"); err != nil {
				return err
			}
			if err := contact(main, "+493023125902", nil, "+493023125005"); err != nil {
				return err
			}
			// Support has two SMS numbers; its contact who opted out has no
			// conversation left (retention removed them).
			trunk, err := tx.Insert(ctx, `INSERT INTO trunks (name, created_at, updated_at) VALUES ('Trunk 0096', ?, ?)`, now, now)
			if err != nil {
				return err
			}
			for _, number := range []string{"+493023125007", "+493023125008"} {
				did, err := tx.Insert(ctx, `INSERT INTO dids (number, trunk_id, department_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
					number, trunk, support, now, now)
				if err != nil {
					return err
				}
				if _, err := tx.Insert(ctx, `INSERT INTO chat_sms_numbers (did_id, department_id, created_at, updated_at) VALUES (?, ?, ?, ?)`,
					did, support, now, now); err != nil {
					return err
				}
			}
			return contact(support, "+493023125903", &early)
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:idx+1]); err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(ctx, `SELECT number, address, opted_out_at FROM chat_sms_opt_outs ORDER BY number, address`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var got []string
		for rows.Next() {
			var number, address string
			var at httpx.Time
			if err := rows.Scan(&number, &address, &at); err != nil {
				t.Fatal(err)
			}
			got = append(got, number+" "+address+" "+at.Time.UTC().Format(time.RFC3339))
		}
		want := []string{"+493023125005 +493023125901 2026-12-01T09:00:00Z", "+493023125006 +493023125901 2026-12-03T09:00:00Z",
			"+493023125007 +493023125903 2026-12-01T09:00:00Z", "+493023125008 +493023125903 2026-12-01T09:00:00Z"}
		if !slices.Equal(got, want) {
			t.Errorf("opt-outs\n got %q\nwant %q", got, want)
		}
	})
}
