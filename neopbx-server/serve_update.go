package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/dbupdate"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// updateStartLimit is how long the first start of a new version may take
// from its migrated database to a healthy answer. A start that hangs ends
// then, so that its supervisor's next starts decide.
var updateStartLimit = 3 * time.Minute

// undoWithin is how soon after its database came into place a new version
// that is stopped because its binary was taken away gives the database
// back: whoever took it away did not see it healthy.
const undoWithin = 15 * time.Second

// failSlowly is the least time a first start takes that fails, and
// afterCrash the pause of the one after a crash. The unit starts the server
// again two seconds after it ended, and systemd refuses the sixth start
// within ten seconds for good. A version that fails at once would use up
// those starts, and 1.0.0's update service would not get the version before
// started again. Three seconds and more between two starts leave it room.
var (
	failSlowly = 2 * time.Second
	afterCrash = time.Second
)

// firstStart is the first start of a new version on a copy of the database
// (package dbupdate). Nil is a start that is none.
type firstStart struct {
	files dbupdate.Files
	trial *dbupdate.Trial
	check *kit.StartCheck
	exe   string
	limit *time.Timer
	began time.Time
}

// sqliteFile is the path of the SQLite database, "" with PostgreSQL.
func sqliteFile(cfg *config.Config) string {
	switch {
	case cfg.Database.Postgres:
		return ""
	case cfg.Database.DSN != "":
		return cfg.Database.DSN
	}
	return cfg.DatabasePath
}

// copiesDatabase reports whether the server itself makes the copy of the
// database at an update: a native install and a binary of its own. The
// managers of the Docker install and the VM image make a backup first.
func copiesDatabase(kind string) bool {
	return kind == updater.KindNative || kind == updater.KindBinary
}

// beginFirstStart looks whether this start is the first of a new version
// and copies the database for it. It runs under the data folder's lock.
func beginFirstStart(ctx context.Context, cfg *config.Config, exe string, pending *updater.Marker) (*firstStart, error) {
	path := sqliteFile(cfg)
	if path == "" {
		return nil, nil
	}
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		return nil, nil
	}
	files := dbupdate.FilesOf(path, cfg.DataDir)
	began, crashed := time.Now(), files.Interrupted()
	if err := files.Clean(); err != nil {
		return nil, fmt.Errorf("clean up after an update: %w", err)
	}
	// A restore put a backup in place just now, which may be older than
	// this version. That is no update, and the restore made its own backup.
	if copiedDatabase(cfg) == "" || backup.PendingResult(cfg.DataDir) != nil {
		return nil, nil
	}
	behind, err := databaseBehind(ctx, files.DB)
	if err != nil {
		return nil, err
	}
	from := versionBefore(ctx, cfg, exe, pending)
	if !behind && (from == "" || updater.LastRan(cfg.DataDir) == version()) {
		return nil, nil
	}
	// The cut came right after the copy took its place
	if i := files.Kept(); !behind && i != nil && i.To == version() && files.Current(i) {
		return nil, nil
	}
	if crashed {
		time.Sleep(afterCrash)
	}
	log.Printf("First start of %s: copying the database, so that the version before can come back with it", version())
	trial, err := dbupdate.Begin(ctx, files, from, version())
	if err != nil {
		slowDown(began)
	}
	if errors.Is(err, updater.ErrNoSpace) {
		return nil, fmt.Errorf("the update to %s stopped before it changed the database: %w. Free some disk space and update again", version(), err)
	}
	if err != nil {
		return nil, err
	}
	return &firstStart{files: files, trial: trial, check: kit.NewStartCheck(), exe: exe, began: began}, nil
}

// databaseBehind reports whether this version has migrations the database
// lacks. A database of a newer version is not behind: Migrate refuses it.
func databaseBehind(ctx context.Context, path string) (bool, error) {
	db, err := store.OpenSQLite(path)
	if err != nil {
		return false, err
	}
	defer db.Close()
	applied, err := db.AppliedMigrations(ctx)
	if err != nil {
		return false, err
	}
	known, err := store.Migrations(store.SQLite)
	if err != nil {
		return false, err
	}
	return len(applied) > 0 && len(applied) < len(known), nil
}

// versionBefore is the older version that ran here last, "" when nothing
// tells: the pending update's, the binary's kept beside this one, or the one
// the data folder notes.
func versionBefore(ctx context.Context, cfg *config.Config, exe string, pending *updater.Marker) string {
	older := func(v string) bool {
		c, ok := updater.Compare(v, version())
		return ok && c < 0
	}
	if pending != nil && older(pending.From) {
		return pending.From
	}
	if p, err := updater.PathsOf(exe); err == nil {
		if _, err := os.Stat(p.Prev); err == nil {
			if v := binaryVersion(ctx, p.Prev); older(v) {
				return v
			}
		}
	}
	if v := updater.LastRan(cfg.DataDir); older(v) {
		return v
	}
	return ""
}

// config is cfg with the database this start opens.
func (s *firstStart) config(cfg *config.Config) *config.Config {
	if s == nil {
		return cfg
	}
	c := *cfg
	c.Database.DSN = s.trial.Path()
	return &c
}

// migrated starts the clock of the rest of the start.
func (s *firstStart) migrated() {
	if s == nil {
		return
	}
	s.limit = time.AfterFunc(updateStartLimit, func() {
		log.Printf("FATAL: %s is not healthy %s after its database was ready; the database is still the one of the version before", version(), updateStartLimit)
		os.Exit(exitFailed)
	})
}

// startCheck is what holds the health check back, nil for none.
func (s *firstStart) startCheck() *kit.StartCheck {
	if s == nil {
		return nil
	}
	return s.check
}

// finish waits until the server answers its own health check at addr and
// puts the new version's database in place.
func (s *firstStart) finish(ctx context.Context, addr net.Addr, db *store.DB) error {
	if s == nil {
		return nil
	}
	_, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return err
	}
	host := "127.0.0.1"
	if a, ok := addr.(*net.TCPAddr); ok && !a.IP.IsUnspecified() {
		host = a.IP.String()
	}
	header := http.Header{kit.StartCheckHeader: {s.check.Token()}}
	for healthVersion(ctx, net.JoinHostPort(host, port), header) != version() {
		select {
		case <-ctx.Done():
			return errors.New("stopped before the new version was healthy")
		case <-time.After(250 * time.Millisecond):
		}
	}
	// The limit holds for this too: the start may end at any moment of it
	if err := s.trial.Commit(ctx, db, s.replaced); err != nil {
		return err
	}
	s.limit.Stop()
	s.check.Done()
	log.Printf("The database of %s is in place; the one from before the update is in %s", version(), updater.BeforeUpdateDir(s.files.DataDir))
	return nil
}

// replaced reports whether another binary took the place of the one that
// runs: 1.0.0's update service puts the version before back so, and then
// stops this one.
func (s *firstStart) replaced() bool {
	now, err := os.Stat(s.exe)
	if err != nil {
		return true
	}
	own, err := os.Stat("/proc/self/exe")
	return err == nil && !os.SameFile(now, own)
}

// end runs last, with the database closed: it drops the copy of a start
// that did not get through, and gives the database back when the version
// before was put back in the moment this one's came into place.
func (s *firstStart) end() {
	if s == nil {
		return
	}
	if s.limit != nil {
		s.limit.Stop()
	}
	if at := s.trial.Committed(); !at.IsZero() {
		if time.Since(at) < undoWithin && s.replaced() {
			undoUpdate(s.files, version())
		}
		return
	}
	s.trial.Drop()
	slowDown(s.began)
	log.Printf("The update did not get through; the database is the one of the version before")
}

// slowDown waits until a failed first start took failSlowly.
func slowDown(began time.Time) { time.Sleep(time.Until(began.Add(failSlowly))) }

func undoUpdate(files dbupdate.Files, to string) {
	done, err := files.Undo(context.Background(), to)
	if err != nil {
		log.Printf("ERROR: the database from before %s could not be put back: %v", to, err)
	} else if done {
		log.Printf("Put back the database from before %s", to)
	}
}

// putDatabaseBack gives the version before its database when a start of a
// pending update gives up after the new version's came into place.
func putDatabaseBack(m updater.Marker) error {
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		return err
	}
	path := sqliteFile(cfg)
	if path == "" {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	lock, err := backup.LockDataDir(cfg.DataDir, true)
	if err != nil {
		return err
	}
	defer lock.Release()
	undoUpdate(dbupdate.FilesOf(path, cfg.DataDir), m.To)
	return nil
}

// finishFirstStart is finish, ended by a signal or a stop.
func finishFirstStart(ctx context.Context, s *firstStart, addr net.Addr, db *store.DB, signals <-chan os.Signal, stop <-chan struct{}) error {
	if s == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.finish(ctx, addr, db) }()
	select {
	case err := <-done:
		return err
	case <-signals:
	case <-stop:
	}
	cancel()
	if err := <-done; err != nil {
		return err
	}
	return errors.New("stopped right after its start")
}
