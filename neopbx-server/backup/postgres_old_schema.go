package backup

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// oldSchemaPrefix begins the name a restore gives the schema it replaces;
// the attempt's ID follows.
const oldSchemaPrefix = "neopbx_before_restore_"

// oldSchemaMark is the comment on a replaced schema. It names the schema
// it was, so a server drops only its own among those of one database.
func oldSchemaMark(schema string) string { return "neopbx data before a restore of schema " + schema }

// restoreLocks is the max_locks_per_transaction to set when PostgreSQL's
// lock table is too small: four times the default.
const restoreLocks = 256

// lockMemoryError is PostgreSQL's "out of shared memory" (SQLSTATE 53200)
// in words that say what to change.
type lockMemoryError struct{ cause error }

func (e *lockMemoryError) Error() string {
	return fmt.Sprintf("PostgreSQL's lock table is full (out of shared memory, SQLSTATE 53200). A restore locks every table and index it makes. "+
		"Set max_locks_per_transaction = %d in postgresql.conf, restart PostgreSQL and start the restore again; the data from before is unchanged", restoreLocks)
}

func (e *lockMemoryError) Unwrap() error { return e.cause }

// outOfLockMemory reports a full lock table. PostgreSQL has the same
// SQLSTATE for any lack of memory; only the hint, in every language, names
// the setting.
func outOfLockMemory(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "53200" && strings.Contains(pgErr.Hint, "max_locks_per_transaction")
}

func connectPostgres(ctx context.Context, dsn string) (*pgx.Conn, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("cannot read the PostgreSQL address; check NEOPBX_DATABASE_URL")
	}
	conn, err := pgx.ConnectConfig(ctx, config.ConnConfig)
	if err != nil {
		return nil, errors.New("cannot connect to PostgreSQL; check the database server and NEOPBX_DATABASE_URL")
	}
	return conn, nil
}

// DropOldSchemas deletes the data that restores of this server's schema
// replaced. The restore itself is committed by then: it leaves the old
// schema beside the new one, and dropping it in a transaction of its own
// halves the locks PostgreSQL has to hold at once (#2583). A drop that
// fails costs disk space only, so it is a warning and the next start tries
// again. On SQLite it does nothing.
func DropOldSchemas(ctx context.Context, cfg *config.Config) {
	if !cfg.Database.Postgres {
		return
	}
	if err := dropOldSchemas(ctx, cfg.Database.DSN); err != nil {
		log.Printf("WARN: the data from before the restore is still in PostgreSQL, in a schema named %s...; the next start tries again to delete it: %v", oldSchemaPrefix, err)
	}
}

func dropOldSchemas(ctx context.Context, dsn string) error {
	conn, err := connectPostgres(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	var current *string
	if err := conn.QueryRow(ctx, `SELECT current_schema()::text`).Scan(&current); err != nil || current == nil {
		return err
	}
	rows, err := conn.Query(ctx, `SELECT nspname::text FROM pg_catalog.pg_namespace
		WHERE starts_with(nspname::text, $1) AND nspname <> $2 AND pg_catalog.obj_description(oid, 'pg_namespace') = $3 ORDER BY 1`,
		oldSchemaPrefix, *current, oldSchemaMark(*current))
	if err != nil {
		return err
	}
	old, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	// What a check of a move left when the server was killed
	rows, err = conn.Query(ctx, `SELECT nspname::text FROM pg_catalog.pg_namespace
		WHERE starts_with(nspname::text, $1) AND nspname <> $2 AND pg_catalog.obj_description(oid, 'pg_namespace') = $3`,
		movedSchemaPrefix, *current, movedSchemaMark(*current))
	if err != nil {
		return err
	}
	moved, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, name := range moved {
		if err := dropMoved(ctx, dsn, name); err != nil {
			return err
		}
	}
	for _, name := range old {
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			// Another session that reads the old tables must not hold up
			// the server's start
			if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '30s'`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DROP SCHEMA `+pgx.Identifier{name}.Sanitize()+` CASCADE`); err != nil {
				return err
			}
			return hit("drop old schema")
		})
		if outOfLockMemory(err) {
			return fmt.Errorf("PostgreSQL's lock table is full; set max_locks_per_transaction = %d and restart PostgreSQL: %w", restoreLocks, err)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
