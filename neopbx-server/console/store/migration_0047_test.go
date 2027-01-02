package store_test

import (
	"context"
	"database/sql"
	"strconv"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/console/store/storetest"
)

// Migration 0047_password_link_maker records the permission every password
// link was made with: none for a link the person asked for (no maker, an
// hour), account.create for the first link of a new account, account.edit
// for any other. A link of an admin without a recorded maker cannot be
// checked: it ends, with an audit entry when it was still open.
func TestMigration0047RecordsWhatEachLinkWasMadeWith(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		at := -1
		for i, m := range all {
			if m.Version == 47 && m.Name == "password_link_maker" {
				at = i
			}
		}
		if at < 0 {
			t.Fatalf("0047_password_link_maker not found in %s migrations", db.Dialect())
		}
		if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
			t.Fatalf("migrate to 0046: %v", err)
		}

		now := time.Now().UTC().Truncate(time.Millisecond)
		made := now.Add(-2 * time.Hour)
		tv := store.TimeValue
		ids := map[string]int64{}
		var nora, admin int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			account := func(name string, created time.Time) (int64, error) {
				return tx.Insert(ctx, `INSERT INTO accounts (username, password_hash, first_name, last_name, email, status, system_role, created_at, updated_at)
					VALUES (?, '', '', '', '', 'active', '', ?, ?)`, name, tv(created), tv(created))
			}
			var err error
			if admin, err = account("olivia", made.Add(-time.Hour)); err != nil {
				return err
			}
			if nora, err = account("nora", made); err != nil {
				return err
			}
			link := func(name string, by any, created time.Time, life time.Duration, used bool) error {
				var usedAt any
				if used {
					usedAt = tv(created.Add(time.Minute))
				}
				id, err := tx.Insert(ctx, `INSERT INTO password_links (token_hash, account_id, created_by, created_at, expires_at, used_at)
					VALUES (?, ?, ?, ?, ?, ?)`, name, nora, by, tv(created), tv(created.Add(life)), usedAt)
				ids[name] = id
				return err
			}
			for _, l := range []struct {
				name    string
				by      any
				created time.Time
				life    time.Duration
				used    bool
			}{
				{"first", admin, made, 72 * time.Hour, true},
				{"later", admin, made.Add(time.Minute), 72 * time.Hour, false},
				{"asked", nil, now.Add(-10 * time.Minute), time.Hour, false},
				{"asked-used", nil, made, time.Hour, true},
				{"no-maker-open", nil, made.Add(2 * time.Minute), 72 * time.Hour, false},
				{"no-maker-expired", nil, now.Add(-100 * time.Hour), 72 * time.Hour, false},
				{"no-maker-used", nil, made, 72 * time.Hour, true},
			} {
				if err := link(l.name, l.by, l.created, l.life, l.used); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}

		if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
			t.Fatalf("migrate to 0047: %v", err)
		}

		want := map[string]string{
			"first": "account.create", "later": "account.edit", "asked": "", "asked-used": "", "no-maker-used": "account.edit",
		}
		for name, id := range ids {
			var got string
			err := db.QueryRow(ctx, `SELECT maker_permission FROM password_links WHERE id = ?`, id).Scan(&got)
			w, kept := want[name]
			switch {
			case !kept && err == nil:
				t.Errorf("%s: an unused link of an admin without a maker is still there", name)
			case !kept && err != sql.ErrNoRows:
				t.Errorf("%s: %v", name, err)
			case kept && err != nil:
				t.Errorf("%s: %v", name, err)
			case kept && got != w:
				t.Errorf("%s: made with %q, want %q", name, got, w)
			}
		}

		rows, err := db.Query(ctx, `SELECT actor_id, via, target_type, target_id, details FROM audit_log WHERE action = 'account.password_link_ended'`)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for rows.Next() {
			var actor sql.NullInt64
			var via, typ, target, details string
			if err := rows.Scan(&actor, &via, &typ, &target, &details); err != nil {
				t.Fatal(err)
			}
			n++
			if actor.Valid || via != "system" || typ != "account" || target != strconv.FormatInt(nora, 10) || details != `{"reason":"no_maker"}` {
				t.Errorf("audit entry %v %s %s %s %s", actor, via, typ, target, details)
			}
		}
		rows.Close()
		if n != 1 {
			t.Errorf("%d audit entries, want one for the one open link without a maker", n)
		}
		// The entry reads back as a time like every other
		var when httpx.Time
		if err := db.QueryRow(ctx, `SELECT at FROM audit_log WHERE action = 'account.password_link_ended'`).Scan(&when); err != nil {
			t.Fatalf("the entry's time: %v", err)
		}
		if d := time.Since(when.Time); d < 0 || d > time.Minute {
			t.Errorf("the entry is from %s", when.Time)
		}

		// A raw insert without the column is an admin's link that needs a maker
		var def string
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			id, err := tx.Insert(ctx, `INSERT INTO password_links (token_hash, account_id, created_at, expires_at) VALUES ('raw', ?, ?, ?)`,
				nora, tv(now), tv(now.Add(time.Hour)))
			if err != nil {
				return err
			}
			return tx.QueryRow(ctx, `SELECT maker_permission FROM password_links WHERE id = ?`, id).Scan(&def)
		}); err != nil || def != "account.edit" {
			t.Errorf("default %q, %v", def, err)
		}
	})
}
