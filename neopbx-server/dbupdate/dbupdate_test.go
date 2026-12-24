package dbupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

const (
	was = "of 1.0.0"
	is  = "of 1.1.0"
)

// server is a data folder with the database of 1.0.0, left by a server that
// was killed: its last write is in the log.
func server(t *testing.T) Files {
	t.Helper()
	dir := t.TempDir()
	f := Files{DB: filepath.Join(dir, "neopbx.db"), DataDir: dir}
	live := filepath.Join(t.TempDir(), "neopbx.db")
	db := open(t, live)
	write(t, db, was)
	for _, s := range []string{"", "-wal"} {
		raw, err := os.ReadFile(live + s)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.DB+s, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func open(t *testing.T, path string) *store.DB {
	t.Helper()
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func write(t *testing.T, db *store.DB, word string) {
	t.Helper()
	for _, q := range []string{`CREATE TABLE IF NOT EXISTS t (word TEXT)`, `DELETE FROM t`, `INSERT INTO t VALUES ('` + word + `')`} {
		if _, err := db.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	db := open(t, path)
	defer db.Close()
	var w string
	if err := db.QueryRow(t.Context(), `SELECT word FROM t`).Scan(&w); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return w
}

// begin starts 1.1.0 and lets it change its copy.
func begin(t *testing.T, f Files) (*Trial, *store.DB) {
	t.Helper()
	tr, err := Begin(t.Context(), f, Plan{First: true, Keep: true, From: "1.0.0"}, "1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	db := open(t, tr.Path())
	write(t, db, is)
	return tr, db
}

func onDisk(t *testing.T, f Files) string {
	t.Helper()
	entries, err := os.ReadDir(f.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

func stays() bool { return false }

func TestACommitSwapsTheDatabaseAndKeepsTheOneBefore(t *testing.T) {
	f := server(t)
	// The copy of an earlier update
	if err := os.MkdirAll(f.kept(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.kept(), "older"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tr, db := begin(t, f)
	// Asked right before the rename: a cut from here on finds no copy that
	// does not belong to the database
	if err := tr.Commit(t.Context(), db, func() bool {
		if _, err := os.Stat(f.kept()); err == nil {
			t.Error("the copy of an earlier update is there at the rename")
		}
		return false
	}); err != nil {
		t.Fatal(err)
	}
	write(t, db, "later")
	db.Close()
	tr.Drop()
	if got := read(t, f.DB); got != "later" {
		t.Errorf("the database is %q", got)
	}
	if got := onDisk(t, f); got != "before-update neopbx.db" {
		t.Errorf("on disk: %s", got)
	}
	i := f.Kept()
	if i == nil || i.From != "1.0.0" || i.To != "1.1.0" || i.At.IsZero() || !f.current(i) {
		t.Fatalf("info %+v", i)
	}
	if got := read(t, filepath.Join(f.kept(), i.File)); got != was {
		t.Errorf("the kept one is %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.kept(), "older")); err == nil {
		t.Error("the copy of an earlier update is still there")
	}
	if info, _ := os.Stat(f.kept()); info.Mode().Perm() != 0o700 {
		t.Errorf("mode %o", info.Mode().Perm())
	}
}

// However a start ends before the commit, the version before finds its own
// database; a kill leaves files the next start removes.
func TestAStartThatDoesNotGetThroughLeavesTheDatabase(t *testing.T) {
	for name, end := range map[string]func(*testing.T, Files, *Trial, *store.DB){
		"it fails": func(t *testing.T, f Files, tr *Trial, db *store.DB) { db.Close(); tr.Drop() },
		"killed on the copy": func(t *testing.T, f Files, tr *Trial, db *store.DB) {
			tr.release()
		},
		"stopped by a signal": func(t *testing.T, f Files, tr *Trial, db *store.DB) {
			f.Abandon()
			if got := onDisk(t, f); got != "neopbx.db" {
				t.Errorf("a stop left: %s", got)
			}
			tr.release()
		},
		"killed before the rename": func(t *testing.T, f Files, tr *Trial, db *store.DB) {
			tr.release()
			n, _ := inode(tr.Path())
			if err := writeInfo(f.keptNew(), Info{From: "1.0.0", To: "1.1.0", File: "neopbx.db", Inode: n}); err != nil {
				t.Fatal(err)
			}
		},
		"the binary before is back": func(t *testing.T, f Files, tr *Trial, db *store.DB) {
			if err := tr.Commit(t.Context(), db, func() bool { return true }); !errors.Is(err, ErrReplaced) {
				t.Fatalf("commit: %v", err)
			}
			db.Close()
			tr.Drop()
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := server(t)
			tr, db := begin(t, f)
			end(t, f, tr, db)
			if killed := strings.HasPrefix(name, "killed"); f.Interrupted() != killed {
				t.Errorf("interrupted: %v", !killed)
			}
			if got := read(t, f.DB); got != was {
				t.Fatalf("the version before finds %q", got)
			}
			if err := f.Clean(); err != nil {
				t.Fatal(err)
			}
			if got := onDisk(t, f); got != "neopbx.db" {
				t.Errorf("on disk: %s", got)
			}
		})
	}
}

// The power goes between the rename and the last step.
func TestTheNextStartFinishesACommit(t *testing.T) {
	f := server(t)
	tr, db := begin(t, f)
	if err := tr.Commit(t.Context(), db, stays); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := os.Rename(f.kept(), f.keptNew()); err != nil {
		t.Fatal(err)
	}
	if err := f.Clean(); err != nil {
		t.Fatal(err)
	}
	if i := f.Kept(); i == nil || i.From != "1.0.0" || read(t, f.DB) != is {
		t.Errorf("kept %+v", i)
	}
}

func TestUndoTakesOnlyTheCopyOfThatUpdate(t *testing.T) {
	f := server(t)
	tr, db := begin(t, f)
	if err := tr.Commit(t.Context(), db, stays); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if done, err := f.Undo(t.Context(), "1.2.0"); done || err != nil || read(t, f.DB) != is {
		t.Fatalf("another update's: %v %v", done, err)
	}
	if done, err := f.Undo(t.Context(), "1.1.0"); !done || err != nil || read(t, f.DB) != was {
		t.Fatalf("this update's: %v %v", done, err)
	}
	if got := onDisk(t, f); got != "neopbx.db" {
		t.Errorf("on disk: %s", got)
	}
}

// The new version ran, the version before went on with the same database for
// weeks, and the new one is installed again: what was kept is weeks old. It
// never goes back by itself, and the next update keeps a new one.
func TestAKeptDatabaseGoesBackOnlyUntilAServerRan(t *testing.T) {
	f := server(t)
	tr, db := begin(t, f)
	if err := tr.Commit(t.Context(), db, stays); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if !f.Fresh("1.1.0") {
		t.Fatal("it is not fresh right after the update")
	}
	if err := Settle(f.DataDir, time.Now()); err != nil {
		t.Fatal(err)
	}
	before := open(t, f.DB)
	write(t, before, "weeks of data")
	before.Close()
	if done, err := f.Undo(t.Context(), "1.1.0"); done || err != nil || f.Fresh("1.1.0") {
		t.Fatalf("undo %v %v, fresh %v", done, err, f.Fresh("1.1.0"))
	}
	tr, db = begin(t, f)
	if err := tr.Commit(t.Context(), db, stays); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if done, err := f.Undo(t.Context(), "1.1.0"); !done || err != nil || read(t, f.DB) != "weeks of data" {
		t.Fatalf("the new update's: %v %v", done, err)
	}
}

func TestAKeptDatabaseIsDeletedAfterItsTime(t *testing.T) {
	now := time.Now()
	for name, noted := range map[string]bool{"with its version": true, "of 1.0.0's neopbx.sh": false} {
		t.Run(name, func(t *testing.T) {
			f := server(t)
			tr, db := begin(t, f)
			if err := tr.Commit(t.Context(), db, stays); err != nil {
				t.Fatal(err)
			}
			db.Close()
			if !noted {
				if err := os.Remove(filepath.Join(f.kept(), infoFile)); err != nil {
					t.Fatal(err)
				}
			}
			for _, step := range []struct {
				after time.Duration
				there bool
			}{{0, true}, {KeepFor - time.Hour, true}, {KeepFor, false}, {2 * KeepFor, false}} {
				if err := Settle(f.DataDir, now.Add(step.after)); err != nil {
					t.Fatal(err)
				}
				_, err := os.Stat(filepath.Join(f.kept(), "neopbx.db"))
				if i := f.Kept(); (err == nil) != step.there || i == nil || (i.Deleted == nil) != step.there {
					t.Errorf("after %s: there %v, %+v", step.after, err == nil, i)
				}
			}
			if read(t, f.DB) != is {
				t.Error("the database changed")
			}
		})
	}
}

// On another disk the database from before is copied before the new version
// starts: the commit only renames.
func TestTheDatabaseOnAnotherDiskIsKeptBeforeTheStart(t *testing.T) {
	shm, err := os.MkdirTemp("/dev/shm", "neopbx-dbupdate-")
	if err != nil {
		t.Skipf("no second file system here: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(shm) })
	src := server(t)
	if err := settle(t.Context(), src.DB); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(src.DB)
	if err != nil {
		t.Fatal(err)
	}
	f := Files{DB: filepath.Join(shm, "neopbx.db"), DataDir: t.TempDir()}
	if err := os.WriteFile(f.DB, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(f.DB, filepath.Join(f.DataDir, "x")); err == nil {
		t.Skip("/dev/shm is on the same file system")
	}
	tr, db := begin(t, f)
	if got := read(t, filepath.Join(f.keptNew(), "neopbx.db")); got != was {
		t.Fatalf("kept before the commit: %q", got)
	}
	if err := tr.Commit(t.Context(), db, stays); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if done, err := f.Undo(t.Context(), "1.1.0"); !done || err != nil || read(t, f.DB) != was {
		t.Fatalf("undo %v %v", done, err)
	}
}

// Another database came into place since, such as a restored backup: the
// kept one does not belong to it.
func TestUndoLeavesADatabaseThatCameLater(t *testing.T) {
	f := server(t)
	tr, db := begin(t, f)
	if err := tr.Commit(t.Context(), db, stays); err != nil {
		t.Fatal(err)
	}
	db.Close()
	raw, _ := os.ReadFile(f.DB)
	if err := os.WriteFile(f.DB+".restored", raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(f.DB+".restored", f.DB); err != nil {
		t.Fatal(err)
	}
	if done, err := f.Undo(t.Context(), "1.1.0"); done || err != nil || read(t, f.DB) != is {
		t.Fatalf("%v %v", done, err)
	}
}

// A command that writes to the database while the new version starts gets an
// error instead of losing its change at the commit.
func TestTheDatabaseBeforeTakesNoWritesDuringATrial(t *testing.T) {
	f := server(t)
	tr, _ := begin(t, f)
	defer tr.Drop()
	h, err := openRaw(f.DB, "")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := h.ExecContext(ctx, `PRAGMA busy_timeout=100`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.ExecContext(ctx, `INSERT INTO t VALUES ('lost')`); err == nil {
		t.Error("a write went through")
	}
}
