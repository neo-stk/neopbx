// Package storetest gives tests a database: SQLite always, and PostgreSQL
// too when NEOPBX_TEST_POSTGRES_DSN names a server. Each test gets its own
// file or its own schema.
package storetest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// PostgresEnv is the environment variable with the address of a
// PostgreSQL server tests may use.
const PostgresEnv = "NEOPBX_TEST_POSTGRES_DSN"

// SQLite returns an empty SQLite database in the test's temp directory.
func SQLite(t testing.TB) *store.DB {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "neopbx.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// Postgres returns an empty database in a fresh schema of the server
// NEOPBX_TEST_POSTGRES_DSN names, or skips the test when it is not set.
// The schema is dropped when the test ends.
func Postgres(t testing.TB) *store.DB {
	t.Helper()
	return PostgresHandles(t, 1)[0]
}

// PostgresHandles is Postgres with n handles on the same fresh schema, as
// n server processes on one database would have.
func PostgresHandles(t testing.TB, n int) []*store.DB {
	t.Helper()
	dsn := os.Getenv(PostgresEnv)
	if dsn == "" {
		t.Skipf("%s is not set", PostgresEnv)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	schema := "t_" + hex.EncodeToString(suffix)

	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect to postgres: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatalf("create schema: %v", err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	var dbs []*store.DB
	t.Cleanup(func() {
		for _, db := range dbs {
			_ = db.Close()
		}
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer dropCancel()
		_, _ = admin.Exec(dropCtx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	for range n {
		db, err := store.OpenPostgresConfig(ctx, cfg.Copy())
		if err != nil {
			t.Fatalf("open postgres: %v", err)
		}
		dbs = append(dbs, db)
	}
	return dbs
}

// Each runs fn once per database: as subtest "sqlite", and as subtest
// "postgres" (skipped without a server).
func Each(t *testing.T, fn func(t *testing.T, db *store.DB)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) { fn(t, SQLite(t)) })
	t.Run("postgres", func(t *testing.T) { fn(t, Postgres(t)) })
}

// Migrated is SQLite with every migration applied, for tests of parts
// that read and write the server's tables: a copy of a migrated template
// (template.go).
func Migrated(t testing.TB) *store.DB {
	t.Helper()
	return sqliteMigrated(t)
}

// PostgresMigrated is Postgres with every migration applied: a database
// of its own, copied from a migrated template and dropped when the test
// ends. It skips the test when NEOPBX_TEST_POSTGRES_DSN is not set. When
// the account may not make databases, it migrates a fresh schema instead.
func PostgresMigrated(t testing.TB) *store.DB {
	t.Helper()
	dsn := os.Getenv(PostgresEnv)
	if dsn == "" {
		t.Skipf("%s is not set", PostgresEnv)
	}
	if db := postgresMigrated(t, dsn); db != nil {
		return db
	}
	db := Postgres(t)
	if _, err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// EachMigrated is Each with every migration applied to both databases.
func EachMigrated(t *testing.T, fn func(t *testing.T, db *store.DB)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) { fn(t, Migrated(t)) })
	t.Run("postgres", func(t *testing.T) { fn(t, PostgresMigrated(t)) })
}
