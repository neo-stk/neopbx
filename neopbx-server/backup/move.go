package backup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"modernc.org/sqlite"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/sqliteuri"
)

// A backup from SQLite restores into PostgreSQL and the other way round: Stage
// makes a database of this server's kind of the backup's, and everything after
// it goes on as with a backup of the own kind. The tables come from the
// migrations up to the backup's version, the rows from the backup. Both
// directions compare every row at the end, and what does not fit stops the
// restore before anything of the install changes (MoveError).
//
// Rows for PostgreSQL are written as pg_dump writes them, which the swap loads
// (restorePostgres). Stage loads them once itself, into a schema of its own that
// it drops again: a row PostgreSQL refuses shows there and not while the server
// is stopped. The server may run meanwhile, so each step is a transaction of its
// own: one for all would hold most of the locks PostgreSQL has by default.

// Where the moved database is in the staged folder.
const (
	movedSQLiteFile   = "database/moved.db"
	movedPostgresFile = "database/moved.sql"
)

// movedSchemaPrefix begins the name of the schema a move tries its rows in.
const movedSchemaPrefix = "neopbx_move_"

// MoveError is a backup whose database does not go into this server's kind of
// database without loss. It names the place, never a value.
type MoveError struct {
	// To is the database it was to move into.
	To            store.Dialect
	Table, Column string
	Why           string
}

func (e *MoveError) Error() string {
	return fmt.Sprintf("the backup's database cannot move into this server's %s without loss: %s. Nothing was changed", dialectName(e.To), e.place())
}

// place says where and why.
func (e *MoveError) place() string {
	switch {
	case e.Table == "":
		return e.Why
	case e.Column == "":
		return "table " + e.Table + ": " + e.Why
	}
	return "table " + e.Table + ", column " + e.Column + ": " + e.Why
}

// Is makes it an ErrDialect.
func (e *MoveError) Is(target error) bool { return target == ErrDialect }

func dialectName(d store.Dialect) string {
	if d == store.Postgres {
		return "PostgreSQL"
	}
	return "SQLite"
}

// columnKind is what a column holds on both databases.
type columnKind int

const (
	kindText columnKind = iota
	kindInteger
	kindBigint
	kindTime
	kindBytes
)

// postgresKinds are PostgreSQL's types the migrations use, sqliteTypes what
// they are on SQLite.
var (
	postgresKinds = map[string]columnKind{"text": kindText, "integer": kindInteger, "bigint": kindBigint,
		"timestamp with time zone": kindTime, "bytea": kindBytes}
	sqliteTypes = map[columnKind]string{kindText: "TEXT", kindInteger: "INTEGER", kindBigint: "INTEGER", kindTime: "TEXT", kindBytes: "BLOB"}
)

type movedColumn struct {
	name string
	kind columnKind
}

type movedTable struct {
	name    string
	columns []movedColumn
}

func (t movedTable) names(quote bool) string {
	out := make([]string, len(t.columns))
	for i, c := range t.columns {
		if out[i] = c.name; quote {
			out[i] = pgx.Identifier{c.name}.Sanitize()
		}
	}
	return strings.Join(out, ", ")
}

// A row between the two is a value for each column: nil, a string, an int64, a
// time.Time or a []byte. Its line is the one PostgreSQL's COPY has for it, with
// the times in UTC, so equal rows have equal lines.

// appendRow writes the line of a row.
func appendRow(line []byte, t movedTable, row []any) []byte {
	for i, v := range row {
		if i > 0 {
			line = append(line, '\t')
		}
		switch v := v.(type) {
		case nil:
			line = append(line, `\N`...)
		case int64:
			line = strconv.AppendInt(line, v, 10)
		case time.Time:
			line = v.AppendFormat(line, "2006-01-02 15:04:05.999999+00")
		case []byte:
			line = hex.AppendEncode(append(line, `\\x`...), v)
		case string:
			for j := range len(v) {
				if at := strings.IndexByte(copyEscaped, v[j]); at >= 0 {
					line = append(line, '\\', copyEscapes[at])
				} else {
					line = append(line, v[j])
				}
			}
		}
	}
	return append(line, '\n')
}

// The characters COPY escapes, and what follows the backslash.
const (
	copyEscaped = "\\\b\f\n\r\t\v"
	copyEscapes = "\\bfnrtv"
)

// parseRow reads the line of a row, without its line break, into row.
func parseRow(line []byte, t movedTable, row []any) (column, why string) {
	fields := bytes.Split(line, []byte{'\t'})
	if len(fields) != len(t.columns) {
		return "", "a row has another number of columns"
	}
	for i, c := range t.columns {
		if row[i], why = parseField(fields[i], c.kind); why != "" {
			return c.name, why
		}
	}
	return "", ""
}

func parseField(field []byte, kind columnKind) (any, string) {
	if string(field) == `\N` {
		return nil, ""
	}
	text := make([]byte, 0, len(field))
	for i := 0; i < len(field); i++ {
		if field[i] != '\\' {
			text = append(text, field[i])
			continue
		}
		i++
		at := -1
		if i < len(field) {
			at = strings.IndexByte(copyEscapes, field[i])
		}
		if at < 0 {
			return nil, "a value has an escape PostgreSQL does not write"
		}
		text = append(text, copyEscaped[at])
	}
	switch kind {
	case kindInteger, kindBigint:
		n, err := strconv.ParseInt(string(text), 10, 64)
		if err != nil {
			return nil, "a value is no whole number"
		}
		return n, ""
	case kindTime:
		// With the offset of the server's time zone, for times before the
		// zones down to the second
		for _, layout := range []string{"2006-01-02 15:04:05.999999Z07", "2006-01-02 15:04:05.999999Z07:00", "2006-01-02 15:04:05.999999Z07:00:00"} {
			if at, err := time.Parse(layout, string(text)); err == nil {
				return movedTime(at)
			}
		}
		return nil, "a value is no time between the years 1 and 9999"
	case kindBytes:
		raw, ok := bytes.CutPrefix(text, []byte(`\x`))
		out := make([]byte, hex.DecodedLen(len(raw)))
		if _, err := hex.Decode(out, raw); !ok || err != nil {
			return nil, "a value's bytes are not written as hex (bytea_output of the PostgreSQL server)"
		}
		return out, ""
	}
	return string(text), ""
}

// movedTime is a time as both databases hold it: PostgreSQL keeps
// microseconds, and SQLite's texts sort within these years.
func movedTime(at time.Time) (any, string) {
	if at = at.UTC().Truncate(time.Microsecond); at.Year() < 1 || at.Year() > 9999 {
		return nil, "a value is no time between the years 1 and 9999"
	}
	return at, ""
}

// fromSQLite is a value of SQLite, where any column takes a value of any type,
// for a column of PostgreSQL.
func fromSQLite(v any, kind columnKind) (any, string) {
	if v == nil {
		return nil, ""
	}
	raw, isBytes := v.([]byte)
	text, isText := v.(string)
	n, isNumber := v.(int64)
	switch kind {
	case kindBytes:
		if isText {
			return []byte(text), ""
		}
		if isBytes {
			return raw, ""
		}
		return nil, "a value is a number instead of bytes"
	case kindInteger, kindBigint:
		if !isNumber {
			return nil, "a value is no whole number"
		}
		if kind == kindInteger && int64(int32(n)) != n {
			return nil, "a number is larger than PostgreSQL's column takes"
		}
		return n, ""
	}
	if isBytes {
		text = string(raw)
	} else if !isText {
		return nil, "a value is a number instead of text"
	}
	if kind == kindTime {
		at, ok := httpx.ParseStoredTime(text)
		if !ok {
			return nil, "a value is no time"
		}
		return movedTime(at)
	}
	if !utf8.ValidString(text) {
		return nil, "a text is no valid UTF-8"
	}
	if strings.Contains(text, "\x00") {
		return nil, "a text has a zero byte, which PostgreSQL does not take"
	}
	return text, ""
}

// toSQLite is a value as the server writes it on SQLite: times as
// store.TimeValue does, with microseconds only where there are any.
func toSQLite(v any) any {
	at, ok := v.(time.Time)
	if !ok {
		return v
	}
	if at.Nanosecond()%int(time.Millisecond) != 0 {
		return at.Format("2006-01-02T15:04:05.000000Z")
	}
	return httpx.ISOTime(at)
}

// tableSum is what the rows of a table come to, in any order.
type tableSum struct {
	rows int64
	sum  [4]uint64
}

func (s *tableSum) add(line []byte) {
	h := sha256.Sum256(line)
	for i := range s.sum {
		s.sum[i] += binary.LittleEndian.Uint64(h[8*i:])
	}
	s.rows++
}

// compare finds the first table whose rows did not all arrive as they were.
func compare(to store.Dialect, want, got map[string]tableSum) error {
	for _, name := range slices.Sorted(maps.Keys(want)) {
		switch w, g := want[name], got[name]; {
		case w.rows != g.rows:
			return &MoveError{To: to, Table: name, Why: fmt.Sprintf("%d rows arrived of %d", g.rows, w.rows)}
		case w != g:
			return &MoveError{To: to, Table: name, Why: "a value did not arrive as it was"}
		}
	}
	return nil
}

// sameTables checks that the backup has the tables have and no others.
func sameTables(to store.Dialect, want []string, have []string) error {
	for _, name := range have {
		if !slices.Contains(want, name) {
			return &MoveError{To: to, Table: name, Why: "NeoPBX has no such table; make a backup without it, or keep the kind of database"}
		}
	}
	for _, name := range want {
		if !slices.Contains(have, name) {
			return fmt.Errorf("%w: the database lacks the table %s", ErrCorrupt, name)
		}
	}
	return nil
}

// move makes a database of this server's kind of the staged one, which goes.
func (s *Staged) move(ctx context.Context, env Env, dump *postgresData) error {
	from, to := s.db, Database{Dialect: store.SQLite.String(), File: movedSQLiteFile}
	src := filepath.Join(s.Dir, filepath.FromSlash(from.File))
	var err error
	if env.Config.Database.Postgres {
		to = Database{Dialect: store.Postgres.String(), File: movedPostgresFile}
		s.schema, err = moveToPostgres(ctx, env.Config.Database.DSN, src, s.Manifest.SchemaVersion, filepath.Join(s.Dir, filepath.FromSlash(to.File)))
	} else {
		err = moveToSQLite(ctx, src, dump, s.Manifest.SchemaVersion, filepath.Join(s.Dir, filepath.FromSlash(to.File)))
	}
	if err != nil {
		return noRoom(err)
	}
	s.db = to
	return os.Remove(src)
}

// noRoom makes an error of a full disk, here or on the PostgreSQL server, an
// ErrNoSpace.
func noRoom(err error) error {
	var lite *sqlite.Error
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, ErrNoSpace):
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT), errors.As(err, &lite) && lite.Code()&0xff == sqliteFull:
		return fmt.Errorf("%w: %w", ErrNoSpace, err)
	case errors.As(err, &pg) && pg.Code == "53100":
		return fmt.Errorf("%w on the PostgreSQL server: %w", ErrNoSpace, err)
	}
	return err
}

// moveToPostgres writes the SQLite database src as a dump into dst and loads
// it once, into a schema that goes again.
func moveToPostgres(ctx context.Context, dsn, src string, version int, dst string) (made string, err error) {
	migrations, err := store.Migrations(store.Postgres)
	if err != nil {
		return "", err
	}
	conn, err := connectPostgres(ctx, dsn)
	if err != nil {
		return "", err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	defer func() {
		if outOfLockMemory(err) {
			err = &lockMemoryError{cause: err}
		}
	}()
	var own string
	if err := conn.QueryRow(ctx, `SELECT current_schema()`).Scan(&own); err != nil {
		return "", err
	}
	schema := movedSchemaPrefix + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := conn.Exec(ctx, `CREATE SCHEMA `+quoted+`; COMMENT ON SCHEMA `+quoted+` IS '`+strings.ReplaceAll(movedSchemaMark(own), "'", "''")+`'`); err != nil {
		return "", fmt.Errorf("make a schema to check the backup's rows in: %w", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if dErr := dropMoved(ctx, dsn, schema); dErr != nil {
			log.Printf("WARN: the rows a restore tried are still in PostgreSQL, in the schema %s; the next start deletes them: %v", schema, dErr)
		}
	}()
	// The path is set for a transaction, as a pooler gives the next one another
	// connection
	inSchema := func(f func(tx pgx.Tx) error) error {
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL search_path TO `+quoted); err != nil {
				return err
			}
			return f(tx)
		})
	}
	for i := range migrations[:version] {
		if err := inSchema(func(tx pgx.Tx) error { return buildPostgres(ctx, tx, migrations[i:i+1]) }); err != nil {
			return "", err
		}
	}
	tables, sequences, err := postgresTables(ctx, conn, schema)
	if err != nil {
		return "", err
	}
	want, err := writeDump(ctx, src, dst, schema, tables, sequences)
	if err != nil {
		return "", err
	}

	file, err := os.Open(dst)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := readPostgresData(ctx, file, schema)
	if err != nil {
		return "", err
	}
	if err := data.load(ctx, conn, conn, file, schema); err != nil {
		return "", refusedByPostgres(err)
	}
	if err := inSchema(func(tx pgx.Tx) error { return checkHistory(ctx, tx, migrations[:version]) }); err != nil {
		return "", err
	}
	got := map[string]tableSum{}
	for _, t := range tables {
		sum := lineSum{table: t, row: make([]any, len(t.columns))}
		if _, err := conn.PgConn().CopyTo(ctx, &sum, `COPY `+pgx.Identifier{schema, t.name}.Sanitize()+` (`+t.names(true)+`) TO STDOUT`); err != nil {
			return "", fmt.Errorf("read the table %s back: %w", t.name, err)
		}
		got[t.name] = sum.sum
	}
	return schema, compare(store.Postgres, want, got)
}

// movedSchemaMark is the comment on a schema a move tries its rows in. It names
// the server's own, as oldSchemaMark does.
func movedSchemaMark(schema string) string {
	return "neopbx check of a restore into schema " + schema
}

// dropMoved drops a schema of a move, a table at a time, on a connection of its
// own: the one of the move may have ended.
func dropMoved(ctx context.Context, dsn, schema string) error {
	conn, err := connectPostgres(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	rows, err := conn.Query(ctx, `SELECT format('DROP TABLE IF EXISTS %I.%I CASCADE', schemaname, tablename) FROM pg_catalog.pg_tables WHERE schemaname = $1`, schema)
	if err != nil {
		return err
	}
	drops, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, drop := range append(drops, `DROP SCHEMA IF EXISTS `+pgx.Identifier{schema}.Sanitize()+` CASCADE`) {
		if _, err := conn.Exec(ctx, drop); err != nil {
			return err
		}
	}
	return nil
}

// lineSum adds up the rows COPY writes into it.
type lineSum struct {
	table movedTable
	row   []any
	left  []byte
	line  []byte
	sum   tableSum
}

func (s *lineSum) Write(p []byte) (int, error) {
	n := len(p)
	for {
		end := bytes.IndexByte(p, '\n')
		if end < 0 {
			s.left = append(s.left, p...)
			return n, nil
		}
		line := p[:end]
		if len(s.left) > 0 {
			s.left = append(s.left, line...)
			line = s.left
		}
		if column, why := parseRow(line, s.table, s.row); why != "" {
			return 0, &MoveError{To: store.Postgres, Table: s.table.name, Column: column, Why: why}
		}
		s.line = appendRow(s.line[:0], s.table, s.row)
		s.sum.add(s.line)
		s.left, p = s.left[:0], p[end+1:]
	}
}

// refusedByPostgres says which rows PostgreSQL did not take, and why.
func refusedByPostgres(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || !strings.HasPrefix(pg.Code, "22") && !strings.HasPrefix(pg.Code, "23") {
		return err
	}
	e := &MoveError{To: store.Postgres, Table: pg.TableName, Column: pg.ColumnName}
	switch pg.Code {
	case "23505":
		e.Why = "two rows are the same to PostgreSQL (" + pg.ConstraintName + "), such as names that differ only in upper and lower case. Change one of them on the old server and make a new backup"
	case "23503":
		e.Why = "a row belongs to one that is not there (" + pg.ConstraintName + ")"
	case "23502":
		e.Why = "a value is missing"
	default:
		e.Why = "PostgreSQL refuses a value (SQLSTATE " + pg.Code + " " + pg.ConstraintName + ")"
	}
	return e
}

// postgresTables reads the tables of a schema with their columns in order, and
// its sequences.
func postgresTables(ctx context.Context, tx queries, schema string) ([]movedTable, []ownedSequence, error) {
	rows, err := tx.Query(ctx, `SELECT c.relname, a.attname, format_type(a.atttypid, a.atttypmod)
		FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		WHERE n.nspname = $1 AND c.relkind = 'r' ORDER BY c.relname, a.attnum`, schema)
	if err != nil {
		return nil, nil, err
	}
	var out []movedTable
	var table, column, typ string
	if _, err := pgx.ForEachRow(rows, []any{&table, &column, &typ}, func() error {
		kind, ok := postgresKinds[typ]
		if !ok {
			return &MoveError{To: store.Postgres, Table: table, Column: column, Why: "the type " + typ + " does not move"}
		}
		if len(out) == 0 || out[len(out)-1].name != table {
			out = append(out, movedTable{name: table})
		}
		out[len(out)-1].columns = append(out[len(out)-1].columns, movedColumn{column, kind})
		return nil
	}); err != nil {
		return nil, nil, err
	}
	sequences, err := ownedSequences(ctx, tx, schema)
	return out, sequences, err
}

// writeDump writes the rows and sequence positions of the SQLite database src
// as pg_dump does, and answers what each table comes to.
func writeDump(ctx context.Context, src, dst, schema string, tables []movedTable, sequences []ownedSequence) (map[string]tableSum, error) {
	db, err := sql.Open("sqlite", sqliteuri.File(src, "mode=ro&_pragma=query_only(1)"))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	have, err := sqliteTables(ctx, db)
	if err != nil {
		return nil, err
	}
	want := make([]string, len(tables))
	for i, t := range tables {
		want[i] = t.name
	}
	if err := sameTables(store.Postgres, want, slices.Sorted(maps.Keys(have))); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	out := bufio.NewWriterSize(file, 1<<20)
	sums := map[string]tableSum{}
	for _, t := range tables {
		if err := sameColumns(store.Postgres, t, have[t.name]); err != nil {
			return nil, err
		}
		fmt.Fprintf(out, "COPY %s (%s) FROM stdin;\n", pgx.Identifier{schema, t.name}.Sanitize(), t.names(false))
		sum, err := sqliteRows(ctx, db, t, store.Postgres, func(line []byte) error {
			_, err := out.Write(line)
			return err
		})
		if err != nil {
			return nil, err
		}
		sums[t.name] = sum
		fmt.Fprint(out, "\\.\n")
	}
	for _, q := range sequences {
		// SQLite keeps the highest number a table ever gave out, if it does
		// not use one again; the rows have the highest otherwise
		var last int64
		if err := db.QueryRowContext(ctx, `SELECT max(COALESCE((SELECT max(seq) FROM sqlite_sequence WHERE name = ?), 0),
			COALESCE((SELECT max(`+pgx.Identifier{q.Column}.Sanitize()+`) FROM `+pgx.Identifier{q.Table}.Sanitize()+`), 0))`, q.Table).Scan(&last); err != nil {
			return nil, fmt.Errorf("read the highest number of %s: %w", q.Table, err)
		}
		fmt.Fprintf(out, "SELECT pg_catalog.setval('%s', %d, %t);\n", pgx.Identifier{schema, q.Name}.Sanitize(), max(last, 1), last > 0)
	}
	fmt.Fprint(out, "-- PostgreSQL database dump complete\n")
	return sums, errors.Join(out.Flush(), file.Sync(), file.Close())
}

// sqliteTables are the tables of a SQLite database with the types of their
// columns.
func sqliteTables(ctx context.Context, db *sql.DB) (map[string]map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT m.name, c.name, c.type FROM sqlite_master m JOIN pragma_table_info(m.name) c
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite\_%' ESCAPE '\'`)
	if err != nil {
		return nil, fmt.Errorf("read the tables: %w", err)
	}
	defer rows.Close()
	out := map[string]map[string]string{}
	for rows.Next() {
		var table, column, typ string
		if err := rows.Scan(&table, &column, &typ); err != nil {
			return nil, err
		}
		if out[table] == nil {
			out[table] = map[string]string{}
		}
		out[table][column] = strings.ToUpper(typ)
	}
	return out, rows.Err()
}

// sameColumns checks that a table has the same columns on SQLite.
func sameColumns(to store.Dialect, t movedTable, lite map[string]string) error {
	for _, c := range t.columns {
		if typ, ok := lite[c.name]; !ok || typ != sqliteTypes[c.kind] {
			return &MoveError{To: to, Table: t.name, Column: c.name, Why: "the two databases have different columns"}
		}
	}
	if len(lite) != len(t.columns) {
		return &MoveError{To: to, Table: t.name, Why: "the two databases have different columns"}
	}
	return nil
}

// sqliteRows gives the lines of a table's rows to each, nil for none, and
// answers what they come to.
func sqliteRows(ctx context.Context, db *sql.DB, t movedTable, to store.Dialect, each func(line []byte) error) (sum tableSum, err error) {
	rows, err := db.QueryContext(ctx, `SELECT `+t.names(true)+` FROM `+pgx.Identifier{t.name}.Sanitize())
	if err != nil {
		return sum, fmt.Errorf("read the table %s: %w", t.name, err)
	}
	defer rows.Close()
	row, into := make([]any, len(t.columns)), make([]any, len(t.columns))
	for i := range row {
		into[i] = &row[i]
	}
	var line []byte
	for rows.Next() {
		if err := rows.Scan(into...); err != nil {
			return sum, fmt.Errorf("read the table %s: %w", t.name, err)
		}
		for i, c := range t.columns {
			var why string
			if row[i], why = fromSQLite(row[i], c.kind); why != "" {
				return sum, &MoveError{To: to, Table: t.name, Column: c.name, Why: why}
			}
		}
		line = appendRow(line[:0], t, row)
		sum.add(line)
		if each != nil {
			if err := each(line); err != nil {
				return sum, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return sum, fmt.Errorf("read the table %s: %w", t.name, err)
	}
	return sum, nil
}

// moveToSQLite makes a SQLite database at dst of the PostgreSQL dump src.
func moveToSQLite(ctx context.Context, src string, data *postgresData, version int, dst string) error {
	migrations, err := store.Migrations(store.SQLite)
	if err != nil {
		return err
	}
	fresh, err := store.OpenSQLite(dst)
	if err != nil {
		return err
	}
	if err := errors.Join(fresh.MigrateTo(ctx, version), fresh.Close()); err != nil {
		return err
	}
	// The references are checked once all rows are there. A file that is not
	// finished is thrown away, so nothing has to survive a crash
	db, err := sql.Open("sqlite", sqliteuri.File(dst, "_pragma=foreign_keys(0)&_pragma=journal_mode(DELETE)&_pragma=synchronous(OFF)&_pragma=cache_size(-65536)"))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	lite, err := sqliteTables(ctx, db)
	if err != nil {
		return err
	}
	if err := sameTables(store.SQLite, slices.Sorted(maps.Keys(lite)), slices.Sorted(maps.Keys(data.tables))); err != nil {
		return err
	}
	file, err := os.Open(src)
	if err != nil {
		return err
	}
	defer file.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var tables []movedTable
	want := map[string]tableSum{}
	for _, name := range slices.Sorted(maps.Keys(data.tables)) {
		t := movedTable{name: name}
		for column := range strings.SplitSeq(data.tables[name].columns, ", ") {
			typ := data.types[name][column]
			kind, ok := postgresKinds[typ]
			if !ok {
				return &MoveError{To: store.SQLite, Table: name, Column: column, Why: fmt.Sprintf("the type %q does not move", typ)}
			}
			t.columns = append(t.columns, movedColumn{column, kind})
		}
		if err := sameColumns(store.SQLite, t, lite[name]); err != nil {
			return err
		}
		if want[name], err = insertRows(ctx, tx, file, data.tables[name], t); err != nil {
			return err
		}
		tables = append(tables, t)
	}
	if err := setSQLiteSequences(ctx, tx, data); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("write the moved database: %w", err)
	}

	var table, parent string
	switch err := db.QueryRowContext(ctx, `SELECT "table", parent FROM pragma_foreign_key_check LIMIT 1`).Scan(&table, &parent); {
	case err == nil:
		return &MoveError{To: store.SQLite, Table: table, Why: "a row belongs to one of " + parent + " that is not there"}
	case !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("check the moved database: %w", err)
	}
	got := map[string]tableSum{}
	for _, t := range tables {
		if got[t.name], err = sqliteRows(ctx, db, t, store.SQLite, nil); err != nil {
			return err
		}
	}
	if err := compare(store.SQLite, want, got); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT version, name FROM schema_migrations ORDER BY version`)
	if err != nil {
		return err
	}
	defer rows.Close()
	return sameHistory(rows, migrations[:version])
}

// insertRows puts the rows of a block of the dump into its table and answers
// what they come to.
func insertRows(ctx context.Context, tx *sql.Tx, file *os.File, block copyBlock, t movedTable) (sum tableSum, err error) {
	name := pgx.Identifier{t.name}.Sanitize()
	// Some migrations put rows into a new table
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+name); err != nil {
		return sum, err
	}
	insert, err := tx.PrepareContext(ctx, `INSERT INTO `+name+` (`+t.names(true)+`) VALUES (?`+strings.Repeat(", ?", len(t.columns)-1)+`)`)
	if err != nil {
		return sum, err
	}
	defer insert.Close()
	reader := bufio.NewReaderSize(io.NewSectionReader(file, block.start, block.size), 1<<20)
	row := make([]any, len(t.columns))
	var line, long []byte
	for {
		raw, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long = append(long, raw...)
			continue
		}
		if len(long) > 0 {
			raw = append(long, raw...)
			long = nil
		}
		if errors.Is(err, io.EOF) && len(raw) == 0 {
			return sum, nil
		}
		if err != nil {
			return sum, fmt.Errorf("read the rows of %s: %w", t.name, err)
		}
		if column, why := parseRow(raw[:len(raw)-1], t, row); why != "" {
			return sum, &MoveError{To: store.SQLite, Table: t.name, Column: column, Why: why}
		}
		line = appendRow(line[:0], t, row)
		sum.add(line)
		for i := range row {
			row[i] = toSQLite(row[i])
		}
		if _, err := insert.ExecContext(ctx, row...); err != nil {
			var lite *sqlite.Error
			if errors.As(err, &lite) && lite.Code()&0xff == sqliteConstraint {
				// SQLite names the constraint, not the values
				return sum, &MoveError{To: store.SQLite, Table: t.name, Why: "SQLite refuses a row: " + lite.Error()}
			}
			return sum, fmt.Errorf("write the table %s: %w", t.name, err)
		}
	}
}

// SQLite's SQLITE_FULL and SQLITE_CONSTRAINT.
const (
	sqliteFull       = 13
	sqliteConstraint = 19
)

// setSQLiteSequences has the tables that never use a number again go on after
// the highest one PostgreSQL gave out.
func setSQLiteSequences(ctx context.Context, tx *sql.Tx, data *postgresData) error {
	counts := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(data.sequences)) {
		at, table := data.sequences[name], data.owners[name]
		if _, known := data.tables[table]; !known {
			return &MoveError{To: store.SQLite, Why: "the backup does not say which table the sequence " + name + " counts for"}
		}
		counts[table] = true
		if !at.called {
			at.value--
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq) SELECT name, 0 FROM sqlite_master
			WHERE type = 'table' AND name = ? AND upper(sql) LIKE '%AUTOINCREMENT%' AND name NOT IN (SELECT name FROM sqlite_sequence)`, table); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE sqlite_sequence SET seq = ? WHERE name = ? AND seq < ?`, at.value, table, at.value); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND upper(sql) LIKE '%AUTOINCREMENT%'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return err
		}
		if !counts[table] {
			return &MoveError{To: store.SQLite, Table: table, Why: "the backup does not say which number comes next"}
		}
	}
	return rows.Err()
}
