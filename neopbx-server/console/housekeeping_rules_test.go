package console

import (
	"context"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/mail"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// Every housekeeping rule the console registers runs on the migrated
// schema: a rule naming a key the table lacks fails at every run and its
// rows stay forever (known browsers had no "id"). A browser one account
// stopped using is forgotten; the same browser of another account, still
// in use, stays.
func TestEveryHousekeepingRuleRunsOnTheSchema(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept := defaultDepartment(t, owner)
		s.addUser(owner, "mia", dept, "user")
		ctx := context.Background()
		now := s.clock.Now()
		old := now.Add(-mail.KnownBrowserLife - time.Hour)
		for _, row := range []struct {
			user string
			seen time.Time
		}{{"olivia", old}, {"mia", now}} {
			if _, err := db.Exec(ctx, `INSERT INTO known_browsers (account_id, browser_hash, first_seen_at, last_seen_at)
				SELECT id, 'same-browser', ?, ? FROM accounts WHERE username = ?`, store.TimeValue(old), store.TimeValue(row.seen), row.user); err != nil {
				t.Fatal(err)
			}
		}
		house := s.srv.Deps().Housekeeping
		if len(house.Rules()) == 0 {
			t.Fatal("no housekeeping rules registered")
		}
		if _, err := house.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		var left string
		if err := db.QueryRow(ctx, `SELECT a.username FROM known_browsers k JOIN accounts a ON a.id = k.account_id`).Scan(&left); err != nil || left != "mia" {
			t.Fatalf("known browsers left: %q, %v; want only mia's", left, err)
		}
	})
}
