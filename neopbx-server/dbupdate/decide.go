package dbupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Server is a version of the server and how many migrations it has. It opens
// a database with as many or fewer, and refuses one with more. Known 0 is a
// server that does not say.
type Server struct {
	Version string
	Known   int
}

func (s Server) opens(migrations int) bool { return s.Version != "" && s.Known >= migrations }

// Plan is what a start does with the database.
type Plan struct {
	// First is the first start of a version: it runs on a copy (Begin).
	First bool
	// Keep says that the database from before takes the kept one's place,
	// and From which version it belongs to, "" when nothing tells.
	Keep bool
	From string
}

// Decide looks what the start of now does. ask answers the older version whose
// binary lies beside this one; it is asked only when the answer counts, since
// it runs that binary. lastRan is the version that ran last.
//
// Whose database it is, its migrations say: before's, when before can open it.
// A plain rollback and a way forward again, or a binary put in place by hand,
// leave the database of a newer version beside an older binary. The kept
// database is never replaced by one that the version named with it could not
// open, and never by one of an unknown version.
func (f Files) Decide(ctx context.Context, now Server, ask func() Server, lastRan string) (Plan, error) {
	have, err := Migrations(ctx, f.DB)
	if err != nil {
		return Plan{}, err
	}
	// A new database, one that Migrate refuses, or no first start
	if have == 0 || have > now.Known || have == now.Known && (lastRan == now.Version || f.Fresh(now.Version)) {
		return Plan{}, nil
	}
	before := ask()
	switch {
	case before.opens(have):
		return Plan{First: true, Keep: true, From: before.Version}, nil
	case have < now.Known:
		kept, err := f.usable(ctx, before)
		return Plan{First: true, Keep: !kept}, err
	}
	return Plan{}, nil
}

// usable reports whether there is a kept database that is worth keeping: not
// one named after before that before cannot open.
func (f Files) usable(ctx context.Context, before Server) (bool, error) {
	i := f.Kept()
	name := filepath.Base(f.DB)
	if i != nil {
		if i.Deleted != nil {
			return false, nil
		}
		name = filepath.Base(i.File)
	}
	path := filepath.Join(f.kept(), name)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if i == nil || i.From != before.Version || before.Known == 0 {
		return true, nil
	}
	have, err := MigrationsOf(ctx, path)
	return err == nil && before.opens(have), nil
}

// MigrationsOf is Migrations for a kept database, which it does not write to,
// not even the header or a log beside it. It refuses one with a log, whose last
// changes it would not see.
func MigrationsOf(ctx context.Context, path string) (int, error) {
	if info, err := os.Stat(path + "-wal"); err == nil && info.Size() > 0 {
		return 0, errors.New("the database has a log beside it")
	}
	return migrationsIn(ctx, path, "&mode=ro&immutable=1")
}

// Migrations is how many migrations a SQLite database has, 0 for a new one.
func Migrations(ctx context.Context, path string) (int, error) {
	return migrationsIn(ctx, path, "")
}

func migrationsIn(ctx context.Context, path, options string) (int, error) {
	h, err := openRaw(path, options)
	if err != nil {
		return 0, err
	}
	defer h.Close()
	var tables, n int
	if err := h.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'`).Scan(&tables); err != nil {
		return 0, fmt.Errorf("read the migrations: %w", err)
	}
	if tables == 0 {
		return 0, nil
	}
	if err := h.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
		return 0, fmt.Errorf("read the migrations: %w", err)
	}
	return n, nil
}
