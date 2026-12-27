package backup

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	_ "modernc.org/sqlite" // the driver of the staged copy's check

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/sqliteuri"
)

// Payload paths of the database.
const (
	sqliteFile   = "database/neopbx.db"
	postgresFile = "database/neopbx.sql"
)

// ErrPostgresTools is the error when pg_dump is missing or older
// than the database server. Its text says what to install.
var ErrPostgresTools = errors.New("the PostgreSQL client tools are missing or too old")

// PostgresTools finds pg_dump: in binDir when it is set
// (NEOPBX_POSTGRES_BIN_DIR), else on PATH.
type PostgresTools struct {
	BinDir string
}

func (t PostgresTools) path(name string) (string, error) {
	if t.BinDir != "" {
		p := filepath.Join(t.BinDir, name)
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("%w: %s is not in %s (NEOPBX_POSTGRES_BIN_DIR)", ErrPostgresTools, name, t.BinDir)
		}
		return p, nil
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%w: %s is not on PATH; install the PostgreSQL client or set NEOPBX_POSTGRES_BIN_DIR", ErrPostgresTools, name)
	}
	return p, nil
}

var toolVersion = regexp.MustCompile(`\(PostgreSQL\) ([0-9]+)(?:\.([0-9]+))?`)

// command is a PostgreSQL program, in a session of its own: root may have
// started this process, whose rights are the server's account's by now, and
// no program of that account gets root's terminal.
func command(ctx context.Context, program string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
}

// check runs "<tool> --version" and refuses a client older than the
// server: pg_dump refuses to dump a newer server. It returns the version line.
func (t PostgresTools) check(ctx context.Context, name string, serverMajor int) (string, string, error) {
	p, err := t.path(name)
	if err != nil {
		return "", "", err
	}
	out, err := command(ctx, p, "--version").Output()
	if err != nil {
		return "", "", fmt.Errorf("%w: %s --version: %v", ErrPostgresTools, p, err)
	}
	line := strings.TrimSpace(string(out))
	m := toolVersion.FindStringSubmatch(line)
	if m == nil {
		return "", "", fmt.Errorf("%w: %s says %q", ErrPostgresTools, p, line)
	}
	major, _ := strconv.Atoi(m[1])
	if major < serverMajor {
		return "", "", fmt.Errorf("%w: %s is version %d and the database server %d; install the client of version %d or newer",
			ErrPostgresTools, name, major, serverMajor, serverMajor)
	}
	return p, line, nil
}

// pgConn is a PostgreSQL address split for the client tools: the address
// without its password, and the password for PGPASSWORD, so neither the
// process list nor an error shows it.
type pgConn struct {
	dsn      string
	password string
}

func splitPostgresDSN(dsn string) (pgConn, error) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return pgConn{}, errors.New("the database address is not a postgres:// URL")
	}
	c := pgConn{}
	if u.User != nil {
		if pw, ok := u.User.Password(); ok {
			c.password = pw
			u.User = url.User(u.User.Username())
		}
	}
	// pgx takes search_path as a parameter of its own; libpq knows it
	// only through options.
	q := u.Query()
	if sp := q.Get("search_path"); sp != "" {
		q.Del("search_path")
		opt := strings.TrimSpace(q.Get("options") + " -c search_path=" + sp)
		q.Set("options", opt)
	}
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	c.dsn = u.String()
	return c, nil
}

func (c pgConn) env() []string {
	env := append(os.Environ(), "PGCONNECT_TIMEOUT=15", "PGAPPNAME=neopbx-backup")
	if c.password != "" {
		env = append(env, "PGPASSWORD="+c.password)
	}
	return env
}

// serverMajor is the PostgreSQL server's major version.
func serverMajor(ctx context.Context, db *store.DB) (int, error) {
	var num int
	if err := db.QueryRow(ctx, `SELECT current_setting('server_version_num')::int`).Scan(&num); err != nil {
		return 0, fmt.Errorf("ask the database server for its version: %w", err)
	}
	return num / 10000, nil
}

// currentSchema is the schema the server's tables are in.
func currentSchema(ctx context.Context, db *store.DB) (string, error) {
	var s string
	if err := db.QueryRow(ctx, `SELECT current_schema()`).Scan(&s); err != nil {
		return "", fmt.Errorf("ask the database for its schema: %w", err)
	}
	return s, nil
}

// dumpPostgres writes the server's schema with pg_dump into path, plain
// SQL without owners and grants, so it loads into any database.
func dumpPostgres(ctx context.Context, db *store.DB, dsn string, tools PostgresTools, path string) (schema, tool string, err error) {
	major, err := serverMajor(ctx, db)
	if err != nil {
		return "", "", err
	}
	if schema, err = currentSchema(ctx, db); err != nil {
		return "", "", err
	}
	tool, err = tools.Dump(ctx, major, schema, dsn, path)
	return schema, tool, err
}

// Dump writes a schema of a server of the major version into path. It
// returns pg_dump's version line.
func (t PostgresTools) Dump(ctx context.Context, major int, schema, dsn, path string) (string, error) {
	pgDump, line, err := t.check(ctx, "pg_dump", major)
	if err != nil {
		return "", err
	}
	conn, err := splitPostgresDSN(dsn)
	if err != nil {
		return "", err
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer out.Close()
	var stderr bytes.Buffer
	cmd := command(ctx, pgDump, "--format=plain", "--no-owner", "--no-privileges", "--encoding=UTF8",
		"--schema="+schema, "--dbname="+conn.dsn)
	cmd.Env = conn.env()
	cmd.Stdout = out
	cmd.Stderr = &limitedWriter{w: &stderr, n: 4096}
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("pg_dump: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return line, out.Close()
}

// limitedWriter keeps the first n bytes.
type limitedWriter struct {
	w io.Writer
	n int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		_, _ = l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}

// restoreMarker is the schema comment a committed restore leaves.
func restoreMarker(id string) string { return "neopbx restore " + id }

// postgresRestored reports whether the restore with id committed: the
// schema carries its marker.
func postgresRestored(ctx context.Context, db *store.DB, id string) (bool, error) {
	var comment sql.NullString
	err := db.QueryRow(ctx, `SELECT pg_catalog.obj_description(oid, 'pg_namespace') FROM pg_catalog.pg_namespace WHERE nspname = current_schema()`).Scan(&comment)
	if err != nil {
		return false, err
	}
	return comment.String == restoreMarker(id), nil
}

// checkSQLiteCopy opens a staged SQLite copy read-only, runs SQLite's
// integrity check and returns its last migration.
func checkSQLiteCopy(ctx context.Context, path string) (int, error) {
	h, err := sql.Open("sqlite", sqliteuri.File(path, "mode=ro&_pragma=query_only(1)"))
	if err != nil {
		return 0, err
	}
	defer h.Close()
	h.SetMaxOpenConns(1)
	var result string
	if err := h.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&result); err != nil {
		return 0, fmt.Errorf("the database in the backup does not open: %w", err)
	}
	if result != "ok" {
		return 0, fmt.Errorf("the database in the backup is damaged: %s", result)
	}
	var version int
	if err := h.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version); err != nil {
		return 0, fmt.Errorf("the database in the backup has no migrations: %w", err)
	}
	return version, nil
}
