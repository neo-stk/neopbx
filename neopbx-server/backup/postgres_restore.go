package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

type ExtensionError struct {
	Extension string
	Schema    string
}

func (failure *ExtensionError) Error() string {
	return fmt.Sprintf("PostgreSQL extension %q uses schema %q; move it and its objects to another schema or give NeoPBX a schema of its own before restoring", failure.Extension, failure.Schema)
}

const restoreTargetSQL = `SELECT n.nspname, COALESCE((
	SELECT e.extname FROM pg_catalog.pg_extension e
	WHERE e.extnamespace = n.oid OR EXISTS (
		SELECT 1 FROM pg_catalog.pg_depend member
		LEFT JOIN pg_catalog.pg_depend location ON location.classid = member.classid
			AND location.objid = member.objid AND location.refclassid = 'pg_catalog.pg_namespace'::regclass
		WHERE member.refclassid = 'pg_catalog.pg_extension'::regclass AND member.refobjid = e.oid
			AND member.deptype = 'e' AND (location.refobjid = n.oid OR
				(member.classid = 'pg_catalog.pg_namespace'::regclass AND member.objid = n.oid)))
	ORDER BY e.extname LIMIT 1), '')
	FROM pg_catalog.pg_namespace n WHERE n.nspname = current_schema()`

func restoreTarget(row pgx.Row) (string, error) {
	var target ExtensionError
	if err := row.Scan(&target.Schema, &target.Extension); err != nil {
		return "", fmt.Errorf("check the PostgreSQL restore schema: %w", err)
	}
	if target.Extension != "" {
		return "", &target
	}
	return target.Schema, nil
}

func CheckRestoreTarget(ctx context.Context, env Env) error {
	if !env.Config.Database.Postgres {
		return nil
	}
	db := env.Store
	if db == nil {
		var err error
		db, err = store.OpenPostgres(ctx, env.Config.Database.DSN)
		if err != nil {
			return err
		}
		defer db.Close()
	}
	_, err := restoreTarget(db.QueryRow(ctx, restoreTargetSQL))
	return err
}

func restorePostgres(ctx context.Context, env Env, plan *Plan) error {
	migrations, err := store.Migrations(store.Postgres)
	if err != nil {
		return err
	}
	version := plan.Backup.SchemaVersion
	if version < 1 || version > len(migrations) {
		return invalidDump("unknown schema version")
	}
	file, err := os.Open(plan.Postgres.Dump)
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := readPostgresData(ctx, file, plan.Postgres.Schema)
	if err != nil {
		return err
	}
	conn, err := connectPostgres(ctx, env.Config.Database.DSN)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	committing := false
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended($1, 0))`, restoreMarker(plan.AttemptID)); err != nil {
			return err
		}
		target, err := restoreTarget(tx.QueryRow(ctx, restoreTargetSQL))
		if err != nil {
			return err
		}
		current := pgx.Identifier{target}.Sanitize()
		old := pgx.Identifier{oldSchemaPrefix + plan.AttemptID}.Sanitize()
		if _, err := tx.Exec(ctx, `ALTER SCHEMA `+current+` RENAME TO `+old+`; CREATE SCHEMA `+current+`; SET LOCAL search_path TO `+current); err != nil {
			return err
		}
		if err := buildPostgres(ctx, tx, migrations[:version]); err != nil {
			return err
		}
		if err := data.load(ctx, tx, tx.Conn(), file, target); err != nil {
			return err
		}
		if err := checkHistory(ctx, tx, migrations[:version]); err != nil {
			return err
		}
		// The old schema stays until this transaction is committed
		// (DropOldSchemas)
		if _, err := tx.Exec(ctx, `COMMENT ON SCHEMA `+old+` IS $1`, pgx.QueryExecModeSimpleProtocol, oldSchemaMark(target)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `COMMENT ON SCHEMA `+current+` IS $1`, pgx.QueryExecModeSimpleProtocol, restoreMarker(plan.AttemptID)); err != nil {
			return err
		}
		plan.Backup.SkippedPostgresLines = data.skipped
		plan.Backup.AdjustedPostgresSequences = data.adjusted
		if err := writePlan(env.Config.DataDir, plan); err != nil {
			return err
		}
		if err := hit("before commit"); err != nil {
			return err
		}
		committing = true
		return nil
	})
	if outOfLockMemory(err) {
		err = &lockMemoryError{cause: err}
	}
	if err == nil {
		err = hit("commit reply")
	}
	if err == nil || !committing {
		return err
	}
	committed, checkErr := postgresCommitted(ctx, env, plan.AttemptID)
	if checkErr != nil {
		return errCommitUnknown
	}
	if !committed {
		return fmt.Errorf("PostgreSQL did not commit the restore; check the database connection and try again: %w", err)
	}
	return nil
}

// buildPostgres makes the tables of the migrations in the current schema.
func buildPostgres(ctx context.Context, tx pgx.Tx, migrations []store.Migration) error {
	for _, migration := range migrations {
		if _, err := tx.Exec(ctx, migration.SQL); err != nil {
			return fmt.Errorf("build schema at migration %d: %w", migration.Version, err)
		}
	}
	return nil
}

// checkHistory checks that the loaded schema_migrations names the migrations.
func checkHistory(ctx context.Context, tx pgx.Tx, migrations []store.Migration) error {
	rows, err := tx.Query(ctx, `SELECT version, name FROM schema_migrations ORDER BY version`)
	if err != nil {
		return err
	}
	defer rows.Close()
	return sameHistory(rows, migrations)
}

// sameHistory checks the versions and names of schema_migrations, in order.
func sameHistory(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}, migrations []store.Migration) error {
	index := 0
	for rows.Next() {
		var number int
		var name string
		if err := rows.Scan(&number, &name); err != nil || index >= len(migrations) || number != index+1 || migrations[index].Name != name {
			return invalidDump("migration history does not match the backup version")
		}
		index++
	}
	if rows.Err() != nil || index != len(migrations) {
		return invalidDump("incomplete migration history")
	}
	return nil
}

// ownedSequence counts up a column of a table.
type ownedSequence struct{ Name, Table, Column string }

// ownedSequences are the sequences of a schema that belong to a column.
func ownedSequences(ctx context.Context, tx queries, schema string) ([]ownedSequence, error) {
	rows, err := tx.Query(ctx, `SELECT seq.relname, tab.relname, col.attname
		FROM pg_catalog.pg_class seq JOIN pg_catalog.pg_namespace ns ON ns.oid = seq.relnamespace
		JOIN pg_catalog.pg_depend dep ON dep.objid = seq.oid AND dep.deptype IN ('a', 'i')
			AND dep.classid = 'pg_catalog.pg_class'::regclass AND dep.refclassid = dep.classid
		JOIN pg_catalog.pg_class tab ON tab.oid = dep.refobjid AND tab.relnamespace = ns.oid
		JOIN pg_catalog.pg_attribute col ON col.attrelid = tab.oid AND col.attnum = dep.refobjsubid
		WHERE ns.nspname = $1 AND seq.relkind = 'S' ORDER BY seq.relname`, schema)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ownedSequence])
}

// queries is a transaction, or a connection on which each statement is one.
type queries interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// load puts the rows of a dump into the tables of schema with tx, whose
// connection is conn.
func (data *postgresData) load(ctx context.Context, tx queries, conn *pgx.Conn, file *os.File, schema string) error {
	rows, err := tx.Query(ctx, `SELECT c.relname, c.relkind::text, COALESCE(string_agg(a.attname, ', ' ORDER BY a.attnum), '')
		FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE n.nspname = $1 AND c.relkind IN ('r', 'S') GROUP BY c.oid ORDER BY c.relname`, schema)
	if err != nil {
		return err
	}
	var names []string
	var tables []copyBlock
	sequences := make(map[string]sequencePosition)
	for rows.Next() {
		var name, kind, columns string
		if err := rows.Scan(&name, &kind, &columns); err != nil {
			return err
		}
		qualified := pgx.Identifier{schema, name}.Sanitize()
		if kind == "S" {
			position, ok := data.sequences[name]
			if !ok {
				rows.Close()
				return invalidDump("missing sequence position for " + name)
			}
			sequences[name] = position
			delete(data.sequences, name)
			continue
		}
		block, ok := data.tables[name]
		if !ok || block.columns != columns {
			rows.Close()
			return invalidDump("missing or incompatible columns for " + name)
		}
		names = append(names, qualified)
		tables = append(tables, block)
		delete(data.tables, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, block := range data.tables {
		data.skipped["COPY"]++
		data.skipped["table_rows"] += block.rows
	}
	if len(data.sequences) > 0 {
		data.skipped["sequence_positions"] = len(data.sequences)
	}
	// The references go while the rows come and are checked a table at a time
	// when they are back: PostgreSQL checks them row by row otherwise, which
	// takes minutes on a large database.
	rows, err = tx.Query(ctx, `SELECT format('ALTER TABLE %I.%I DROP CONSTRAINT %I', n.nspname, c.relname, f.conname),
			format('ALTER TABLE %I.%I ADD CONSTRAINT %I %s', n.nspname, c.relname, f.conname, pg_catalog.pg_get_constraintdef(f.oid))
		FROM pg_catalog.pg_constraint f JOIN pg_catalog.pg_class c ON c.oid = f.conrelid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND f.contype = 'f' ORDER BY f.oid`, schema)
	if err != nil {
		return err
	}
	type reference struct{ Drop, Add string }
	references, err := pgx.CollectRows(rows, pgx.RowToStructByPos[reference])
	if err != nil {
		return err
	}
	for _, r := range references {
		if _, err := tx.Exec(ctx, r.Drop); err != nil {
			return err
		}
	}
	for index, block := range tables {
		// Some migrations put rows into a new table
		if _, err := tx.Exec(ctx, `TRUNCATE `+names[index]); err != nil {
			return postgresLoadError(err, "rows for "+names[index])
		}
		reader := io.NewSectionReader(file, block.start, block.size)
		if _, err := conn.PgConn().CopyFrom(ctx, reader, `COPY `+names[index]+` FROM STDIN`); err != nil {
			return postgresLoadError(err, "rows for "+names[index])
		}
	}
	for _, r := range references {
		if _, err := tx.Exec(ctx, r.Add); err != nil {
			return postgresLoadError(err, "references between tables")
		}
	}
	owners, err := ownedSequences(ctx, tx, schema)
	if err != nil {
		return err
	}
	for _, owner := range owners {
		query := `SELECT max(` + pgx.Identifier{owner.Column}.Sanitize() + `) FROM ` + pgx.Identifier{schema, owner.Table}.Sanitize()
		var highest *int64
		if err := tx.QueryRow(ctx, query).Scan(&highest); err != nil {
			return err
		}
		position := sequences[owner.Name]
		if highest != nil && (position.value < *highest || position.value == *highest && !position.called) {
			sequences[owner.Name] = sequencePosition{value: *highest, called: true}
			data.adjusted = append(data.adjusted, owner.Name)
		}
	}
	for name, position := range sequences {
		qualified := pgx.Identifier{schema, name}.Sanitize()
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.setval($1::text::regclass, $2, $3)`, qualified, position.value, position.called); err != nil {
			return postgresLoadError(err, "sequence position for "+name)
		}
	}
	return nil
}

func postgresLoadError(err error, item string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23")) {
		return &refusedRows{error: invalidDump("invalid " + item + " (SQLSTATE " + pgErr.Code + ")"), cause: pgErr}
	}
	return &postgresLoadFailure{item: item, cause: err}
}

// refusedRows are rows PostgreSQL does not take. Its own words, in cause, can
// hold values of them.
type refusedRows struct {
	error
	cause *pgconn.PgError
}

func (refused *refusedRows) Unwrap() []error { return []error{refused.error, refused.cause} }

type postgresLoadFailure struct {
	item  string
	cause error
}

func (failure *postgresLoadFailure) Error() string {
	return "PostgreSQL could not load " + failure.item + "; check the database and connection and try again"
}

func (failure *postgresLoadFailure) Unwrap() error { return failure.cause }
