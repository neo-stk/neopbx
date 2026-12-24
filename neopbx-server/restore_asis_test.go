package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A restore with --database-as-is puts a backup back over a database the
// server cannot open: one a newer release migrated, or a damaged file. The
// database is kept as it lay, and the restored one opens (the Docker
// manager's rollback after an update whose migration failed, review 90 of
// #2290).
func TestARestoreAsIsPutsABackupOverADatabaseThatDoesNotOpen(t *testing.T) {
	for name, damage := range map[string]func(t *testing.T, db string){
		"from a newer release": func(t *testing.T, db string) {
			s, err := store.OpenSQLite(db)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Exec(context.Background(), `INSERT INTO schema_migrations (version, name, applied_at) VALUES (9999, 'from_the_future', '2026-12-17T00:00:00.000Z')`); err != nil {
				t.Fatal(err)
			}
			s.Close()
		},
		"truncated": func(t *testing.T, db string) {
			_ = os.Remove(db + "-wal")
			_ = os.Remove(db + "-shm")
			if err := os.Truncate(db, 1000); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := isolate(t)
			startFromMigrated(t)
			var out, errOut bytes.Buffer
			if code := run([]string{"backup", "--name", "before"}, &out, &errOut); code != 0 {
				t.Fatalf("backup: %d %s %s", code, out.String(), errOut.String())
			}
			file := regexp.MustCompile(`Wrote (\S+\.tar) `).FindStringSubmatch(out.String())
			if file == nil {
				t.Fatalf("no file in %q", out.String())
			}
			db := filepath.Join(dir, "neopbx.db")
			damage(t, db)
			damaged, err := os.ReadFile(db)
			if err != nil {
				t.Fatal(err)
			}
			// The restore as it was before refuses: it opens the database
			out.Reset()
			errOut.Reset()
			if code := run([]string{"restore", file[1], "--yes"}, &out, &errOut); code == 0 {
				t.Fatalf("a plain restore went through over a database that does not open: %s", out.String())
			}
			out.Reset()
			errOut.Reset()
			if code := run([]string{"restore", file[1], "--database-as-is"}, &out, &errOut); code != exitUsage || !strings.Contains(errOut.String(), "--yes") {
				t.Errorf("--database-as-is without --yes: %d %s", code, errOut.String())
			}
			out.Reset()
			errOut.Reset()
			if code := run([]string{"restore", file[1], "--yes", "--database-as-is"}, &out, &errOut); code != 0 {
				t.Fatalf("restore as is: %d %s %s", code, out.String(), errOut.String())
			}
			kept := regexp.MustCompile(`Kept the database as it was in (\S+)\.`).FindStringSubmatch(out.String())
			if kept == nil || !strings.HasPrefix(filepath.Base(kept[1]), backup.AsIsPrefix) {
				t.Fatalf("the output names no copy: %q", out.String())
			}
			copied, err := os.ReadFile(filepath.Join(kept[1], "neopbx.db"))
			if err != nil || !bytes.Equal(copied, damaged) {
				t.Errorf("the copy is not the database as it lay: %v", err)
			}
			cfg, err := config.Load(os.Getenv, nil)
			if err != nil {
				t.Fatal(err)
			}
			s, err := store.Open(context.Background(), cfg.Database, cfg.DatabasePath)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if _, err := s.Migrate(context.Background()); err != nil {
				t.Errorf("the restored database does not open: %v", err)
			}
		})
	}
}

// On PostgreSQL the database the server cannot open is kept by pg_dump,
// which does not look at the schema's version.
func TestARestoreAsIsOverAPostgresDatabaseFromANewerRelease(t *testing.T) {
	isolate(t)
	t.Setenv("NEOPBX_DATABASE_URL", migratedPostgres(t))
	t.Setenv("NEOPBX_POSTGRES_BIN_DIR", os.Getenv("NEOPBX_TEST_POSTGRES_BIN_DIR"))
	var out, errOut bytes.Buffer
	if code := run([]string{"backup", "--name", "before"}, &out, &errOut); code != 0 {
		t.Fatalf("backup: %d %s %s", code, out.String(), errOut.String())
	}
	file := regexp.MustCompile(`Wrote (\S+\.tar) `).FindStringSubmatch(out.String())
	if file == nil {
		t.Fatalf("no file in %q", out.String())
	}
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(context.Background(), cfg.Database, cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exec(context.Background(), `INSERT INTO schema_migrations (version, name, applied_at) VALUES (9999, 'from_the_future', NOW())`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	out.Reset()
	errOut.Reset()
	if code := run([]string{"restore", file[1], "--yes"}, &out, &errOut); code == 0 {
		t.Fatalf("a plain restore went through over a database from a newer release: %s", out.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"restore", file[1], "--yes", "--database-as-is"}, &out, &errOut); code != 0 {
		t.Fatalf("restore as is: %d %s %s", code, out.String(), errOut.String())
	}
	kept := regexp.MustCompile(`Kept the database as it was in (\S+)\.`).FindStringSubmatch(out.String())
	if kept == nil {
		t.Fatalf("the output names no copy: %q", out.String())
	}
	dump, err := os.ReadFile(filepath.Join(kept[1], "database.sql"))
	if err != nil || !bytes.Contains(dump, []byte("from_the_future")) {
		t.Errorf("the dump is not the database as it lay: %v", err)
	}
	s, err = store.Open(context.Background(), cfg.Database, cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Migrate(context.Background()); err != nil {
		t.Errorf("the restored database does not open: %v", err)
	}
}
