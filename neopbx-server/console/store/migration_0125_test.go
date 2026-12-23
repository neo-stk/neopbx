package store_test

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Messages recorded under the recordings' setting take the messages' 30 days,
// also those kept for ever; a rule's own days stay, but none goes before 30
// days, and no other recording changes (#2827).
func TestMigration0125GivesMessagesTheirRetention(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 125 })
		if at < 0 {
			t.Fatal("migration 0125 not found")
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatal(err)
		}
		// 25 October 2026 has 25 hours in much of Europe
		start := time.Date(2026, 10, 20, 9, 30, 0, 123e6, time.UTC)
		for _, days := range []int{0, 7, 200} {
			if _, err := db.Exec(ctx, `INSERT INTO recording_rules (name, applies_to, mode, retention_days, created_at, updated_at) VALUES ('r', 'server', 'always', ?, ?, ?)`,
				days, store.TimeValue(start), store.TimeValue(start)); err != nil {
				t.Fatal(err)
			}
		}
		cases := []struct {
			id, reason string
			days, want int // 0 is for ever
		}{
			{"setting", "call_flow_message", 90, 30}, {"forever", "call_flow_message", 0, 30}, {"rule", "call_flow_message", 200, 200},
			{"short", "call_flow_message", 7, 30}, {"call", "rule", 90, 90}, {"kept", "rule", 0, 0}, {"gone soon", "rule", 7, 7},
		}
		for _, c := range cases {
			var keep any
			if c.days > 0 {
				keep = store.TimeValue(start.AddDate(0, 0, c.days))
			}
			if _, err := db.Exec(ctx, `INSERT INTO recordings (id, call_id, reason, started_at, state, keep_until, created_at) VALUES (?, 'c', ?, ?, 'ready', ?, ?)`,
				c.id, c.reason, store.TimeValue(start), keep, store.TimeValue(start)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			var keep httpx.Time
			if err := db.QueryRow(ctx, `SELECT keep_until FROM recordings WHERE id = ?`, c.id).Scan(&keep); err != nil {
				t.Fatal(err)
			}
			var want time.Time
			if c.want > 0 {
				want = start.AddDate(0, 0, c.want)
			}
			if !keep.Time.Equal(want) {
				t.Errorf("%s: kept until %v, want %v", c.id, keep.Time, want)
			}
		}
		if db.Dialect() == store.SQLite {
			// Compared as text by the clean-up
			var raw string
			if err := db.QueryRow(ctx, `SELECT CAST(keep_until AS TEXT) FROM recordings WHERE id = 'setting'`).Scan(&raw); err != nil || raw != httpx.ISOTime(start.AddDate(0, 0, 30)) {
				t.Errorf("written as %q (%v)", raw, err)
			}
		}
	})
}
