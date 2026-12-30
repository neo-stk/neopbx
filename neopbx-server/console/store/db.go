// Package store is the server's one database, on SQLite (the default) or
// PostgreSQL (NEOPBX_DATABASE_URL with a postgres:// address). Queries are
// written once, with ? placeholders, and run on both.
//
// The tables come from numbered migrations, one folder per dialect
// (migrations.go). Every part of the server reads and writes through the
// one *DB the start opens.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite" // the SQLite driver

	"github.com/neodeskapp/neopbx/neopbx-server/internal/envvar"
)

// Dialect is the database a DB talks to.
type Dialect int

// The supported databases.
const (
	SQLite Dialect = iota
	Postgres
)

func (d Dialect) String() string {
	if d == Postgres {
		return "postgres"
	}
	return "sqlite"
}

// DB runs the server's queries. It is safe for concurrent use.
//
// On SQLite it holds two handles on the same file: one connection for
// writes, so writers queue up in order, and four read-only connections
// that run beside it. Statements that change data go through Exec, Insert
// or InTx; Query and QueryRow are for reading. On PostgreSQL both are one
// pool.
type DB struct {
	write   *sql.DB
	read    *sql.DB
	dialect Dialect
	// pool is the PostgreSQL pool the DB opened and closes; nil on SQLite
	// and for a pool the caller owns.
	pool *pgxpool.Pool
	// file names the SQLite file to every new connection (MoveSQLite)
	file *sqliteFile
	// hook sees every statement (SetQueryHook)
	hook *hookHolder
}

// SQLiteReaders is the number of read-only connections on SQLite.
const SQLiteReaders = 4

// BusyTimeoutMS is how long a SQLite statement waits for a locked file.
const BusyTimeoutMS = 5000

// Open opens the database the environment names (envvar.DatabaseFrom),
// or the SQLite file at defaultPath when it names none.
func Open(ctx context.Context, db envvar.Database, defaultPath string) (*DB, error) {
	if db.Postgres {
		return OpenPostgres(ctx, db.DSN)
	}
	path := db.DSN
	if path == "" {
		path = defaultPath
	}
	return OpenSQLite(path)
}

// OpenSQLite opens the SQLite file at path, creating it when it does not
// exist. WAL mode lets the readers run beside the writer, and a statement
// that finds the file locked waits up to BusyTimeoutMS. Foreign keys are
// enforced.
//
// A new file is made with mode 0600, and SQLite gives the -wal and -shm
// files the mode of the main file, so only the server's account can read
// them. The mode of a file that exists is left as it is.
func OpenSQLite(path string) (*DB, error) {
	if path != ":memory:" {
		if _, err := createPrivate(path); err != nil {
			return nil, fmt.Errorf("open sqlite %q: %w", path, err)
		}
	}
	file := &sqliteFile{path: path}
	write, err := file.open("&_txlock=immediate", 1)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	read, err := file.open("&_pragma=query_only(1)", SQLiteReaders)
	if err != nil {
		_ = write.Close()
		return nil, fmt.Errorf("open sqlite %q for reading: %w", path, err)
	}
	return &DB{write: write, read: read, dialect: SQLite, file: file, hook: &hookHolder{}}, nil
}

// createPrivate makes an empty file at path with mode 0600 when there is
// none, and reports whether it made one. The SQLite driver would make it
// 0644.
func createPrivate(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, f.Close()
}

// OpenPostgres connects to the PostgreSQL server at dsn (a postgres://
// address). Close closes the pool.
func OpenPostgres(ctx context.Context, dsn string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("read the PostgreSQL address: %w", redact(err, dsn))
	}
	return OpenPostgresConfig(ctx, cfg)
}

// OpenPostgresConfig is OpenPostgres with a parsed configuration, for a
// caller that sets more (the tests' search_path).
func OpenPostgresConfig(ctx context.Context, cfg *pgxpool.Config) (*DB, error) {
	// The JIT compiles a report's many aggregates for seconds to save
	// milliseconds (#2734). Set on the connection and not in its startup
	// message, which PgBouncer refuses; an address that names jit wins.
	if _, named := cfg.ConnConfig.RuntimeParams["jit"]; !named && cfg.AfterConnect == nil {
		cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
			_, err := conn.Exec(ctx, "SET jit = off")
			return err
		}
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to PostgreSQL at %s: %w", cfg.ConnConfig.Host, err)
	}
	handle := stdlib.OpenDBFromPool(pool)
	return &DB{write: handle, read: handle, dialect: Postgres, pool: pool, hook: &hookHolder{}}, nil
}

// redact keeps a password that a parse error quotes out of the error.
func redact(err error, dsn string) error {
	text := err.Error()
	if i := strings.Index(dsn, "://"); i >= 0 {
		if at := strings.LastIndex(dsn, "@"); at > i {
			if colon := strings.Index(dsn[i+3:at], ":"); colon >= 0 {
				if password := dsn[i+3+colon+1 : at]; password != "" {
					text = strings.ReplaceAll(text, password, "xxxxx")
				}
			}
		}
	}
	return errors.New(text)
}

// Close releases the connections this DB opened.
func (d *DB) Close() error {
	err := d.write.Close()
	if d.read != d.write {
		err = errors.Join(err, d.read.Close())
	}
	if d.pool != nil {
		d.pool.Close()
	}
	return err
}

// Ping checks that the database answers, for the health check.
func (d *DB) Ping(ctx context.Context) error {
	if err := d.read.PingContext(ctx); err != nil {
		return err
	}
	var one int
	return d.read.QueryRowContext(ctx, `SELECT 1`).Scan(&one)
}

// PoolStats are the write handle's connections, for the metrics.
type PoolStats struct {
	InUse, Idle, MaxOpen int
	// Waited counts who has had to wait for a connection so far.
	Waited int64
}

// Stats reports the write handle's connections: on SQLite the one write
// connection, on PostgreSQL the pool.
func (d *DB) Stats() PoolStats {
	s := d.write.Stats()
	return PoolStats{InUse: s.InUse, Idle: s.Idle, MaxOpen: s.MaxOpenConnections, Waited: s.WaitCount}
}

// Dialect reports which database this is.
func (d *DB) Dialect() Dialect { return d.dialect }

// IsPostgres reports whether the database is PostgreSQL.
func (d *DB) IsPostgres() bool { return d.dialect == Postgres }

// Pick returns the text for the current database, for the few places where
// the two need different SQL.
func (d *DB) Pick(sqlite, postgres string) string {
	if d.dialect == Postgres {
		return postgres
	}
	return sqlite
}

// Querier is what DB and Tx share, so query functions work inside and
// outside a transaction.
type Querier interface {
	Exec(ctx context.Context, query string, args ...any) (sql.Result, error)
	Query(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRow(ctx context.Context, query string, args ...any) *sql.Row
	Insert(ctx context.Context, query string, args ...any) (int64, error)
	Dialect() Dialect
	Pick(sqlite, postgres string) string
}

var (
	_ Querier = (*DB)(nil)
	_ Querier = (*Tx)(nil)
)

// Exec runs a statement that returns no rows.
func (d *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	d.hook.see(ctx, query)
	if d.dialect != SQLite {
		return d.write.ExecContext(ctx, d.rebind(query), args...)
	}
	if !isWrite(query) {
		defer d.watchHold("a statement").end()
		return d.write.ExecContext(ctx, query, args...)
	}
	var res sql.Result
	err := d.inWrite(ctx, "a statement", func(tx *sql.Tx) error {
		var err error
		res, err = tx.ExecContext(ctx, query, args...)
		return err
	})
	return res, err
}

// Query reads rows.
func (d *DB) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	d.hook.see(ctx, query)
	return d.read.QueryContext(ctx, d.rebind(query), args...)
}

// QueryRow reads at most one row.
func (d *DB) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	d.hook.see(ctx, query)
	return d.read.QueryRowContext(ctx, d.rebind(query), args...)
}

// Insert runs an INSERT into a table with an integer id column and returns
// the new id.
func (d *DB) Insert(ctx context.Context, query string, args ...any) (int64, error) {
	d.hook.see(ctx, query)
	if d.dialect != SQLite {
		return insert(ctx, d.write, d.dialect, query, args)
	}
	var id int64
	err := d.inWrite(ctx, "an insert", func(tx *sql.Tx) error {
		var err error
		id, err = insert(ctx, tx, d.dialect, query, args)
		return err
	})
	return id, err
}

func (d *DB) rebind(query string) string {
	if d.dialect == Postgres {
		return Rebind(query)
	}
	return query
}

// Tx is a transaction.
type Tx struct {
	tx      *sql.Tx
	dialect Dialect
	hook    *hookHolder
}

type committedKey struct{}

// OnCommit is ctx whose transactions (InTx) call fn once each is
// committed.
func OnCommit(ctx context.Context, fn func()) context.Context {
	return context.WithValue(ctx, committedKey{}, fn)
}

// InTx runs fn in a transaction: committed when fn returns nil, rolled back
// when it returns an error or panics.
func (d *DB) InTx(ctx context.Context, fn func(tx *Tx) error) (err error) {
	var sqlTx *sql.Tx
	var held *hold
	if d.dialect == SQLite {
		// The wait for the file's write lock counts in the hold, apart
		// from the transaction's own time
		conn, cerr := d.write.Conn(ctx)
		if cerr != nil {
			return fmt.Errorf("begin transaction: %w", cerr)
		}
		defer conn.Close()
		held = d.watchHold("a transaction")
		sqlTx, err = beginWrite(ctx, conn, held)
		if err != nil {
			held.end()
		}
	} else {
		sqlTx, err = d.write.BeginTx(ctx, nil)
	}
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() {
		defer held.end()
		if p := recover(); p != nil {
			_ = sqlTx.Rollback()
			panic(p)
		}
		if err != nil {
			if rbErr := sqlTx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
				err = fmt.Errorf("%w (rollback: %v)", err, rbErr)
			}
			return
		}
		if cErr := sqlTx.Commit(); cErr != nil {
			err = fmt.Errorf("commit transaction: %w", cErr)
		} else if committed, ok := ctx.Value(committedKey{}).(func()); ok {
			committed()
		}
	}()
	return fn(&Tx{tx: sqlTx, dialect: d.dialect, hook: d.hook})
}

// InSnapshot runs fn in a read-only transaction that sees one state of the
// database from its first read on, whatever other connections write
// meanwhile: REPEATABLE READ on PostgreSQL, a read transaction on one of
// the read-only connections on SQLite (WAL keeps its snapshot). fn must
// not write. A backup reads every table in it.
func (d *DB) InSnapshot(ctx context.Context, fn func(tx *Tx) error) error {
	opts := &sql.TxOptions{}
	if d.dialect == Postgres {
		opts = &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	}
	sqlTx, err := d.read.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("begin a snapshot: %w", err)
	}
	defer func() { _ = sqlTx.Rollback() }()
	return fn(&Tx{tx: sqlTx, dialect: d.dialect, hook: d.hook})
}

// CopySQLiteTo writes a consistent copy of the SQLite database to a new
// file with VACUUM INTO, on a connection of its own that reads beside the
// others, so writes do not wait for the copy. A new file gets mode 0600
// and is removed again when the copy fails. On PostgreSQL it fails.
func (d *DB) CopySQLiteTo(ctx context.Context, path string) error {
	if d.dialect != SQLite || d.file == nil {
		return errors.New("copy the database: not SQLite")
	}
	made, err := createPrivate(path)
	if err != nil {
		return fmt.Errorf("copy the database: %w", err)
	}
	if err := vacuumInto(ctx, d.file, path); err != nil {
		// An empty file left behind would look like a copy
		if made {
			_ = os.Remove(path)
		}
		return err
	}
	return nil
}

func vacuumInto(ctx context.Context, file *sqliteFile, path string) error {
	// The file keeps its name until the copy is made. The handle opens it by
	// a name of its own, so it does not ask for the lock held here.
	file.mu.RLock()
	defer file.mu.RUnlock()
	handle, err := (&sqliteFile{path: file.path}).open("", 1)
	if err != nil {
		return err
	}
	defer handle.Close()
	_, err = handle.ExecContext(ctx, `VACUUM INTO ?`, path)
	return err
}

// Exec runs a statement that returns no rows.
func (t *Tx) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	t.hook.see(ctx, query)
	return t.tx.ExecContext(ctx, t.rebind(query), args...)
}

// Query runs a statement that returns rows.
func (t *Tx) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	t.hook.see(ctx, query)
	return t.tx.QueryContext(ctx, t.rebind(query), args...)
}

// QueryRow runs a statement that returns at most one row.
func (t *Tx) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	t.hook.see(ctx, query)
	return t.tx.QueryRowContext(ctx, t.rebind(query), args...)
}

// Insert runs an INSERT into a table with an integer id column and returns
// the new id.
func (t *Tx) Insert(ctx context.Context, query string, args ...any) (int64, error) {
	t.hook.see(ctx, query)
	return insert(ctx, t.tx, t.dialect, query, args)
}

// Dialect reports which database this is.
func (t *Tx) Dialect() Dialect { return t.dialect }

// Pick returns the text for the current database.
func (t *Tx) Pick(sqlite, postgres string) string {
	if t.dialect == Postgres {
		return postgres
	}
	return sqlite
}

func (t *Tx) rebind(query string) string {
	if t.dialect == Postgres {
		return Rebind(query)
	}
	return query
}

type execQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// insert returns the id of the inserted row: PostgreSQL through RETURNING
// id, SQLite through the connection's last insert id.
func insert(ctx context.Context, q execQuerier, dialect Dialect, query string, args []any) (int64, error) {
	if dialect == Postgres {
		var id int64
		if !strings.Contains(strings.ToUpper(query), "RETURNING") {
			query += " RETURNING id"
		}
		if err := q.QueryRowContext(ctx, Rebind(query), args...).Scan(&id); err != nil {
			return 0, err
		}
		return id, nil
	}
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Rebind turns ? placeholders into PostgreSQL's $1, $2, ... Question marks
// inside quoted strings, quoted identifiers and comments stay as they are.
func Rebind(query string) string {
	if !strings.Contains(query, "?") {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 8)
	n := 0
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch {
		case c == '\'' || c == '"':
			end := closingQuote(query, i)
			b.WriteString(query[i:end])
			i = end - 1
		case c == '-' && i+1 < len(query) && query[i+1] == '-':
			end := strings.IndexByte(query[i:], '\n')
			if end < 0 {
				end = len(query) - i
			}
			b.WriteString(query[i : i+end])
			i += end - 1
		case c == '?':
			n++
			fmt.Fprintf(&b, "$%d", n)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// closingQuote returns the index just past the quoted run that starts at i.
// A doubled quote inside the run is an escaped quote.
func closingQuote(query string, i int) int {
	quote := query[i]
	for j := i + 1; j < len(query); j++ {
		if query[j] != quote {
			continue
		}
		if j+1 < len(query) && query[j+1] == quote {
			j++
			continue
		}
		return j + 1
	}
	return len(query)
}

// EscapeLike escapes %, _ and \ in user input for a LIKE pattern. Use it
// with ESCAPE '\'.
func EscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// maxFolded bounds how deep LowerFor nests for one search text.
const maxFolded = 64

// LowerFor is the SQL that lowers expr for a comparison with term lowered
// by strings.ToLower. SQLite's lower() knows only the ASCII letters, so
// the capitals of the other letters in term are replaced by name.
func LowerFor(expr, term string) string {
	out := "lower(" + expr + ")"
	folded := map[rune]bool{}
	for _, r := range strings.ToLower(term) {
		capital := unicode.ToUpper(r)
		if r < utf8.RuneSelf || capital == r || folded[r] || len(folded) == maxFolded {
			continue
		}
		folded[r] = true
		out = "replace(" + out + ", '" + string(capital) + "', '" + string(r) + "')"
	}
	return out
}
