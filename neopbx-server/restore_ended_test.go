package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// After a restore of this server's own backup, what ended here since stays
// ended: revoked API tokens, disabled and deleted accounts, removed passkeys. An
// owner can always sign in, and so can whoever asked for the restore. With
// another server's backup only the tokens count, which no two servers share.
func TestARestoreKeepsWhatEndedHere(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		day := func(n int) any { return store.TimeValue(time.Date(2026, 12, n, 9, 0, 0, 0, time.UTC)) }
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := db.Exec(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		ids := map[string]int64{}
		for i, a := range []struct{ name, role string }{{"olivia", "owner"}, {"otto", "owner"}, {"mia", ""}, {"ben", ""}, {"nora", ""}} {
			id, err := db.Insert(ctx, `INSERT INTO accounts (username, system_role, password_hash, created_at, updated_at) VALUES (?, ?, 'x', ?, ?)`, a.name, a.role, day(1+i), day(1))
			if err != nil {
				t.Fatal(err)
			}
			ids[a.name] = id
		}
		for _, name := range []string{"revoked", "live"} {
			exec(`INSERT INTO api_tokens (public_id, token_hash, account_id, name, created_at) VALUES (?, ?, ?, ?, ?)`, name, "hash-"+name, ids["nora"], name, day(6))
		}
		for _, name := range []string{"lost", "kept"} {
			exec(`INSERT INTO passkeys (account_id, credential_id, rp_id, name, record, created_at) VALUES (?, ?, 'x', ?, '{}', ?)`, ids["nora"], name, name, day(6))
		}
		if err := auditlog.Write(ctx, db, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "account.created"}); err != nil {
			t.Fatal(err)
		}

		// here is what this server knows at the restore; back puts the backup in
		exec(`UPDATE api_tokens SET revoked_at = ? WHERE name = 'revoked'`, day(8))
		exec(`UPDATE accounts SET status = 'disabled', disabled_at = ? WHERE username IN ('mia', 'olivia', 'otto')`, day(8))
		exec(`UPDATE accounts SET directory_disabled_at = ?, directory_disabled_reason = 'gone' WHERE username = 'mia'`, day(8))
		exec(`DELETE FROM passkeys WHERE name = 'lost'`)
		here, err := backup.ReadEnded(ctx, db, time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		delete(here.Accounts, ids["ben"])
		back := func() {
			t.Helper()
			exec(`UPDATE api_tokens SET revoked_at = NULL`)
			exec(`UPDATE accounts SET status = 'active', directory_disabled_at = NULL, directory_disabled_reason = ''`)
			exec(`DELETE FROM passkeys WHERE name = 'lost'`)
			exec(`INSERT INTO passkeys (account_id, credential_id, rp_id, name, record, created_at) VALUES (?, 'lost', 'x', 'lost', '{}', ?)`, ids["nora"], day(6))
		}
		list := func(query string) (out []string) {
			t.Helper()
			rows, err := db.Query(ctx, query)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			for rows.Next() {
				var s string
				if err := rows.Scan(&s); err != nil {
					t.Fatal(err)
				}
				out = append(out, s)
			}
			return out
		}
		check := func(what string, by int64, name string, disabled, open []string, passkeys int) {
			t.Helper()
			back()
			got, err := carryEnded(ctx, db, here, by, name, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			details := map[string]any{}
			got.audit(details)
			if d := auditlog.Redact(details); d["stays_ended"] != fmt.Sprintf("API tokens: 1, passkeys: %d", passkeys) || d["earlier_state"] != (passkeys > 0) {
				t.Errorf("%s: the audit log says %v", what, d)
			}
			if off := list(`SELECT username FROM accounts WHERE status = 'disabled' ORDER BY id`); !slices.Equal(off, disabled) || !slices.Equal(got.open, open) {
				t.Errorf("%s: disabled %v, want %v; left on %v, want %v", what, off, disabled, got.open, open)
			}
			if live := list(`SELECT name FROM api_tokens WHERE revoked_at IS NULL`); !slices.Equal(live, []string{"live"}) || got.tokens != 1 {
				t.Errorf("%s: the live tokens %v, %d revoked", what, live, got.tokens)
			}
			if left := list(`SELECT name FROM passkeys`); len(left) != 2-passkeys || !slices.Contains(left, "kept") || got.passkeys != passkeys {
				t.Errorf("%s: the passkeys %v, %d removed", what, left, got.passkeys)
			}
		}
		// Both owners were off here: the last one stays on
		check("this server's backup", 0, "root", []string{"olivia", "mia", "ben"}, []string{"otto"}, 1)
		// The directory's check enables again whom it had disabled
		if marked := list(`SELECT username || ' ' || directory_disabled_reason FROM accounts WHERE directory_disabled_at IS NOT NULL`); !slices.Equal(marked, []string{"mia gone"}) {
			t.Errorf("disabled by the directory: %v", marked)
		}
		check("asked for by an owner", ids["olivia"], "olivia", []string{"otto", "mia", "ben"}, []string{"olivia"}, 1)
		// Without the passkeys the accounts are still carried over, and no passkey counts as removed
		here.PasskeysUnread = true
		back()
		if got, err := carryEnded(ctx, db, here, 0, "root", time.Now()); err != nil || !got.earlier || got.passkeys != 0 || !slices.Equal(got.deleted, []string{"ben"}) {
			t.Errorf("passkeys that could not be read: %+v %v", got, err)
		}
		here.PasskeysUnread = false
		// And without the accounts the removed passkey stays removed
		all := here.Accounts
		here.Accounts, here.Unread = map[int64]backup.EndedAccount{}, []string{backup.PartAccounts}
		back()
		got, err := carryEnded(ctx, db, here, 0, "root", time.Now())
		if err != nil || !got.earlier || got.passkeys != 1 || got.tokens != 1 || len(got.disabled)+len(got.deleted) != 0 || !slices.Equal(got.notCompared, []string{"accounts"}) {
			t.Errorf("accounts that could not be read: %+v %v", got, err)
		}
		if left := list(`SELECT name FROM passkeys`); !slices.Equal(left, []string{"kept"}) {
			t.Errorf("the passkeys without the accounts: %v", left)
		}
		here.Accounts = all
		// Each part that is missing is named. Without the audit log nobody knows
		// what was deleted, unless what was read of it is enough
		marks := here.Marks
		for _, c := range []struct {
			unread string
			marks  []backup.AuditMark
			want   []string
		}{
			{backup.PartTokens, marks, []string{"api_tokens"}},
			{backup.PartPasskeys, marks, []string{"passkeys"}},
			{backup.PartAuditLog, nil, []string{"accounts", "passkeys"}},
			{backup.PartAuditLog, marks, nil},
		} {
			back()
			here.Unread, here.Marks = []string{c.unread}, c.marks
			if got, err := carryEnded(ctx, db, here, 0, "root", time.Now()); err != nil || !slices.Equal(got.notCompared, c.want) {
				t.Errorf("%s unread, %d entries of the log: %v %v, want %v", c.unread, len(c.marks), got.notCompared, err, c.want)
			}
		}
		here.Unread, here.Marks = nil, marks
		// The ids are the same, the log is not
		for i := range here.Marks {
			here.Marks[i].At = here.Marks[i].At.Add(-time.Hour)
		}
		check("another server's backup", 0, "root", nil, nil, 0)
		// Disabled after everything the backup knows, whatever its log
		mia := here.Accounts[ids["mia"]]
		mia.DisabledAt = time.Now().Add(time.Hour)
		here.Accounts[ids["mia"]] = mia
		check("a backup from before it, without a common log", 0, "root", []string{"mia"}, nil, 0)
	})
}

// The managers' way back from an update puts an older database in place. The
// newer server notes before what has ended, and afterwards ends the sign-ins of
// the older one and what has ended since, without migrating it.
func TestTheWayBackFromAnUpdateEndsTheSignIns(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("NEOPBX_DATA_DIR", dir)
	t.Setenv("NEOPBX_DATABASE_URL", "")
	t.Setenv("NEOPBX_ENV_FILE", "")
	place := filepath.Join(dir, "neopbx.db")
	open := func() *store.DB {
		t.Helper()
		db, err := store.OpenSQLite(place)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	now := store.TimeValue(time.Now().Add(-48 * time.Hour))
	db := open()
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO accounts (username, system_role, password_hash, created_at, updated_at) VALUES ('olivia', 'owner', 'x', ?, ?), ('mia', '', 'x', ?, ?)`, now, now, now, now)
	exec(`INSERT INTO password_links (token_hash, account_id, created_at, expires_at) VALUES ('h', 2, ?, ?)`, now, now)
	exec(`INSERT INTO api_tokens (public_id, token_hash, account_id, name, created_at) VALUES ('p', 'h', 1, 'script', ?)`, now)
	write := func(action string, actor auditlog.Actor) {
		t.Helper()
		if err := auditlog.Write(ctx, db, actor, auditlog.Entry{Action: action, TargetType: "server"}); err != nil {
			t.Fatal(err)
		}
	}
	write("account.created", auditlog.Actor{Via: auditlog.ViaSystem})
	kept := filepath.Join(dir, "kept.db")
	exec(`VACUUM INTO '` + filepath.ToSlash(kept) + `'`)

	exec(`UPDATE accounts SET status = 'disabled' WHERE username = 'mia'`)
	exec(`UPDATE api_tokens SET revoked_at = ?`, now)
	write("update.go_back_requested", auditlog.Actor{ID: 1, Name: "olivia", Via: auditlog.ViaSession})
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	step := func(args ...string) {
		t.Helper()
		var out, errOut bytes.Buffer
		if code := runWayBack(args, &out, &errOut); code != exitOK {
			t.Fatalf("%v: %d %s", args, code, errOut.String())
		}
	}
	step("before", "--run", "earlier", "--kept-at", time.Now().UTC().Format(time.RFC3339))
	if e, err := backup.TakeNoted(dir, "this"); e != nil || err == nil {
		t.Errorf("the note of another run: %v %v", e, err)
	}
	step("before", "--run", "this", "--kept-at", time.Now().UTC().Format(time.RFC3339))
	// The Docker manager restores the backup in between, which leaves its own
	// note and result for the next start
	restore := filepath.Join(dir, "restore")
	for name, text := range map[string]string{
		"ended.json":        `{"revoked_tokens":{"h":"2026-12-08T09:00:00Z"}}`,
		"last.json.pending": `{"backup":{"id":"b1","product_version":"1.5.0"}}`,
	} {
		if err := os.WriteFile(filepath.Join(restore, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(kept, place); err != nil {
		t.Fatal(err)
	}
	step("after", "--run", "this")
	db = open()
	defer db.Close()
	if res := afterRestore(ctx, &config.Config{DataDir: dir}, db); res == nil {
		t.Fatal("the start did not finish the restore")
	}
	var restored string
	if err := db.QueryRow(ctx, `SELECT details FROM audit_log WHERE action = 'backup.restored'`).Scan(&restored); err != nil {
		t.Fatal(err)
	}
	// The entry of the way back says it already
	if strings.Contains(restored, "earlier_state") {
		t.Errorf("the entry of the restore: %s", restored)
	}
	var links, live int
	var mia, by, details string
	if err := db.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM password_links), (SELECT COUNT(*) FROM api_tokens WHERE revoked_at IS NULL),
		(SELECT status FROM accounts WHERE username = 'mia'), actor_name, details FROM audit_log WHERE action = 'update.go_back_requested'`).Scan(&links, &live, &mia, &by, &details); err != nil {
		t.Fatal(err)
	}
	if links != 0 || live != 0 || mia != "disabled" || by != "olivia" {
		t.Errorf("%d links, %d live tokens, mia %s, by %q %s", links, live, mia, by, details)
	}
}

// What the start does with a note: a result that does not read still ends the
// sign-ins and what had ended here, and a standby's take-over uses none. Either
// way it is gone afterwards.
func TestTheStartTakesTheNoteOfWhatEndedWithAnyResult(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		now := store.TimeValue(time.Now())
		id, err := db.Insert(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('nora', ?, ?)`, now, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name, result, live string
			named              bool
		}{
			{"a take-over", `{"take_over":{"why":"manual"}}`, "1", false},
			{"a result that does not read", `{"backup":`, "0", false},
			{"a restore", `{"backup":{"id":"b1"}}`, "0", true},
		} {
			for _, q := range []string{`DELETE FROM api_tokens`, `DELETE FROM password_links`} {
				if _, err := db.Exec(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.Exec(ctx, `INSERT INTO api_tokens (public_id, token_hash, account_id, name, created_at) VALUES ('p', 'h', ?, 'n', ?)`, id, now); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ctx, `INSERT INTO password_links (token_hash, account_id, created_at, expires_at) VALUES ('l', ?, ?, ?)`, id, now, now); err != nil {
				t.Fatal(err)
			}
			dataDir := t.TempDir()
			dir := filepath.Join(dataDir, "restore")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			for name, text := range map[string]string{"last.json.pending": tc.result, "ended.json": `{"revoked_tokens":{"h":"2026-12-08T09:00:00Z"},"unread":["accounts","passkeys"]}`} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if res := afterRestore(ctx, &config.Config{DataDir: dataDir}, db); res == nil {
				t.Errorf("%s: no restore to finish", tc.name)
			}
			var live, links string
			if err := db.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM api_tokens WHERE revoked_at IS NULL), (SELECT COUNT(*) FROM password_links)`).Scan(&live, &links); err != nil || live != tc.live || links != "0" {
				t.Errorf("%s: %s live tokens, want %s; %s open links; %v", tc.name, live, tc.live, links, err)
			}
			if _, err := os.Stat(filepath.Join(dir, "ended.json")); err == nil {
				t.Errorf("%s: the note is still there", tc.name)
			}
			// What could not be compared stands in the audit log and in the result, which the page shows
			var details string
			if err := db.QueryRow(ctx, `SELECT details FROM audit_log WHERE action = 'backup.restored' ORDER BY id DESC LIMIT 1`).Scan(&details); err != nil {
				t.Fatal(err)
			}
			last := backup.LastResult(dataDir)
			if tc.named && (!strings.Contains(details, `"not_compared":["accounts","passkeys"]`) || last == nil || !slices.Equal(last.NotCompared, []string{"accounts", "passkeys"})) {
				t.Errorf("%s: the audit log has %s, the result %+v", tc.name, details, last)
			}
			if res := afterRestore(ctx, &config.Config{DataDir: dataDir}, db); res != nil {
				t.Errorf("%s: finished twice", tc.name)
			}
		}
	})
}
