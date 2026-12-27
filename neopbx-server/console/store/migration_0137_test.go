package store_test

import (
	"database/sql"
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A bridge that let the other side call out before 0137 goes on with the
// limits it had, any other starts with three calls at once; and a webhook gets
// who made or changed it last from the event log.
func TestMigration0137KeepsBridgesWorkingAndFindsTheMakersOfWebhooks(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 137 })
		if at < 0 {
			t.Fatal("migration 0137 not found")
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
		for id, on := range map[int]int{1: 1, 2: 0} {
			exec(`INSERT INTO bridges (id, name, mode, outside_calls, created_at, updated_at) VALUES (?, ?, 'accept', ?, ?, ?)`, id, "b"+string(rune('0'+id)), on, now, now)
		}
		for id := 1; id <= 2; id++ {
			exec(`INSERT INTO webhooks (id, name, url, secret_sealed, created_at, updated_at) VALUES (?, 'hook', 'https://hook.example', 'x', ?, ?)`, id, now, now)
		}
		for i, action := range []string{"webhook.created", "webhook.updated", "webhook.tested"} {
			exec(`INSERT INTO audit_log (at, actor_id, via, action, target_type, target_id) VALUES (?, ?, 'session', ?, 'webhook', '1')`, now, 7+i, action)
		}
		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate 0137: %v", err)
		}
		for id, want := range map[int]int{1: 0, 2: 3} {
			var minutes, calls int
			if err := db.QueryRow(ctx, `SELECT outside_daily_minutes, outside_call_limit FROM bridges WHERE id = ?`, id).Scan(&minutes, &calls); err != nil || minutes != 0 || calls != want {
				t.Errorf("bridge %d: %d minutes, %d calls, %v; want 0 and %d", id, minutes, calls, err, want)
			}
		}
		for id, want := range map[int]sql.NullInt64{1: {Int64: 8, Valid: true}, 2: {}} {
			var by sql.NullInt64
			if err := db.QueryRow(ctx, `SELECT presence_by FROM webhooks WHERE id = ?`, id).Scan(&by); err != nil || by != want {
				t.Errorf("webhook %d: %+v, %v; want %+v", id, by, err, want)
			}
		}
	})
}
