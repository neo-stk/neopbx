package store

import (
	"context"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The tables come from numbered migrations, one folder per dialect:
//
//	migrations/sqlite/0001_start.sql
//	migrations/postgres/0001_start.sql
//
// A file is named NNNN_name.sql: four digits, counting up from 0001
// without a gap, and a name in lower case letters, digits and
// underscores. Both folders hold the same numbers with the same names,
// and after the last migration both dialects have the same tables with the
// same columns (migrations_test.go checks both).
//
// Migrate applies the files the database has not seen, in order, each in
// its own transaction together with its row in schema_migrations. A file
// that fails leaves the database as it was before that file. A database
// whose schema_migrations names a version this binary does not have was
// written by a newer release, and Migrate refuses it (ErrDatabaseNewer).
//
// A file holds statements separated by semicolons. Quotes and -- comments
// may hold semicolons; dollar-quoted bodies are not supported. Migrations
// are never edited once merged: a change is a new file.

//go:embed migrations
var migrationFiles embed.FS

// logComponent prefixes the store's log lines.
const logComponent = "store"

// Migration is one numbered file.
type Migration struct {
	Version int
	Name    string
	// SQL is the file's text.
	SQL string
}

// ErrDatabaseNewer is returned by Migrate for a database that a newer
// release migrated.
var ErrDatabaseNewer = errors.New("the database was set up by a newer release of NeoPBX")

var migrationName = regexp.MustCompile(`^([0-9]{4})_([a-z0-9_]+)\.sql$`)

// Migrations reads the migrations of a dialect, in order. It fails when a
// file name breaks the rules or a number is missing.
func Migrations(dialect Dialect) ([]Migration, error) {
	return readMigrations(migrationFiles, path.Join("migrations", dialect.String()))
}

func readMigrations(fsys fs.FS, dir string) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	var out []Migration
	for _, e := range entries {
		if e.IsDir() || e.Name() == ".gitkeep" {
			continue
		}
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration %s/%s: the name is not NNNN_name.sql", dir, e.Name())
		}
		version, _ := strconv.Atoi(m[1])
		text, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", e.Name(), err)
		}
		out = append(out, Migration{Version: version, Name: m[2], SQL: string(text)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	for i, m := range out {
		if m.Version != i+1 {
			return nil, fmt.Errorf("migrations in %s: expected number %04d, found %04d_%s", dir, i+1, m.Version, m.Name)
		}
	}
	return out, nil
}

// Applied is a migration the database has, as schema_migrations records
// it.
type Applied struct {
	Version   int
	Name      string
	AppliedAt time.Time
}

// MigrateResult says what Migrate did.
type MigrateResult struct {
	// From is the version before, 0 for a new database; To the version
	// after.
	From, To int
	// Applied are the migrations this run applied, in order.
	Applied []Migration
}

// Migrate brings the database to the newest migration this binary has.
// On PostgreSQL it holds an advisory lock for the current schema while it
// runs, so two processes that start together migrate one after the other.
func (d *DB) Migrate(ctx context.Context) (MigrateResult, error) {
	all, err := Migrations(d.dialect)
	if err != nil {
		return MigrateResult{}, err
	}
	return d.migrate(ctx, all)
}

// MigrateTo brings a new database to the migration version and no further, for
// the rows of a backup from then.
func (d *DB) MigrateTo(ctx context.Context, version int) error {
	all, err := Migrations(d.dialect)
	if err != nil {
		return err
	}
	if version < 1 || version > len(all) {
		return fmt.Errorf("there is no migration %d", version)
	}
	for _, m := range all[:version] {
		if err := d.apply(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) migrate(ctx context.Context, all []Migration) (MigrateResult, error) {
	unlock, err := d.lockMigrations(ctx)
	if err != nil {
		return MigrateResult{}, err
	}
	defer unlock()

	applied, err := d.AppliedMigrations(ctx)
	if err != nil {
		return MigrateResult{}, err
	}
	res := MigrateResult{From: len(applied)}
	for i, a := range applied {
		if a.Version > len(all) {
			return res, fmt.Errorf("%w: it is at migration %04d_%s and this binary knows only up to %04d. Install that release or a newer one", ErrDatabaseNewer, a.Version, a.Name, len(all))
		}
		if a.Version != i+1 || all[i].Name != a.Name {
			return res, fmt.Errorf("the database's migration %04d_%s does not match this binary's %04d_%s", a.Version, a.Name, all[i].Version, all[i].Name)
		}
	}
	for _, m := range all[len(applied):] {
		if err := d.apply(ctx, m); err != nil {
			return res, err
		}
		logging.Logf(logComponent, "Applied migration %04d_%s", m.Version, m.Name)
		res.Applied = append(res.Applied, m)
	}
	res.To = len(all)
	return res, nil
}

// apply runs one migration and records it, in one transaction.
func (d *DB) apply(ctx context.Context, m Migration) error {
	return d.InTx(ctx, func(tx *Tx) error {
		for _, stmt := range splitStatements(m.SQL) {
			if _, err := tx.tx.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("migration %04d_%s: %w\nstatement: %s", m.Version, m.Name, err, stmt)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
			m.Version, m.Name, TimeValue(time.Now())); err != nil {
			return fmt.Errorf("migration %04d_%s: record it: %w", m.Version, m.Name, err)
		}
		return nil
	})
}

// AppliedMigrations lists what schema_migrations records, by version; none
// for a database without the table.
func (d *DB) AppliedMigrations(ctx context.Context) ([]Applied, error) {
	exists, err := d.TableExists(ctx, "schema_migrations")
	if err != nil || !exists {
		return nil, err
	}
	rows, err := d.Query(ctx, `SELECT version, name, applied_at FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	defer rows.Close()
	var out []Applied
	for rows.Next() {
		var a Applied
		var at httpx.Time
		if err := rows.Scan(&a.Version, &a.Name, &at); err != nil {
			return nil, fmt.Errorf("read schema_migrations: %w", err)
		}
		a.AppliedAt = at.Time
		out = append(out, a)
	}
	return out, rows.Err()
}

// TableExists reports whether the database has a table of that name (in
// the current schema on PostgreSQL).
func (d *DB) TableExists(ctx context.Context, name string) (bool, error) {
	q := d.Pick(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
		`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = ?`,
	)
	var n int
	if err := d.QueryRow(ctx, q, name).Scan(&n); err != nil {
		return false, fmt.Errorf("look for table %s: %w", name, err)
	}
	return n > 0, nil
}

// Column is one column of a table, as Columns reports it.
type Column struct {
	Name    string
	NotNull bool
}

// Tables lists the tables of the database, without SQLite's own, sorted.
func (d *DB) Tables(ctx context.Context) ([]string, error) {
	q := d.Pick(
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`,
		`SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' ORDER BY table_name`,
	)
	rows, err := d.Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// Columns lists the columns of a table, sorted by name.
func (d *DB) Columns(ctx context.Context, table string) ([]Column, error) {
	var out []Column
	if d.dialect == SQLite {
		rows, err := d.Query(ctx, `SELECT name, "notnull", pk FROM pragma_table_info(?)`, table)
		if err != nil {
			return nil, fmt.Errorf("columns of %s: %w", table, err)
		}
		defer rows.Close()
		for rows.Next() {
			var c Column
			var notNull, pk int
			if err := rows.Scan(&c.Name, &notNull, &pk); err != nil {
				return nil, err
			}
			// A primary key column is NOT NULL on PostgreSQL whatever it
			// says; on SQLite only an INTEGER PRIMARY KEY is.
			c.NotNull = notNull == 1 || pk > 0
			out = append(out, c)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		rows, err := d.Query(ctx, `SELECT column_name, is_nullable FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ?`, table)
		if err != nil {
			return nil, fmt.Errorf("columns of %s: %w", table, err)
		}
		defer rows.Close()
		for rows.Next() {
			var c Column
			var nullable string
			if err := rows.Scan(&c.Name, &nullable); err != nil {
				return nil, err
			}
			c.NotNull = nullable == "NO"
			out = append(out, c)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// migrationLockClass is the first key of the PostgreSQL advisory lock
// Migrate holds; the second is the hash of the current schema, so tests in
// their own schemas do not wait for each other.
const migrationLockClass = 1314150488

// lockMigrations takes the migration lock on PostgreSQL and returns the
// function that releases it. The lock is held on its own connection. On
// SQLite, where the write connection is the only writer, it takes nothing.
func (d *DB) lockMigrations(ctx context.Context) (unlock func(), err error) {
	if d.dialect != Postgres {
		return func() {}, nil
	}
	conn, err := d.write.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("take the migration lock: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1, hashtext(current_schema()))`, migrationLockClass); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("take the migration lock: %w", err)
	}
	return func() {
		if _, err := conn.ExecContext(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1, hashtext(current_schema()))`, migrationLockClass); err != nil {
			// A connection whose lock cannot be released is closed for
			// good, which releases it too
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
		_ = conn.Close()
	}, nil
}

// splitStatements cuts a migration file into its statements at the
// semicolons outside quotes and -- comments. Statements that hold only
// space and comments are dropped.
func splitStatements(text string) []string {
	var out []string
	start := 0
	keep := func(end int) {
		stmt := strings.TrimSpace(text[start:end])
		if stripComments(stmt) != "" {
			out = append(out, stmt)
		}
	}
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\'' || c == '"':
			i = closingQuote(text, i) - 1
		case c == '-' && i+1 < len(text) && text[i+1] == '-':
			if end := strings.IndexByte(text[i:], '\n'); end >= 0 {
				i += end
			} else {
				i = len(text)
			}
		case c == ';':
			keep(i)
			start = i + 1
		}
	}
	if start < len(text) {
		keep(len(text))
	}
	return out
}

// stripComments drops -- comments and space, to tell an empty statement.
func stripComments(stmt string) string {
	var b strings.Builder
	for _, line := range strings.Split(stmt, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		b.WriteString(strings.TrimSpace(line))
	}
	return b.String()
}

// TimeValue is the value a time column gets on both dialects: RFC 3339 in
// UTC with milliseconds, which sorts as text on SQLite and is read as a
// timestamptz by PostgreSQL. Read such a column into an httpx.Time.
func TimeValue(t time.Time) driver.Valuer { return timeValue(t.UTC()) }

type timeValue time.Time

// Value implements driver.Valuer.
func (v timeValue) Value() (driver.Value, error) {
	return httpx.ISOTime(time.Time(v)), nil
}
