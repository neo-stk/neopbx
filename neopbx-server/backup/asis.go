package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// AsIsPrefix starts the name of the folder CopyDatabaseAsIs fills.
const AsIsPrefix = "database-as-is-"

// CopyDatabaseAsIs keeps the install's database as it lies, without
// opening it the way the server does: the SQLite file with its -wal and
// -shm files copied as files, or PostgreSQL's schema as pg_dump writes
// it, whatever its migrations. It is the safety copy of a restore whose
// current database the server may not be able to open (an update whose
// migration failed, a database from a newer release, a damaged file).
// The copy goes into a folder of its own in the backup folder; its path
// is returned. A copy that fails leaves no folder behind.
func CopyDatabaseAsIs(ctx context.Context, env Env) (string, error) {
	cfg := env.Config
	dir := filepath.Join(cfg.BackupDir, AsIsPrefix+env.now().UTC().Format("20060102-150405"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := copyDatabaseAsIs(ctx, env, dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("copy the database as it is: %w", err)
	}
	return dir, nil
}

func copyDatabaseAsIs(ctx context.Context, env Env, dir string) error {
	cfg := env.Config
	if cfg.Database.Postgres {
		db, err := store.OpenPostgres(ctx, cfg.Database.DSN)
		if err != nil {
			return err
		}
		defer db.Close()
		_, _, err = dumpPostgres(ctx, db, cfg.Database.DSN, env.tools(), filepath.Join(dir, "database.sql"))
		return err
	}
	src := cfg.DatabasePath
	if cfg.Database.DSN != "" {
		src = cfg.Database.DSN
	}
	copied := 0
	for _, suffix := range []string{"", "-wal", "-shm"} {
		from := src + suffix
		if _, err := os.Stat(from); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := copyFile(from, filepath.Join(dir, filepath.Base(from)), 0o600); err != nil {
			return err
		}
		copied++
	}
	if copied == 0 {
		return fmt.Errorf("there is no database at %s", src)
	}
	return nil
}
