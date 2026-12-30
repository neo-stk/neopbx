package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// crashAt runs Apply and stops it like a crash at the step.
func crashAt(t *testing.T, in *install, step string) {
	t.Helper()
	failpoint = func(s string) error {
		if s == step {
			panic("crash at " + step)
		}
		return nil
	}
	defer func() { failpoint = nil }()
	crashed := false
	func() {
		defer func() { crashed = recover() != nil }()
		_, _ = Apply(context.Background(), in.env)
	}()
	if !crashed {
		t.Fatalf("Apply did not reach %q", step)
	}
}

// leftovers are the restore's copies left in the install.
func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && (strings.HasSuffix(path, stagedSuffix) || strings.HasSuffix(path, oldSuffix)) {
			out = append(out, path)
		}
		return nil
	})
	return out
}

// backupWithCustomFiles makes a backup of an install with a custom
// Asterisk file and timezone Europe/Berlin.
func backupWithCustomFiles(t *testing.T, dialect string) string {
	t.Helper()
	a := newInstall(t, dialect)
	a.setConfig("timezone", "Europe/Berlin")
	writeFile(t, filepath.Join(a.dir, "etc/custom/extra.conf"), "from a\n")
	info, err := Create(context.Background(), a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	return info.Path
}

// An install without custom Asterisk files: a crash right after the
// backup's folder was moved into place, before the plan said so, is rolled
// back at the next start, and the folder goes with it (#1657).
func TestACrashRightAfterAFolderMovedInIsRolledBack(t *testing.T) {
	eachDialect(t, func(t *testing.T, dialect string) {
		path := backupWithCustomFiles(t, dialect)
		b := newInstall(t, dialect)
		b.setConfig("timezone", "UTC")
		if err := os.RemoveAll(filepath.Join(b.dir, "etc/custom")); err != nil {
			t.Fatal(err)
		}
		secretB := b.read("data/secret")
		prepared(t, b, path)
		crashAt(t, b, "moved asterisk_custom")
		if _, err := os.Stat(filepath.Join(b.dir, "etc/custom/extra.conf")); err != nil {
			t.Fatal("the test did not stop after the folder was moved in")
		}
		if _, err := Apply(context.Background(), b.env); !errors.Is(err, ErrInterrupted) {
			t.Fatalf("the next start: %v", err)
		}
		// And the start after that finds nothing left to do
		if res, err := Apply(context.Background(), b.env); res != nil || err != nil {
			t.Fatalf("the start after: %v %v", res, err)
		}
		b.open()
		if _, err := os.Stat(filepath.Join(b.dir, "etc/custom")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the backup's custom folder is left beside the install's database: %v", err)
		}
		if b.read("data/secret") != secretB || b.config("timezone") != "UTC" {
			t.Errorf("after the rollback: secret %v, timezone %q", b.read("data/secret") == secretB, b.config("timezone"))
		}
		if left := leftovers(t, b.dir); len(left) > 0 {
			t.Errorf("copies left: %v", left)
		}
		if p, _ := Pending(b.cfg().DataDir); p != nil {
			t.Errorf("a plan is left: %+v", p)
		}
	})
}

// A crash during the rollback itself, just after a part was put back,
// does not lose that part at the next start: the rollback resumes from the
// files on disk (#1657).
func TestACrashDuringTheRollbackResumes(t *testing.T) {
	eachDialect(t, func(t *testing.T, dialect string) {
		path := backupWithCustomFiles(t, dialect)
		b := newInstall(t, dialect)
		b.setConfig("timezone", "UTC")
		writeFile(t, filepath.Join(b.dir, "etc/custom/extra.conf"), "from b\n")
		secretB := b.read("data/secret")
		prepared(t, b, path)
		crashAt(t, b, "moved asterisk_custom")
		// The next start rolls back and crashes once the secret is back
		crashAt(t, b, "rolled back secret")
		if b.read("data/secret") != secretB {
			t.Fatal("the test did not stop after the secret was put back")
		}
		if _, err := Apply(context.Background(), b.env); !errors.Is(err, ErrInterrupted) {
			t.Fatalf("the start after the second crash: %v", err)
		}
		if res, err := Apply(context.Background(), b.env); res != nil || err != nil {
			t.Fatalf("the start after: %v %v", res, err)
		}
		b.open()
		if b.read("data/secret") != secretB || b.read("etc/custom/extra.conf") != "from b\n" || b.config("timezone") != "UTC" {
			t.Errorf("after the resumed rollback: secret %v, custom %q, timezone %q",
				b.read("data/secret") == secretB, b.read("etc/custom/extra.conf"), b.config("timezone"))
		}
		if left := leftovers(t, b.dir); len(left) > 0 {
			t.Errorf("copies left: %v", left)
		}
		if p, _ := Pending(b.cfg().DataDir); p != nil {
			t.Errorf("a plan is left: %+v", p)
		}
	})
}

// A rollback that cannot finish keeps the plan and both sets of files and
// stops the start; once the cause is gone, the next start finishes it.
func TestARollbackThatCannotFinishKeepsThePlan(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the folder's permissions")
	}
	path := backupWithCustomFiles(t, "sqlite")
	b := newInstall(t, "sqlite")
	b.setConfig("timezone", "UTC")
	etc := filepath.Join(b.dir, "etc")
	if err := os.RemoveAll(filepath.Join(etc, "custom")); err != nil {
		t.Fatal(err)
	}
	prepared(t, b, path)
	crashAt(t, b, "moved asterisk_custom")
	if err := os.Chmod(etc, 0o500); err != nil {
		t.Fatal(err)
	}
	_, err := Apply(context.Background(), b.env)
	if err == nil || errors.Is(err, ErrInterrupted) {
		t.Fatalf("a rollback that cannot remove the folder: %v", err)
	}
	if p, _ := Pending(b.cfg().DataDir); p == nil {
		t.Error("the plan is gone although the rollback did not finish")
	}
	if err := os.Chmod(etc, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(context.Background(), b.env); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("the start once the folder can be changed: %v", err)
	}
	b.open()
	if _, err := os.Stat(filepath.Join(etc, "custom")); !errors.Is(err, fs.ErrNotExist) || b.config("timezone") != "UTC" {
		t.Errorf("after the second try: custom %v, timezone %q", err, b.config("timezone"))
	}
	if left := leftovers(t, b.dir); len(left) > 0 {
		t.Errorf("copies left: %v", left)
	}
}

// A rollback that is stopped, and stopped again at the next start, leaves
// what the swap never reached alone, every time.
func TestARollbackStoppedTwiceKeepsWhatTheSwapNeverReached(t *testing.T) {
	eachDialect(t, func(t *testing.T, dialect string) {
		path := backupWithCustomFiles(t, dialect)
		b := newInstall(t, dialect)
		b.setConfig("timezone", "UTC")
		custom := filepath.Join(b.dir, "etc/custom")
		writeFile(t, filepath.Join(custom, "live.conf"), "from b\n")
		secretB := b.read("data/secret")
		// Before the other parts: the database on SQLite, else the secret
		first := "secret"
		if dialect == "sqlite" {
			first = "database"
		}
		prepared(t, b, path)
		crashAt(t, b, "moved "+first)
		crashAt(t, b, "rolled back "+first)
		// The plan is done with, its copies are not gone yet
		crashAt(t, b, "rolled back")
		if len(leftovers(t, b.dir)) == 0 {
			t.Error("the test did not stop before the copies were removed")
		}
		if _, err := Apply(t.Context(), b.env); !errors.Is(err, ErrInterrupted) {
			t.Fatalf("the start after the third stop: %v", err)
		}
		if a := LastAttempt(b.cfg().DataDir); a == nil || a.Outcome != "rolled_back" || a.Code != "restore_interrupted" {
			t.Errorf("how the restore ended: %+v", a)
		}
		if res, err := Apply(t.Context(), b.env); res != nil || err != nil {
			t.Fatalf("the start after: %v %v", res, err)
		}
		b.open()
		if b.read("data/secret") != secretB || b.read("etc/custom/live.conf") != "from b\n" || b.config("timezone") != "UTC" {
			t.Errorf("after the rollback: secret %v, timezone %q", b.read("data/secret") == secretB, b.config("timezone"))
		}
		if left := leftovers(t, b.dir); len(left) > 0 {
			t.Errorf("copies left: %v", left)
		}
	})
}

// Release 1.3.0 removed the staged copies while it rolled back. Its plan,
// finished by this version, does not cost the parts they belong to.
func TestARollbackThatRelease130StartedKeepsTheFiles(t *testing.T) {
	for _, stop := range []string{"moved database", "swap secret", "swap asterisk_custom"} {
		t.Run(stop, func(t *testing.T) {
			path := backupWithCustomFiles(t, "sqlite")
			b := newInstall(t, "sqlite")
			b.setConfig("timezone", "UTC")
			writeFile(t, filepath.Join(b.dir, "etc/custom/live.conf"), "from b\n")
			secretB := b.read("data/secret")
			prepared(t, b, path)
			crashAt(t, b, stop)
			p, err := Pending(b.cfg().DataDir)
			if err != nil || p == nil {
				t.Fatal(p, err)
			}
			p.Revision = 0
			if err := writePlan(b.cfg().DataDir, p); err != nil {
				t.Fatal(err)
			}
			for _, pt := range p.Parts {
				if err := os.RemoveAll(pt.staged()); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Apply(t.Context(), b.env); !errors.Is(err, ErrInterrupted) {
				t.Fatalf("the start with this version: %v", err)
			}
			b.open()
			if b.read("data/secret") != secretB || b.read("etc/custom/live.conf") != "from b\n" || b.config("timezone") != "UTC" {
				t.Errorf("after the rollback: secret %v, timezone %q", b.read("data/secret") == secretB, b.config("timezone"))
			}
		})
	}
}

// Once the rollback is done, its copies are removed. A stop in the middle of
// that leaves the next start only copies to remove: it does not take a file
// whose staged copy is gone for one the restore made.
func TestARestoreStoppedWhileItsCopiesAreRemovedKeepsTheFiles(t *testing.T) {
	eachDialect(t, func(t *testing.T, dialect string) {
		path := backupWithCustomFiles(t, dialect)
		b := newInstall(t, dialect)
		b.setConfig("timezone", "UTC")
		writeFile(t, filepath.Join(b.dir, "etc/custom/live.conf"), "from b\n")
		secretB := b.read("data/secret")
		prepared(t, b, path)
		// The swap never reached the custom folder
		crashAt(t, b, "swap asterisk_custom")
		crashAt(t, b, "cleaned asterisk_custom")
		if _, err := Apply(t.Context(), b.env); !errors.Is(err, ErrInterrupted) {
			t.Fatalf("the start after it: %v", err)
		}
		b.open()
		if raw, err := os.ReadFile(filepath.Join(b.dir, "etc/custom/live.conf")); err != nil || string(raw) != "from b\n" {
			t.Errorf("the custom folder: %q, %v", raw, err)
		}
		if b.read("data/secret") != secretB || b.config("timezone") != "UTC" {
			t.Errorf("secret %v, timezone %q", b.read("data/secret") == secretB, b.config("timezone"))
		}
		if left := leftovers(t, b.dir); len(left) > 0 {
			t.Errorf("copies left: %v", left)
		}
	})
}

// Right before the swap the restore keeps what the database it replaces knows of
// revoked and disabled access, once, for the start that finishes it.
func TestARestoreKeepsWhatTheDatabaseBeforeKnew(t *testing.T) {
	eachDialect(t, func(t *testing.T, dialect string) {
		path := backupWithCustomFiles(t, dialect)
		b := newInstall(t, dialect)
		now := store.TimeValue(time.Now())
		id, err := b.env.Store.Insert(context.Background(), `INSERT INTO accounts (username, status, created_at, updated_at) VALUES ('mia', 'disabled', ?, ?)`, now, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.env.Store.Exec(context.Background(), `INSERT INTO api_tokens (public_id, token_hash, account_id, name, created_at, revoked_at) VALUES ('p', 'h', ?, 'n', ?, ?)`, id, now, now); err != nil {
			t.Fatal(err)
		}
		prepared(t, b, path)
		if _, err := Apply(context.Background(), b.env); err != nil {
			t.Fatal(err)
		}
		e, err := TakeEnded(b.cfg().DataDir)
		if err != nil || e == nil || !e.Accounts[id].Disabled || e.RevokedTokens["h"].IsZero() {
			t.Fatalf("kept %+v %v", e, err)
		}
		if e, err := TakeEnded(b.cfg().DataDir); e != nil || err != nil {
			t.Errorf("kept twice: %+v %v", e, err)
		}
	})
}

// A restore that is rolled back leaves nothing of what the database knew of ended
// access, also when the start stops right after the rollback.
func TestARolledBackRestoreForgetsWhatTheDatabaseKnew(t *testing.T) {
	path := backupWithCustomFiles(t, "sqlite")
	for name, stops := range map[string][]string{"at once": {"moved database"}, "after another stop": {"moved database", "rolled back"}} {
		t.Run(name, func(t *testing.T) {
			b := newInstall(t, "sqlite")
			prepared(t, b, path)
			ended := filepath.Join(restoreDir(b.cfg().DataDir), endedFile)
			for i, stop := range stops {
				crashAt(t, b, stop)
				if i == 0 && !present(ended) {
					t.Fatal("the restore kept nothing")
				}
			}
			if _, err := Apply(t.Context(), b.env); !errors.Is(err, ErrInterrupted) {
				t.Fatal(err)
			}
			if present(ended) {
				t.Error("what the database knew is still there")
			}
		})
	}
}

// Two restores before the server has started again: the note of what had ended
// here is the first one's until a start takes it, whichever backup is the older
// one. The first restore's result waits for that start too, unless the second
// one takes its place.
func TestASecondRestoreBeforeTheStartKeepsWhatEndedHere(t *testing.T) {
	stop := errors.New("stopped")
	for _, second := range []struct{ name, step string }{{"commits", ""}, {"is rolled back", "moved "}, {"cannot begin", "write swapping plan"}} {
		for _, order := range []struct {
			name string
			of   [2]int
		}{{"an older backup, then a newer one", [2]int{0, 1}}, {"a newer backup, then an older one", [2]int{1, 0}}} {
			t.Run(order.name+" that "+second.name, func(t *testing.T) {
				eachDialect(t, func(t *testing.T, dialect string) {
					b := newInstall(t, dialect)
					ctx := t.Context()
					exec := func(query string, args ...any) {
						t.Helper()
						if _, err := b.env.Store.Exec(ctx, query, args...); err != nil {
							t.Fatal(err)
						}
					}
					days := func(n int) time.Time { return time.Now().UTC().AddDate(0, 0, -n) }
					made := store.TimeValue(days(9))
					mia, err := b.env.Store.Insert(ctx, `INSERT INTO accounts (username, status, created_at, updated_at) VALUES ('mia', 'active', ?, ?)`, made, made)
					if err != nil {
						t.Fatal(err)
					}
					exec(`INSERT INTO api_tokens (public_id, token_hash, account_id, name, created_at) VALUES ('p', 'h', ?, 'n', ?)`, mia, made)
					var backups [2]*Info
					for i, ago := range []int{6, 3} {
						exec(`INSERT INTO audit_log (at, actor_name, via, action) VALUES (?, 'olivia', 'session', ?)`, store.TimeValue(days(ago)), "entry."+strconv.Itoa(i))
						b.env.Now = func() time.Time { return days(ago) }
						if backups[i], err = Create(ctx, b.env, CreateOptions{Passphrase: testPassphrase}); err != nil {
							t.Fatal(err)
						}
					}
					b.env.Now = nil
					now := store.TimeValue(days(1))
					exec(`UPDATE accounts SET status = 'disabled', disabled_at = ? WHERE id = ?`, now, mia)
					exec(`UPDATE api_tokens SET revoked_at = ?`, now)
					exec(`INSERT INTO audit_log (at, actor_name, via, action) VALUES (?, 'olivia', 'session', 'account.disabled')`, now)

					first, then := backups[order.of[0]], backups[order.of[1]]
					prepared(t, b, first.Path)
					if _, err := ApplyNow(ctx, b.env); err != nil {
						t.Fatal(err)
					}
					b.open()
					prepared(t, b, then.Path)
					if second.step != "" {
						failpoint = func(step string) error {
							if strings.HasPrefix(step, second.step) {
								return stop
							}
							return nil
						}
					}
					_, err = ApplyNow(ctx, b.env)
					failpoint = nil
					want := then
					if second.step != "" {
						want = first
						if !errors.Is(err, stop) {
							t.Fatalf("the second restore: %v", err)
						}
					} else if err != nil {
						t.Fatal(err)
					}
					if p, err := Pending(b.cfg().DataDir); p != nil || err != nil {
						t.Fatalf("a plan is left: %+v %v", p, err)
					}

					// The start
					b.open()
					if res, err := TakeResult(b.cfg().DataDir); err != nil || res == nil || res.Backup.ID != want.Manifest.ID {
						t.Errorf("the restore the start finishes: %+v %v, want %s", res, err, want.Manifest.ID)
					}
					var status string
					if err := b.env.Store.QueryRow(ctx, `SELECT status FROM accounts WHERE id = ?`, mia).Scan(&status); err != nil || status != "active" {
						t.Errorf("the account in the backup is %q %v", status, err)
					}
					e, err := TakeEnded(b.cfg().DataDir)
					if err != nil || e == nil {
						t.Fatalf("nothing is kept: %v", err)
					}
					var last AuditMark
					var at httpx.Time
					if err := b.env.Store.QueryRow(ctx, `SELECT id, at, action FROM audit_log ORDER BY at DESC, id DESC LIMIT 1`).Scan(&last.ID, &at, &last.Action); err != nil {
						t.Fatal(err)
					}
					last.At = at.Time
					if !e.Accounts[mia].Disabled || e.RevokedTokens["h"].IsZero() || !e.Earlier(last) {
						t.Errorf("kept: disabled %v, revoked %v, an earlier state %v", e.Accounts[mia].Disabled, !e.RevokedTokens["h"].IsZero(), e.Earlier(last))
					}
				})
			})
		}
	}
}

// A restore that cannot begin leaves no note, neither at a start, which tries
// again at the next one, nor once it is dropped.
func TestARestoreThatCannotBeginLeavesNoNote(t *testing.T) {
	eachDialect(t, func(t *testing.T, dialect string) {
		path := backupWithCustomFiles(t, dialect)
		b := newInstall(t, dialect)
		prepared(t, b, path)
		ended := filepath.Join(restoreDir(b.cfg().DataDir), endedFile)
		wrote := false
		failpoint = func(step string) error {
			if step == "write swapping plan" {
				wrote = present(ended)
				return errors.New("disk full")
			}
			return nil
		}
		_, err := Apply(t.Context(), b.env)
		failpoint = nil
		if err == nil || !wrote || present(ended) {
			t.Errorf("the start: %v, a note before it stopped %v, after it %v", err, wrote, present(ended))
		}
		if p, err := Pending(b.cfg().DataDir); p == nil || err != nil {
			t.Fatalf("the restore no longer waits: %v", err)
		}
		if err := Cancel(b.cfg().DataDir); err != nil {
			t.Fatal(err)
		}
		if left, _ := filepath.Glob(filepath.Join(restoreDir(b.cfg().DataDir), "*")); slices.ContainsFunc(left, func(f string) bool { return !strings.HasPrefix(filepath.Base(f), attemptFile) }) {
			t.Errorf("left after it was dropped: %v", left)
		}
	})
}

// A table that cannot be read costs what it says itself, not what the others say.
func TestOneUnreadableTableLeavesTheRestOfTheNote(t *testing.T) {
	ctx := t.Context()
	db := newInstall(t, "sqlite").env.Store
	now := store.TimeValue(time.Now().UTC())
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO accounts (username, status, disabled_at, created_at, updated_at) VALUES ('mia', 'disabled', ?, ?, ?)`, now, now, now)
	exec(`INSERT INTO passkeys (account_id, credential_id, rp_id, name, record, created_at) SELECT id, 'cred-1', 'x', 'key', '{}', ? FROM accounts WHERE username = 'mia'`, now)
	exec(`INSERT INTO audit_log (at, actor_name, via, action) VALUES (?, 'olivia', 'session', 'account.created')`, now)
	for _, c := range []struct {
		table                     string
		accounts, passkeys, marks bool
	}{
		{table: "api_tokens", accounts: true, passkeys: true, marks: true},
		{table: "passkeys", accounts: true, marks: true},
		{table: "accounts", passkeys: true, marks: true},
		{table: "audit_log", accounts: true, passkeys: true},
	} {
		exec(`ALTER TABLE ` + c.table + ` RENAME TO away`)
		got, err := ReadEnded(ctx, db, time.Now().Add(time.Hour))
		if err == nil {
			t.Errorf("%s: no error", c.table)
		}
		if len(got.Accounts) > 0 != c.accounts || slices.Contains(got.Passkeys, "cred-1") != c.passkeys || got.PasskeysUnread == c.passkeys || len(got.Marks) > 0 != c.marks {
			t.Errorf("%s: %d accounts, passkeys %v (unread %v), %d marks", c.table, len(got.Accounts), got.Passkeys, got.PasskeysUnread, len(got.Marks))
		}
		for _, part := range []string{PartTokens, PartAccounts, PartPasskeys, PartAuditLog} {
			if got.Read(part) != (part != c.table) {
				t.Errorf("%s: %s counts as read: %v", c.table, part, got.Read(part))
			}
		}
		exec(`ALTER TABLE away RENAME TO ` + c.table)
	}
	// Half the accounts are no list of them: whoever is not on it would count as deleted
	exec(`ALTER TABLE accounts RENAME TO away`)
	exec(`CREATE VIEW accounts AS SELECT id, created_at, status, disabled_at, directory_disabled_at, directory_disabled_reason FROM away
		UNION ALL SELECT 99, created_at, NULL, NULL, NULL, '' FROM away`)
	if got, err := ReadEnded(ctx, db, time.Now().Add(time.Hour)); err == nil || len(got.Accounts) != 0 || got.Read(PartAccounts) {
		t.Errorf("a list read halfway: %v, %+v", err, got.Accounts)
	}
}

// A database nobody can open leaves a note that says so.
func TestADatabaseThatCannotBeOpenedLeavesANoteThatSaysSo(t *testing.T) {
	in := newInstall(t, "sqlite")
	env := in.env
	cfg := *env.Config
	cfg.DatabasePath = filepath.Join(t.TempDir(), "broken.db")
	env.Config = &cfg
	if err := os.WriteFile(cfg.DatabasePath, []byte("no database at all, but long enough to be looked at by whoever opens it"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(restoreDir(cfg.DataDir), 0o700); err != nil {
		t.Fatal(err)
	}
	keepEnded(t.Context(), env, &Plan{AttemptID: "a"})
	e, err := TakeEnded(cfg.DataDir)
	if err != nil || e == nil {
		t.Fatalf("the note: %+v %v", e, err)
	}
	for _, part := range []string{PartTokens, PartAccounts, PartPasskeys, PartAuditLog} {
		if e.Read(part) {
			t.Errorf("%s counts as read", part)
		}
	}
}
