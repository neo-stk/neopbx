package backup

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/sqliteuri"
)

// timeColumns are the columns that hold times, by "table.column", as
// PostgreSQL names their type.
func timeColumns(t *testing.T, pg *store.DB) map[string]bool {
	t.Helper()
	rows, err := pg.Query(t.Context(), `SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND data_type = 'timestamp with time zone'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		out[name] = true
	}
	if err := rows.Err(); err != nil || len(out) == 0 {
		t.Fatalf("%d time columns, %v", len(out), err)
	}
	return out
}

// contentsOf reads every row of every table as the driver gives them, for a
// comparison that knows nothing of how a move writes them.
func contentsOf(t *testing.T, db *store.DB, times map[string]bool) map[string][]string {
	t.Helper()
	tables, err := db.Tables(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, table := range tables {
		columns, err := db.Columns(t.Context(), table)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, c := range columns {
			names = append(names, `"`+c.Name+`"`)
		}
		rows, err := db.Query(t.Context(), `SELECT `+strings.Join(names, ", ")+` FROM "`+table+`"`)
		if err != nil {
			t.Fatal(err)
		}
		row, into := make([]any, len(names)), make([]any, len(names))
		for i := range row {
			into[i] = &row[i]
		}
		out[table] = []string{}
		for rows.Next() {
			if err := rows.Scan(into...); err != nil {
				t.Fatal(err)
			}
			var line strings.Builder
			for i, v := range row {
				if text, ok := v.(string); ok && times[table+"."+columns[i].Name] {
					at, ok := httpx.ParseStoredTime(text)
					if !ok {
						t.Fatalf("%s.%s has the time %q", table, columns[i].Name, text)
					}
					v = at
				}
				switch v := v.(type) {
				case time.Time:
					fmt.Fprintf(&line, "|time %d", v.UnixMicro())
				case []byte:
					fmt.Fprintf(&line, "|bytes %x", v)
				default:
					fmt.Fprintf(&line, "|%T %q", v, fmt.Sprint(v))
				}
			}
			out[table] = append(out[table], line.String())
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
		slices.Sort(out[table])
	}
	return out
}

func sameContents(t *testing.T, what string, want, got map[string][]string) {
	t.Helper()
	if len(want) != len(got) {
		t.Errorf("%s: %d tables, want %d", what, len(got), len(want))
	}
	for table, rows := range want {
		if !slices.Equal(rows, got[table]) {
			t.Errorf("%s: the %d rows of %s differ from the %d before", what, len(got[table]), table, len(rows))
		}
	}
}

// fillOddly gives an install values that the two databases write differently.
func fillOddly(t *testing.T, db *store.DB) {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for key, value := range map[string]string{
		"empty": "", "null": `\N`, "end": `\.`, "escapes": "a\tb\nc\rd\be\ff\vg\\h\\\\n\"'", "umlauts": "Müller 😀 ﷽ \u0085\u2028",
		"json": `{"a": [1, 9007199254740993, null, "\u0000 \\t"], "b": ""}`, "long": strings.Repeat("x\ty\\z\n", 200_000), "number": "007", "space": "  ",
	} {
		if err := db.SetConfig(t.Context(), "odd."+key, value); err != nil {
			t.Fatal(err)
		}
	}
	every := make([]byte, 256)
	for i := range every {
		every[i] = byte(i)
	}
	at := time.Date(2026, 3, 29, 1, 59, 59, 999_000_000, time.UTC)
	exec(`INSERT INTO accounts (id, username, created_at, updated_at) VALUES (?, ?, ?, ?)`, 7, "clara", store.TimeValue(at), store.TimeValue(at))
	exec(`INSERT INTO accounts (id, username, created_at, updated_at) VALUES (?, ?, ?, ?)`, 8, "Jörg", store.TimeValue(time.Unix(0, 0)), store.TimeValue(at))
	exec(`INSERT INTO account_pictures (account_id, small, large, updated_at) VALUES (?, ?, ?, ?)`, 7, every, []byte{}, store.TimeValue(at))
	exec(`INSERT INTO account_pictures (account_id, small, large, updated_at) VALUES (?, ?, ?, ?)`, 8, nil, []byte(`\x41`), store.TimeValue(at))
	for i, when := range []time.Time{at, at.Add(time.Hour), time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(1893, 3, 31, 23, 6, 32, 0, time.UTC), time.Date(9999, 12, 31, 23, 59, 59, 999_000_000, time.UTC)} {
		exec(`INSERT INTO audit_log (id, at, via, action, details) VALUES (?, ?, ?, ?, ?)`, int64(1)<<53+int64(i)*2+1, store.TimeValue(when), "", "test.move", `{"n":1}`)
	}
	usedUpTo(t, db, 1<<53+9)
	exec(`DELETE FROM audit_log WHERE id = ?`, int64(1)<<53+9)
}

// usedUpTo sets the highest number the audit log gave out.
func usedUpTo(t *testing.T, db *store.DB, id int64) {
	t.Helper()
	if _, err := db.Exec(t.Context(), db.Pick(`UPDATE sqlite_sequence SET seq = ? WHERE name = 'audit_log'`,
		`SELECT setval(pg_get_serial_sequence('audit_log', 'id'), ?)`), id); err != nil {
		t.Fatal(err)
	}
}

// A backup moves to the other kind of database and back with every value as it
// was, and new rows get numbers nobody had before.
func TestABackupMovesToTheOtherKindOfDatabaseAndBack(t *testing.T) {
	t.Parallel()
	for _, way := range [][3]string{{"sqlite", "postgres", "sqlite"}, {"postgres", "sqlite", "postgres"}} {
		t.Run(way[0]+" to "+way[1], func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			times := timeColumns(t, storetest.PostgresMigrated(t))
			from := newInstall(t, way[0])
			fillOddly(t, from.env.Store)
			if way[0] == "postgres" {
				// The server writes milliseconds, a migration may have had now()
				if _, err := from.env.Store.Exec(ctx, `UPDATE accounts SET updated_at = '2026-07-01 12:00:00.123456+05:30' WHERE id = 8`); err != nil {
					t.Fatal(err)
				}
			}
			for _, kind := range way[1:] {
				info, err := Create(ctx, from.env, CreateOptions{Passphrase: testPassphrase})
				if err != nil {
					t.Fatal(err)
				}
				// Read now: a backup leaves a note in the settings
				want := contentsOf(t, from.env.Store, times)
				to := newInstall(t, kind)
				to.setConfig("timezone", "UTC")
				res, err := to.restore(info.Path, StageOptions{Passphrase: testPassphrase})
				if err != nil {
					t.Fatal(err)
				}
				if res.Backup.MovedFrom != from.env.Store.Dialect().String() || len(res.Backup.SkippedPostgresLines)+len(res.Backup.AdjustedPostgresSequences) > 0 {
					t.Errorf("the result %+v", res.Backup)
				}
				sameContents(t, "in "+kind, want, contentsOf(t, to.env.Store, times))
				// The highest entry was deleted before the backup
				id, err := to.env.Store.Insert(ctx, `INSERT INTO audit_log (at, via, action) VALUES (?, '', 'test.next')`, store.TimeValue(time.Now()))
				if err != nil || id != 1<<53+10 {
					t.Errorf("the next entry in %s has the id %d, want %d (%v)", kind, id, 1<<53+10, err)
				}
				if first, err := to.env.Store.Insert(ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES ('New', ?, ?)`, store.TimeValue(time.Now()), store.TimeValue(time.Now())); err != nil || first < 1 {
					t.Errorf("a new department: %d, %v", first, err)
				}
				// Back to how it was, for the way back. The numbers stay used
				for _, q := range []string{`DELETE FROM audit_log WHERE action = 'test.next'`, `DELETE FROM departments WHERE name = 'New'`} {
					if _, err := to.env.Store.Exec(ctx, q); err != nil {
						t.Fatal(err)
					}
				}
				usedUpTo(t, to.env.Store, 1<<53+9)
				from = to
			}
		})
	}
}

// What the other database cannot hold as it is stops the restore before
// anything changes, with the place and without the value.
func TestAMoveThatWouldLoseSomethingIsRefused(t *testing.T) {
	t.Parallel()
	department := func(name string) string {
		return `INSERT INTO departments (name, created_at, updated_at) VALUES ('` + name + `', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`
	}
	for _, c := range []struct {
		from, what string
		change     []string
		says       string
	}{
		{"sqlite", "two names that differ in a capital umlaut", []string{department("secret Ärzte"), department("secret ärzte")}, "table departments: two rows are the same to PostgreSQL (departments_name)"},
		{"sqlite", "a zero byte", []string{`INSERT INTO server_config (key, value, updated_at) VALUES ('x', 'secret' || char(0) || 'x', '2026-01-01T00:00:00.000Z')`}, "table server_config, column value: a text has a zero byte"},
		{"sqlite", "bytes that are no text", []string{`INSERT INTO server_config (key, value, updated_at) VALUES ('x', x'736563726574ff', '2026-01-01T00:00:00.000Z')`}, "table server_config, column value: a text is no valid UTF-8"},
		{"sqlite", "words instead of a number", []string{department("x"), `UPDATE departments SET published = 'secret'`}, "table departments, column published: a value is no whole number"},
		{"sqlite", "a fraction", []string{department("x"), `UPDATE departments SET published = 0.5`}, "table departments, column published: a value is no whole number"},
		{"sqlite", "a number that is too large", []string{department("x"), `UPDATE departments SET published = 2147483648`}, "table departments, column published: a number is larger"},
		{"sqlite", "words instead of a time", []string{department("x"), `UPDATE departments SET created_at = 'secret'`}, "table departments, column created_at: a value is no time"},
		{"sqlite", "a row without the one it belongs to", []string{`INSERT INTO account_pictures (account_id, updated_at) VALUES (99, '2026-01-01T00:00:00.000Z')`}, "table account_pictures: a row belongs to one that is not there (account_pictures_account_id_fkey)"},
		{"sqlite", "a table of somebody else", []string{`CREATE TABLE notes (secret TEXT)`}, "table notes: NeoPBX has no such table"},
		{"postgres", "a sequence that belongs to no table", []string{`ALTER SEQUENCE departments_id_seq RESTART`, `ALTER TABLE chat_contacts ALTER COLUMN id DROP DEFAULT`, `ALTER SEQUENCE chat_contacts_id_seq OWNED BY NONE`}, "does not say which table the sequence chat_contacts_id_seq counts for"},
		{"postgres", "a table without its sequence", []string{`DROP SEQUENCE chat_contacts_id_seq CASCADE`}, "table chat_contacts: the backup does not say which number comes next"},
		{"postgres", "a table of somebody else", []string{`CREATE TABLE notes (secret TEXT)`}, "table notes: NeoPBX has no such table"},
		{"postgres", "a time without end", []string{department("x"), `UPDATE departments SET created_at = 'infinity'`}, "table departments, column created_at: a value is no time"},
		{"postgres", "a time before the year 1", []string{department("x"), `UPDATE departments SET created_at = make_timestamptz(-44, 3, 15, 0, 0, 0)`}, "table departments, column created_at: a value is no time"},
	} {
		t.Run(c.from+", "+c.what, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			from, to := newInstall(t, c.from), newInstall(t, map[string]string{"sqlite": "postgres", "postgres": "sqlite"}[c.from])
			run := func(q string) error {
				_, err := from.env.Store.Exec(ctx, q)
				return err
			}
			if c.from == "sqlite" {
				// A handle that does not check references
				raw, err := sql.Open("sqlite", sqliteuri.File(from.cfg().DatabasePath, ""))
				if err != nil {
					t.Fatal(err)
				}
				defer raw.Close()
				run = func(q string) error {
					_, err := raw.ExecContext(ctx, q)
					return err
				}
			}
			for _, q := range c.change {
				if err := run(q); err != nil {
					t.Fatal(err)
				}
			}
			info, err := Create(ctx, from.env, CreateOptions{Passphrase: testPassphrase})
			if err != nil {
				t.Fatal(err)
			}
			to.setConfig("timezone", "Europe/Berlin")
			_, err = Stage(ctx, to.env, info.Path, StageOptions{Passphrase: testPassphrase})
			var move *MoveError
			if !errors.As(err, &move) || ErrorCode(err) != "backup_database_kind" || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), "secret") {
				t.Fatalf("got %v, want %q", err, c.says)
			}
			if left, _ := os.ReadDir(filepath.Join(to.cfg().DataDir, restoreDirName, stagedDirName)); len(left) > 0 || to.config("timezone") != "Europe/Berlin" {
				t.Errorf("left %v", left)
			}
			if to.env.Store.IsPostgres() {
				noMoveSchemas(t, to.env.Store)
			}
		})
	}
}

// noMoveSchemas checks that no move of this server left its schema.
func noMoveSchemas(t *testing.T, db *store.DB) {
	t.Helper()
	var n int
	if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM pg_namespace WHERE nspname LIKE 'neopbx\_move\_%'
		AND obj_description(oid, 'pg_namespace') LIKE '% ' || current_schema()`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d schemas of a move are left, %v", n, err)
	}
}

// The server may run while a move tries its rows in PostgreSQL, so the move
// holds few of the locks that all sessions share, and leaves nothing.
func TestAMoveHoldsFewLocks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	from, to := newInstall(t, "sqlite"), newInstall(t, "postgres")
	info, err := Create(ctx, from.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	// What a killed server left
	var own string
	if err := to.env.Store.QueryRow(ctx, `SELECT current_schema()`).Scan(&own); err != nil {
		t.Fatal(err)
	}
	left := movedSchemaPrefix + strings.ToLower(randomHex(t))
	if _, err := to.env.Store.Exec(ctx, `CREATE SCHEMA `+left+`; CREATE TABLE `+left+`.t (id INTEGER); COMMENT ON SCHEMA `+left+` IS '`+movedSchemaMark(own)+`'`); err != nil {
		t.Fatal(err)
	}
	done, most := make(chan struct{}), make(chan int)
	go func() {
		highest := 0
		for {
			select {
			case <-done:
				most <- highest
				return
			case <-time.After(5 * time.Millisecond):
			}
			// Other tests move too: the session that made this server's schema
			var n int
			if err := to.env.Store.QueryRow(ctx, `SELECT COALESCE(max(n), 0) FROM (SELECT count(*) AS n FROM pg_locks l
				JOIN pg_class c ON c.oid = l.relation JOIN pg_namespace s ON s.oid = c.relnamespace
				WHERE s.nspname LIKE 'neopbx\_move\_%' AND obj_description(s.oid, 'pg_namespace') = ? GROUP BY l.pid) x`, movedSchemaMark(own)).Scan(&n); err == nil {
				highest = max(highest, n)
			}
		}
	}()
	_, err = Stage(ctx, to.env, info.Path, StageOptions{Passphrase: testPassphrase})
	close(done)
	if n := <-most; err != nil || n > 500 {
		t.Errorf("%d locks at once, %v", n, err)
	} else {
		t.Logf("%d locks at once", n)
	}
	DropOldSchemas(ctx, to.cfg())
	noMoveSchemas(t, to.env.Store)
}

// A standby takes only backups of its own kind of database: it has to be ready
// at once.
func TestAStandbyTakesNoOtherKindOfDatabase(t *testing.T) {
	t.Parallel()
	from, to := newInstall(t, "sqlite"), newInstall(t, "postgres")
	info, err := Create(t.Context(), from.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Stage(t.Context(), to.env, info.Path, StageOptions{Passphrase: testPassphrase, OwnKind: true}); !errors.Is(err, ErrDialect) {
		t.Errorf("got %v", err)
	}
}

// A backup of any version can move: after each migration both databases have
// the same tables with columns that go into each other.
func TestTheDatabasesFitAfterEveryMigration(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, freshSchemaDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	path := filepath.Join(t.TempDir(), "neopbx.db")
	raw, err := sql.Open("sqlite", sqliteuri.File(path, "_pragma=foreign_keys(1)&_pragma=journal_mode(MEMORY)&_pragma=synchronous(OFF)"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	migrations, err := store.Migrations(store.Postgres)
	if err != nil {
		t.Fatal(err)
	}
	var schema string
	if err := conn.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	onSQLite, err := store.Migrations(store.SQLite)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range migrations {
		if _, err := raw.ExecContext(ctx, onSQLite[i].SQL); err != nil {
			t.Fatal(err)
		}
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if err := buildPostgres(ctx, tx, []store.Migration{m}); err != nil {
				return err
			}
			tables, _, err := postgresTables(ctx, tx, schema)
			if err != nil {
				return err
			}
			have, err := sqliteTables(ctx, raw)
			if err != nil {
				return err
			}
			if len(have) != len(tables) {
				return fmt.Errorf("%d tables on SQLite and %d on PostgreSQL", len(have), len(tables))
			}
			for _, table := range tables {
				if err := sameColumns(store.Postgres, table, have[table.name]); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("after %04d_%s: %v", m.Version, m.Name, err)
		}
	}
}

// The last look at a move sees a row that is missing, added or changed, in any
// order of the rows.
func TestTheLastLookAtAMoveSeesEachDifference(t *testing.T) {
	t.Parallel()
	sum := func(lines ...string) map[string]tableSum {
		var s tableSum
		for _, l := range lines {
			s.add([]byte(l))
		}
		return map[string]tableSum{"calls": s}
	}
	want := sum("1\ta", "2\tb", "2\tb")
	if err := compare(store.SQLite, want, sum("2\tb", "1\ta", "2\tb")); err != nil {
		t.Error(err)
	}
	for _, got := range []map[string]tableSum{sum("1\ta", "2\tb"), sum("1\ta", "2\tb", "2\tc"), sum("1\ta", "1\ta", "2\tb"), {}} {
		if err := compare(store.SQLite, want, got); err == nil || !strings.Contains(err.Error(), "table calls: ") {
			t.Errorf("%v: %v", got, err)
		}
	}
}

// A disk that is full is told as that, whoever finds it.
func TestAFullDiskIsToldAsThat(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("sqlite", sqliteuri.File(filepath.Join(t.TempDir(), "small.db"), "_pragma=max_page_count(3)"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, full := db.ExecContext(t.Context(), `CREATE TABLE t (a BLOB); INSERT INTO t VALUES (randomblob(100000))`)
	for what, err := range map[string]error{
		"SQLite":     fmt.Errorf("write the table t: %w", full),
		"a file":     &os.PathError{Op: "write", Path: "moved.sql", Err: syscall.ENOSPC},
		"PostgreSQL": postgresLoadError(&pgconn.PgError{Code: "53100"}, "rows"),
	} {
		if got := noRoom(err); ErrorCode(got) != "backup_no_space" || !errors.Is(got, err) {
			t.Errorf("%s: %v", what, got)
		}
	}
	if err := errors.New("other"); noRoom(err) != err {
		t.Error("another error is changed")
	}
}

// PostgreSQL's text for a row reads as it was written.
func TestARowReadsAsItWasWritten(t *testing.T) {
	t.Parallel()
	table := movedTable{name: "t", columns: []movedColumn{{"a", kindText}, {"b", kindBigint}, {"c", kindTime}, {"d", kindBytes}}}
	for _, line := range []string{
		`a\tb\\N\n` + "\t-9223372036854775808\t2026-12-29 18:22:09.33+00\t" + `\\x00ff`,
		"\t0\t0001-01-01 00:00:00+00\t" + `\\x`,
		`\N` + "\t" + `\N` + "\t" + `\N` + "\t" + `\N`,
	} {
		row := make([]any, 4)
		if column, why := parseRow([]byte(line), table, row); why != "" {
			t.Errorf("%q: %s %s", line, column, why)
		}
		if got := string(appendRow(nil, table, row)); got != line+"\n" {
			t.Errorf("%q came back as %q", line, got)
		}
	}
	// The dump has the times in the time zone of the database
	for text, want := range map[string]string{"2026-12-29 23:52:09.123456+05:30": "2026-12-29 18:22:09.123456", "1893-04-01 00:00:00+00:53:28": "1893-03-31 23:06:32", "2026-12-29 13:22:09-05": "2026-12-29 18:22:09"} {
		v, why := parseField([]byte(text), kindTime)
		if at, ok := v.(time.Time); !ok || at.Format("2006-01-02 15:04:05.999999") != want {
			t.Errorf("%s: %v %s, want %s", text, v, why, want)
		}
	}
	for text, kind := range map[string]columnKind{`a\q`: kindText, `a\`: kindText, "1.5": kindBigint, "": kindTime, `\\xzz`: kindBytes, hex.EncodeToString([]byte("abc")): kindBytes, "infinity": kindTime} {
		if v, why := parseField([]byte(text), kind); why == "" {
			t.Errorf("%q reads as %v", text, v)
		}
	}
}
