package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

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
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var target, extension string
		if err := tx.QueryRow(ctx, `SELECT n.nspname, COALESCE(e.extname, '') FROM pg_catalog.pg_namespace n
			LEFT JOIN pg_catalog.pg_extension e ON e.extnamespace = n.oid
			WHERE n.nspname = current_schema() ORDER BY e.extname LIMIT 1`).Scan(&target, &extension); err != nil {
			return err
		}
		if extension != "" {
			return fmt.Errorf("PostgreSQL extension %q is installed in schema %q; move it to another schema or give NeoPBX a schema of its own before restoring", extension, target)
		}
		current := pgx.Identifier{target}.Sanitize()
		old := pgx.Identifier{"neopbx_before_restore_" + plan.ID}.Sanitize()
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
		if _, err := tx.Exec(ctx, `COMMENT ON SCHEMA `+current+` IS $1`, pgx.QueryExecModeSimpleProtocol, restoreMarker(plan.ID)); err != nil {
			return err
		}
		plan.Backup.SkippedPostgresLines = data.skipped
		return writePlan(env.Config.DataDir, plan)
	})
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
			sequences[qualified] = position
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
			return invalidDump("unreadable rows for " + names[index])
		}
	}
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
		return invalidDump("inconsistent references between tables")
	}
	for _, constraint := range constraints {
		if _, err := tx.Exec(ctx, constraint+`NOT DEFERRABLE`); err != nil {
			return err
		}
	}
	for name, position := range sequences {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.setval($1::text::regclass, $2, $3)`, name, position.value, position.called); err != nil {
			return invalidDump("invalid sequence position for " + name)
		}
	}
	return nil
}
