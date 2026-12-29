package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
