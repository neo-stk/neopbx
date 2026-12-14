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
	"github.com/jackc/pgx/v5/pgxpool"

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
	config, err := pgxpool.ParseConfig(env.Config.Database.DSN)
	if err != nil {
		return errors.New("cannot read the PostgreSQL address; check NEOPBX_DATABASE_URL")
	}
	conn, err := pgx.ConnectConfig(ctx, config.ConnConfig)
	if err != nil {
		return errors.New("cannot connect to PostgreSQL; check the database server and NEOPBX_DATABASE_URL")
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
		old := pgx.Identifier{"neopbx_before_restore_" + plan.AttemptID}.Sanitize()
		if _, err := tx.Exec(ctx, `ALTER SCHEMA `+current+` RENAME TO `+old+`; CREATE SCHEMA `+current+`; SET LOCAL search_path TO `+current); err != nil {
			return err
		}
		for _, migration := range migrations[:version] {
			if _, err := tx.Exec(ctx, migration.SQL); err != nil {
				return fmt.Errorf("build schema at migration %d: %w", migration.Version, err)
			}
		}
		if err := data.load(ctx, tx, file, target); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT version, name FROM schema_migrations ORDER BY version`)
		if err != nil {
			return err
		}
		index := 0
		for rows.Next() {
			var number int
			var name string
			if err := rows.Scan(&number, &name); err != nil || index >= version || number != index+1 || migrations[index].Name != name {
				rows.Close()
				return invalidDump("migration history does not match the backup version")
			}
			index++
		}
		if rows.Err() != nil || index != version {
			return invalidDump("incomplete migration history")
		}
		if _, err := tx.Exec(ctx, `DROP SCHEMA `+old+` CASCADE`); err != nil {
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
		committing = true
		return nil
	})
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

func (data *postgresData) load(ctx context.Context, tx pgx.Tx, file *os.File, schema string) error {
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
	if _, err := tx.Exec(ctx, `TRUNCATE `+strings.Join(names, ", ")); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT format('ALTER TABLE %I.%I ALTER CONSTRAINT %I ', n.nspname, c.relname, f.conname)
		FROM pg_catalog.pg_constraint f JOIN pg_catalog.pg_class c ON c.oid = f.conrelid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND f.contype = 'f' AND NOT f.condeferrable`, schema)
	if err != nil {
		return err
	}
	constraints, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, constraint := range constraints {
		if _, err := tx.Exec(ctx, constraint+`DEFERRABLE`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL DEFERRED`); err != nil {
		return err
	}
	for index, block := range tables {
		reader := io.NewSectionReader(file, block.start, block.size)
		if _, err := tx.Conn().PgConn().CopyFrom(ctx, reader, `COPY `+names[index]+` FROM STDIN`); err != nil {
			return postgresLoadError(err, "rows for "+names[index])
		}
	}
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
		return postgresLoadError(err, "references between tables")
	}
	for _, constraint := range constraints {
		if _, err := tx.Exec(ctx, constraint+`NOT DEFERRABLE`); err != nil {
			return err
		}
	}
	rows, err = tx.Query(ctx, `SELECT seq.relname, tab.relname, col.attname
		FROM pg_catalog.pg_class seq JOIN pg_catalog.pg_namespace ns ON ns.oid = seq.relnamespace
		JOIN pg_catalog.pg_depend dep ON dep.objid = seq.oid AND dep.deptype IN ('a', 'i')
			AND dep.classid = 'pg_catalog.pg_class'::regclass AND dep.refclassid = dep.classid
		JOIN pg_catalog.pg_class tab ON tab.oid = dep.refobjid AND tab.relnamespace = ns.oid
		JOIN pg_catalog.pg_attribute col ON col.attrelid = tab.oid AND col.attnum = dep.refobjsubid
		WHERE ns.nspname = $1 AND seq.relkind = 'S' ORDER BY seq.relname`, schema)
	if err != nil {
		return err
	}
	type ownedSequence struct{ Name, Table, Column string }
	owners, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ownedSequence])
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
		return invalidDump("invalid " + item + " (SQLSTATE " + pgErr.Code + ")")
	}
	return &postgresLoadFailure{item: item, cause: err}
}

type postgresLoadFailure struct {
	item  string
	cause error
}

func (failure *postgresLoadFailure) Error() string {
	return "PostgreSQL could not load " + failure.item + "; check the database and connection and try again"
}

func (failure *postgresLoadFailure) Unwrap() error { return failure.cause }
