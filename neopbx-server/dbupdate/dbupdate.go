// Package dbupdate gives an update of the server a way back for its SQLite
// database (docs/updates.md, "The database at an update").
//
// The first start of a new version does not change the database. It copies
// it to <database>.update beside it and migrates and runs on the copy. Once
// that start is through and the server answers as healthy, Commit renames
// the copy over the database: one step, which is done or not done when the
// power goes. Until then the database is the one the version before knows,
// so that version can come back at any moment, however the new one ends. The
// database from before stays in DATA_DIR/before-update.
//
// The files and what they mean:
//
//	<database>            what a server opens
//	<database>.update     the copy of a start that is not through; every
//	                      start removes one it finds
//	<database>.before-rollback-TIME
//	                      the database install/neopbx.sh set aside for a
//	                      rollback, its way out when the older version does
//	                      not come up. The script removes it once that one
//	                      runs. After a cut in between it may be the only one
//	                      with the newest data, so a server leaves it alone for
//	                      KeepFor. 1.1.0-rc.2 removes <database>.undo at every
//	                      start, so nothing that matters has that name
//	before-update.new     the database from before, until the rename
//	before-update         the same after it, with .version.json: the versions,
//	                      the time, and the inode of the database that took
//	                      its place
//
// The inode tells which database a kept one belongs to. before-update.new
// with the inode of the database in place is of a rename that happened, and
// the next start finishes it; with another one the rename did not happen, and
// the next start removes it.
//
// The inode stays when the version before runs on with the same database, so
// it does not say how old the kept one is. A kept database therefore goes back
// by itself only until a server ran on the new one (Settle). It is deleted
// KeepFor after that.
//
// Everything here runs while the caller holds the data folder's lock.
package dbupdate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/sqliteuri"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

const (
	workSuffix = ".update"
	// asideInfix is in install/neopbx.sh too
	asideInfix = ".before-rollback-"
	backSuffix = ".back"
	newSuffix  = ".new"
	infoFile   = ".version.json"
)

// KeepFor is how long the database from before an update is kept once a
// server ran on the new one. It holds personal data that may have been
// deleted since.
const KeepFor = 14 * 24 * time.Hour

// ErrReplaced: another binary took this one's place while it started, so
// the version before is about to start on its database.
var ErrReplaced = errors.New("the version before was put back while this one started")

// Info is .version.json in the folder of a kept database. The names are
// read by install/neopbx.sh too.
type Info struct {
	// From is the version the kept database belongs to, "" when unknown;
	// To the version whose update replaced it.
	From string    `json:"from"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
	// File is the kept database's name in the folder.
	File string `json:"file"`
	// Migrations is how many the kept database has: a version with fewer
	// refuses it. 0 is not noted.
	Migrations int `json:"migrations,omitempty"`
	// Inode is of the database that took its place.
	Inode uint64 `json:"inode"`
	// Settled is when a server first ran on that database, nil before.
	Settled *time.Time `json:"settled,omitempty"`
	// Deleted is when the kept database was deleted, nil while it is there.
	Deleted *time.Time `json:"deleted,omitempty"`
}

// Until is when the kept database is deleted.
func (i Info) Until() time.Time {
	if i.Settled == nil {
		return i.At.Add(KeepFor)
	}
	return i.Settled.Add(KeepFor)
}

// Files are the database of a server and its data folder.
type Files struct{ DB, DataDir string }

// FilesOf follows a link to the database, so that a rename replaces the
// file and not the link.
func FilesOf(db, dataDir string) Files {
	if real, err := filepath.EvalSymlinks(db); err == nil {
		db = real
	}
	return Files{DB: db, DataDir: dataDir}
}

func (f Files) work() string    { return f.DB + workSuffix }
func (f Files) kept() string    { return updater.BeforeUpdateDir(f.DataDir) }
func (f Files) keptNew() string { return f.kept() + newSuffix }

// Kept is the database kept from before the last update, nil for none.
func (f Files) Kept() *Info { return readInfo(f.kept()) }

// current reports whether the kept database is the one the database in
// place replaced.
func (f Files) current(i *Info) bool {
	n, err := inode(f.DB)
	return err == nil && i != nil && i.Inode == n
}

// Fresh reports whether the update to version to put the database in place
// and no server ran on it yet: only then nothing is lost with it.
func (f Files) Fresh(to string) bool {
	i := f.Kept()
	return i != nil && i.To == to && i.Settled == nil && i.Deleted == nil && f.current(i)
}

// Settle notes that a server runs on the database in place, and deletes a
// kept one whose time is over. Every start that is through calls it, and the
// running server from time to time. A kept database without .version.json is
// of 1.0.0's neopbx.sh; its time counts from here.
func (f Files) Settle(now time.Time) error {
	return errors.Join(f.settleKept(now), f.dropOldAsides(now))
}

// dropOldAsides removes the databases that rollbacks set aside and that nobody
// asked for in KeepFor, and what a cut left of the script's own copying.
func (f Files) dropOldAsides(now time.Time) error {
	if f.DB == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Dir(f.DB))
	if err != nil {
		return err
	}
	base := filepath.Base(f.DB)
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), base)
		limit := KeepFor
		switch {
		case !ok:
			continue
		case rest == backSuffix, rest == backSuffix+"-wal":
			// The script writes it in minutes
			limit = 24 * time.Hour
		case strings.HasPrefix(rest, asideInfix), rest == ".undo", rest == ".undo-wal":
		default:
			continue
		}
		path := filepath.Join(filepath.Dir(f.DB), e.Name())
		var st syscall.Stat_t
		if err := syscall.Lstat(path, &st); err != nil {
			continue
		}
		// The time of its last rename or write: the data may be older
		if now.Sub(time.Unix(st.Ctim.Unix())) < limit {
			continue
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func (f Files) settleKept(now time.Time) error {
	dir, now := f.kept(), now.UTC()
	i := f.Kept()
	if i == nil {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) || err == nil && len(entries) == 0 {
			return nil
		}
		if err != nil {
			return err
		}
		i = &Info{At: now}
		if info, err := os.Stat(dir); err == nil {
			i.At = info.ModTime().UTC()
		}
	}
	switch {
	case i.Deleted != nil:
		return nil
	case i.Settled == nil || i.Settled.After(now):
		// A clock that was ahead would keep it for longer
		i.Settled = &now
	case now.Before(i.Until()):
		return nil
	default:
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.Name() == infoFile {
				continue
			}
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
		i.Deleted = &now
	}
	return writeInfo(dir, *i)
}

func readInfo(dir string) *Info {
	raw, err := os.ReadFile(filepath.Join(dir, infoFile))
	if err != nil {
		return nil
	}
	var i Info
	if json.Unmarshal(raw, &i) != nil {
		return nil
	}
	return &i
}

// Interrupted reports whether a start before this one ended in the middle,
// without Drop: killed, crashed or cut off. Ask before Clean.
func (f Files) Interrupted() bool {
	_, err := os.Lstat(f.work())
	return err == nil
}

// Clean tidies up after a start that ended in the middle: it finishes a
// rename that happened and removes everything of one that did not.
func (f Files) Clean() error {
	if err := removeDB(f.work()); err != nil {
		return err
	}
	if _, err := os.Lstat(f.keptNew()); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if f.current(readInfo(f.keptNew())) {
		return f.finish()
	}
	return os.RemoveAll(f.keptNew())
}

func (f Files) finish() error {
	if err := os.RemoveAll(f.kept()); err != nil {
		return err
	}
	if err := os.Rename(f.keptNew(), f.kept()); err != nil {
		return err
	}
	return syncDir(f.DataDir)
}

// Trial is the start of a new version on a copy of the database.
type Trial struct {
	f    Files
	plan Plan
	to   string
	// migrations are those of the database from before
	migrations int
	// raw and old hold the database from before while the trial runs: old
	// its write lock, so a command that would write to it gets an error and
	// does not lose its change. raw is the file the copy was read from. It
	// stays open as long as old, since closing any descriptor of a file ends
	// the process's locks on it.
	raw *os.File
	old *sql.DB

	committed time.Time
}

// Path is the database the trial's server opens.
func (t *Trial) Path() string { return t.f.work() }

// Begin copies the database for the new version to. The error is
// updater.ErrNoSpace when the disk has no room for the copy; then nothing
// changed.
func Begin(ctx context.Context, f Files, plan Plan, to string) (_ *Trial, err error) {
	room, err := updater.DatabaseRoom(f.DB, f.DataDir)
	if err != nil {
		return nil, fmt.Errorf("measure the disk: %w", err)
	}
	if err := room.Err(); err != nil {
		return nil, err
	}
	// One file from here on, and nobody else has it open
	if err := settle(ctx, f.DB); err != nil {
		return nil, fmt.Errorf("close the database's log: %w", err)
	}
	t := &Trial{f: f, plan: plan, to: to}
	if t.migrations, err = Migrations(ctx, f.DB); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			t.Drop()
		}
	}()
	if t.raw, err = os.Open(f.DB); err != nil {
		return nil, err
	}
	if t.old, err = openRaw(f.DB, "&_txlock=immediate"); err != nil {
		return nil, err
	}
	if _, err = t.old.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return nil, fmt.Errorf("lock the database: %w", err)
	}
	if plan.Keep {
		if err = f.keep(t.raw); err != nil {
			return nil, fmt.Errorf("keep the database from before: %w", noSpace(err))
		}
	}
	if err = copyTo(t.raw, f.work()); err != nil {
		return nil, fmt.Errorf("copy the database: %w", noSpace(err))
	}
	return t, nil
}

func noSpace(err error) error {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return fmt.Errorf("%w: %w", updater.ErrNoSpace, err)
	}
	return err
}

// Abandon removes what a start that is not through made. The process ends
// right after it, in the middle of whatever it does.
func (f Files) Abandon() {
	_ = removeDB(f.work())
	if !f.current(readInfo(f.keptNew())) {
		_ = os.RemoveAll(f.keptNew())
	}
}

// release lets go of the database from before.
func (t *Trial) release() {
	if t.old != nil {
		_ = t.old.Close()
		t.old = nil
	}
	if t.raw != nil {
		_ = t.raw.Close()
		t.raw = nil
	}
}

// Commit puts the copy in the database's place while db runs on it, and
// keeps the database from before. replaced reports whether another binary
// took this one's place; then the database stays as it is (ErrReplaced).
func (t *Trial) Commit(ctx context.Context, db *store.DB, replaced func() bool) error {
	return db.MoveSQLite(ctx, func(from string) (string, error) {
		before, err := os.Stat(t.f.DB)
		if err != nil {
			return "", err
		}
		if err := os.Chmod(from, before.Mode().Perm()); err != nil {
			return "", err
		}
		if err := syncFile(from); err != nil {
			return "", err
		}
		n, err := inode(from)
		if err != nil {
			return "", err
		}
		if t.plan.Keep {
			if err := writeInfo(t.f.keptNew(), Info{From: t.plan.From, To: t.to, At: time.Now().UTC(), File: filepath.Base(t.f.DB), Migrations: t.migrations, Inode: n}); err != nil {
				return "", fmt.Errorf("keep the database from before: %w", err)
			}
		}
		if err := syncDir(t.f.DataDir); err != nil {
			return "", err
		}
		// Only renames from here on, so nobody else gets at the database from
		// before and the running server waits for nothing long
		t.release()
		for _, suffix := range []string{"-wal", "-journal"} {
			if _, err := os.Stat(t.f.DB + suffix); !errors.Is(err, fs.ErrNotExist) {
				return "", errors.New("another process opened the database from before")
			}
		}
		// The copy of an earlier update goes first, so none is there that
		// does not belong to the database in place
		if t.plan.Keep {
			if err := os.RemoveAll(t.f.kept()); err != nil {
				return "", err
			}
		}
		if replaced() {
			return "", ErrReplaced
		}
		if err := os.Rename(from, t.f.DB); err != nil {
			return "", err
		}
		t.committed = time.Now()
		// From here on the new version's database is in place. What fails
		// now, the next start finishes (Clean).
		_ = syncDir(filepath.Dir(t.f.DB))
		if t.plan.Keep {
			_ = t.f.finish()
		}
		return t.f.DB, nil
	})
}

// keep puts the database from before, open as src, into before-update.new:
// a second name for the same file, or a copy on another disk. That takes long
// for a large database, so it is done before the new version starts.
func (f Files) keep(src *os.File) error {
	dir := f.keptNew()
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	to := filepath.Join(dir, filepath.Base(f.DB))
	if err := os.Link(f.DB, to); err != nil {
		return copyTo(src, to)
	}
	return nil
}

func writeInfo(dir string, i Info) error {
	raw, err := json.MarshalIndent(i, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, infoFile+".tmp")
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	if err := syncFile(tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, infoFile)); err != nil {
		return err
	}
	return syncDir(dir)
}

// Committed is when Commit put the copy in place, zero before.
func (t *Trial) Committed() time.Time { return t.committed }

// Drop ends a trial that did not commit: the copy goes, the database is the
// one from before. After Commit it does nothing.
func (t *Trial) Drop() {
	t.release()
	if t.committed.IsZero() {
		_ = removeDB(t.f.work())
		_ = os.RemoveAll(t.f.keptNew())
	}
}

// Undo puts the database from before the update to version to back in one
// rename, with the server's own closed. It reports false and changes nothing
// when the kept one is not of that update or not of the database in place, or
// when a server ran on it already.
func (f Files) Undo(ctx context.Context, to string) (bool, error) {
	if err := f.Clean(); err != nil {
		return false, err
	}
	i := f.Kept()
	if !f.Fresh(to) || i.File != filepath.Base(f.DB) {
		return false, nil
	}
	// Its log goes into the file, so none is left beside the other one
	if err := settle(ctx, f.DB); err != nil {
		return false, err
	}
	from := filepath.Join(f.kept(), i.File)
	if err := os.Rename(from, f.DB); errors.Is(err, syscall.EXDEV) {
		src, err := os.Open(from)
		if err != nil {
			return false, err
		}
		defer src.Close()
		if err := copyTo(src, f.work()); err != nil {
			return false, err
		}
		if err := os.Rename(f.work(), f.DB); err != nil {
			return false, err
		}
	} else if err != nil {
		return false, err
	}
	if err := syncDir(filepath.Dir(f.DB)); err != nil {
		return false, err
	}
	return true, os.RemoveAll(f.kept())
}

// openRaw opens a SQLite file on one connection, without the write-ahead
// log the store turns on.
func openRaw(path, options string) (*sql.DB, error) {
	h, err := sql.Open("sqlite", sqliteuri.File(path, fmt.Sprintf("_pragma=busy_timeout(%d)", store.BusyTimeoutMS))+options)
	if err != nil {
		return nil, err
	}
	h.SetMaxOpenConns(1)
	h.SetMaxIdleConns(1)
	return h, nil
}

// settle writes a database's log into its file and turns the log off, which
// SQLite does only while no other connection has the file open. The store
// turns it on again.
func settle(ctx context.Context, path string) error {
	h, err := openRaw(path, "")
	if err != nil {
		return err
	}
	defer h.Close()
	var mode string
	if err := h.QueryRowContext(ctx, `PRAGMA journal_mode=DELETE`).Scan(&mode); err != nil {
		return err
	}
	if mode != "delete" {
		return fmt.Errorf("another process has it open (journal mode %s)", mode)
	}
	return h.Close()
}

func removeDB(path string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal", ""} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// copyTo copies an open file from its start to a new one only this account
// can read, and removes it again when the copy fails.
func copyTo(src *os.File, to string) error {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, src)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(to)
	}
	return err
}

func inode(path string) (uint64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("the file system has no inodes")
	}
	return uint64(st.Ino), nil //nolint:unconvert // smaller on other systems
}

func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
