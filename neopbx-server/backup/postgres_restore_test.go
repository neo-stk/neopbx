package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

type disconnectedCopy struct{ pgx.Tx }

// Exec loses the connection right before the rows of a table.
func (tx disconnectedCopy) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	tag, err := tx.Tx.Exec(ctx, sql, args...)
	if strings.HasPrefix(sql, "TRUNCATE") {
		_ = tx.Conn().Close(context.Background())
	}
	return tag, err
}

func TestPostgresRestoreDistinguishesFailedCopyFromBadRows(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for _, disconnect := range []bool{false, true} {
		conn, err := pgx.Connect(ctx, freshSchemaDSN(t))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		var schema string
		if err := tx.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE sample (id integer)`); err != nil {
			t.Fatal(err)
		}
		file, err := os.CreateTemp(t.TempDir(), "rows")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		length, err := file.WriteString("invalid-value\n")
		if err != nil {
			t.Fatal(err)
		}
		if disconnect {
			tx = disconnectedCopy{tx}
		}
		data := postgresData{tables: map[string]copyBlock{"sample": {columns: "id", size: int64(length)}}}
		err = data.load(ctx, tx, tx.Conn(), file, schema)
		if err == nil || !strings.Contains(err.Error(), "sample") || strings.Contains(err.Error(), "invalid-value") {
			t.Fatal("copy failure should identify the table without printing the row")
		}
		if errors.Is(err, ErrCorrupt) == disconnect || disconnect && !strings.Contains(err.Error(), "try again") {
			t.Fatal("only invalid rows should be reported as a damaged backup")
		}
	}
}

// constraintsOf are all references, keys and checks of a server's tables with
// their names and rules.
func constraintsOf(t *testing.T, db *store.DB) []string {
	t.Helper()
	rows, err := db.Query(t.Context(), `SELECT c.relname || ' ' || f.conname || ' ' || pg_get_constraintdef(f.oid) || ' ' || f.convalidated || ' ' || f.condeferrable || ' ' || f.condeferred
		FROM pg_constraint f JOIN pg_class c ON c.oid = f.conrelid JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// A restore takes the references between the tables out while the rows come. All
// of them are back at the end, by the same names and rules, and hold.
func TestARestoreIntoPostgresKeepsAllReferences(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	in := newInstall(t, "postgres")
	want := constraintsOf(t, in.env.Store)
	if n := strings.Count(strings.Join(want, "\n"), "FOREIGN KEY"); n < 100 {
		t.Fatalf("%d references before the restore", n)
	}
	info, err := Create(ctx, in.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := in.restore(info.Path, StageOptions{}); err != nil {
		t.Fatal(err)
	}
	got := constraintsOf(t, in.env.Store)
	for _, line := range want {
		if !slices.Contains(got, line) {
			t.Errorf("gone or changed: %s", line)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d constraints, want %d", len(got), len(want))
	}
	if _, err := in.env.Store.Exec(ctx, `INSERT INTO account_pictures (account_id, updated_at) VALUES (99, now())`); err == nil {
		t.Error("a picture of nobody went in")
	}
}

func TestPostgresRestoreTakesDataButNotStatements(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	source := newInstall(t, "postgres")
	source.setConfig("timezone", "Europe/Berlin")
	sample := strings.Repeat("first\tline\nsecond\\line", 7000)
	source.setConfig("sample", sample)
	if _, err := source.env.Store.Exec(ctx, `COMMENT ON TABLE server_config IS 'test marker'`); err != nil {
		t.Fatal(err)
	}
	if _, err := source.env.Store.Exec(ctx, `ALTER SEQUENCE departments_id_seq RESTART WITH 42`); err != nil {
		t.Fatal(err)
	}
	if _, err := source.env.Store.Exec(ctx, `CREATE TABLE extra_data (id serial PRIMARY KEY); INSERT INTO extra_data DEFAULT VALUES`); err != nil {
		t.Fatal(err)
	}
	info, err := Create(ctx, source.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := newInstall(t, "postgres")
	options := StageOptions{Secret: source.read("data/secret")}
	result, err := target.restore(info.Path, options)
	if err != nil {
		t.Fatal(err)
	}
	if skipped := result.Backup.SkippedPostgresLines; skipped["COMMENT"] == 0 || skipped["CREATE"] == 0 {
		t.Error("restore report omitted skipped comments or definitions")
	}
	if skipped := result.Backup.SkippedPostgresLines; skipped["COPY"] != 1 || skipped["sequence_positions"] != 1 || skipped["table_rows"] != 1 {
		t.Error("restore report omitted data outside the product schema")
	}
	if exists, err := target.env.Store.TableExists(ctx, "extra_data"); err != nil || exists {
		t.Fatal("an extra table must not be restored")
	}
	var copied bool
	if err := target.env.Store.QueryRow(ctx, `SELECT obj_description('server_config'::regclass) IS NOT NULL`).Scan(&copied); err != nil {
		t.Fatal(err)
	}
	if copied {
		t.Error("restore applied a table comment from the dump")
	}
	if target.config("timezone") != "Europe/Berlin" || target.config("sample") != sample {
		t.Error("restored settings differ")
	}
	var next int64
	if err := target.env.Store.QueryRow(ctx, `SELECT nextval('departments_id_seq')`).Scan(&next); err != nil || next != 42 {
		t.Fatalf("next department: %d, %v", next, err)
	}
	broken := rewritePayload(t, info.Path, func(dir string) {
		path := filepath.Join(dir, filepath.FromSlash(postgresFile))
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		start := strings.Index(string(raw), "COPY ")
		if start < 0 {
			t.Fatal("no data in the test backup")
		}
		writeFile(t, path, string(raw[:start])+"COPY ")
	})
	target.setConfig("timezone", "UTC")
	if _, err := target.restore(broken, options); !errors.Is(err, ErrCorrupt) || target.config("timezone") != "UTC" {
		t.Fatal("an incomplete restore must leave the installation unchanged")
	}
	if _, err := source.env.Store.Exec(ctx, `UPDATE schema_migrations SET name = 'unknown' WHERE version = 1`); err != nil {
		t.Fatal(err)
	}
	wrongHistory, err := Create(ctx, source.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.restore(wrongHistory.Path, options); !errors.Is(err, ErrCorrupt) || target.config("timezone") != "UTC" {
		t.Fatal("inconsistent migration history must roll the restore back")
	}
}

func TestPostgresRestoreLostCommitReply(t *testing.T) {
	ctx := t.Context()
	source := newInstall(t, "postgres")
	source.setConfig("timezone", "Europe/Berlin")
	writeFile(t, filepath.Join(source.dir, "etc/custom/extra.conf"), "from backup")
	info, err := Create(ctx, source.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"reconnect", "restart"} {
		t.Run(mode, func(t *testing.T) {
			target := newInstall(t, "postgres")
			before := target.read("data/secret")
			writeFile(t, filepath.Join(target.dir, "etc/custom/extra.conf"), "original")
			staged, err := Stage(ctx, target.env, info.Path, StageOptions{Secret: source.read("data/secret")})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Prepare(ctx, target.env, staged, "", Request{}); err != nil {
				t.Fatal(err)
			}
			target.close()
			dsn := target.cfg().Database.DSN
			lost := false
			failpoint = func(step string) error {
				if step == "commit reply" {
					lost = true
					if mode == "restart" {
						target.cfg().Database.DSN = "host=" + t.TempDir()
					}
					return errors.New("reply lost")
				}
				return nil
			}
			result, err := Apply(ctx, target.env)
			failpoint = nil
			if !lost {
				t.Fatal("did not reach commit")
			}
			if mode == "restart" {
				pending, readErr := Pending(target.cfg().DataDir)
				if err == nil || result != nil || readErr != nil || pending == nil || pending.State != "swapping" ||
					target.read("data/secret"+oldSuffix) != before || target.read("etc/custom"+oldSuffix+"/extra.conf") != "original" ||
					target.read("data/secret") != source.read("data/secret") || target.read("etc/custom/extra.conf") != "from backup" {
					t.Fatal("an unknown commit must keep the plan and both sets of files")
				}
				target.cfg().Database.DSN = dsn
				result, err = Apply(ctx, target.env)
			}
			target.open()
			if err != nil || result == nil || result.Backup.ID != info.Manifest.ID || target.config("timezone") != "Europe/Berlin" ||
				target.read("data/secret") != source.read("data/secret") || target.read("etc/custom/extra.conf") != "from backup" {
				t.Fatal("lost commit reply separated the files from the committed database")
			}
		})
	}
}

func TestPostgresRestoreRepeatingAnInterruptedBackup(t *testing.T) {
	ctx := t.Context()
	source := newInstall(t, "postgres")
	info, err := Create(ctx, source.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := newInstall(t, "postgres")
	options := StageOptions{Secret: source.read("data/secret")}
	if _, err := target.restore(info.Path, options); err != nil {
		t.Fatal(err)
	}
	target.setConfig("timezone", "UTC")
	writeFile(t, filepath.Join(target.dir, "etc/custom/after.conf"), "newer")
	staged, err := Stage(ctx, target.env, info.Path, options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(ctx, target.env, staged, "", Request{}); err != nil {
		t.Fatal(err)
	}
	target.close()
	failpoint = func(step string) error {
		if step == "before database" {
			panic("crash")
		}
		return nil
	}
	func() {
		defer func() { _ = recover() }()
		_, _ = Apply(ctx, target.env)
	}()
	failpoint = nil
	if target.read("etc/custom"+oldSuffix+"/after.conf") != "newer" {
		t.Fatal("test must stop after the file swap")
	}
	result, err := Apply(ctx, target.env)
	target.open()
	if result != nil || !errors.Is(err, ErrInterrupted) || target.config("timezone") != "UTC" || target.read("etc/custom/after.conf") != "newer" {
		t.Fatal("an earlier commit of the same backup must not finish the interrupted attempt")
	}
}

func TestPostgresRestoreSkipsLongMetadataOnce(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	source := newInstall(t, "postgres")
	if _, err := source.env.Store.Exec(ctx, `COMMENT ON TABLE server_config IS '`+strings.Repeat("a", 70000)+`'`); err != nil {
		t.Fatal(err)
	}
	source.setConfig("timezone", "UTC")
	info, err := Create(ctx, source.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := newInstall(t, "postgres")
	result, err := target.restore(info.Path, StageOptions{Secret: source.read("data/secret")})
	if err != nil {
		t.Fatal(err)
	}
	if result.Backup.SkippedPostgresLines["COMMENT"] != 1 || target.config("timezone") != "UTC" {
		t.Fatal("expected one skipped comment followed by intact rows")
	}
}

func TestPostgresRestoreRaisesLowSequence(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	source := newInstall(t, "postgres")
	if _, err := source.env.Store.Exec(ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES ('Second', now(), now());
		SELECT setval('departments_id_seq', 1, true)`); err != nil {
		t.Fatal(err)
	}
	info, err := Create(ctx, source.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := newInstall(t, "postgres")
	result, err := target.restore(info.Path, StageOptions{Secret: source.read("data/secret")})
	if err != nil {
		t.Fatal(err)
	}
	var next int64
	if err := target.env.Store.QueryRow(ctx, `SELECT nextval('departments_id_seq')`).Scan(&next); err != nil || next != 3 {
		t.Fatal("next department ID would collide with a restored row")
	}
	if adjusted := result.Backup.AdjustedPostgresSequences; len(adjusted) != 1 || adjusted[0] != "departments_id_seq" {
		t.Fatal("the restore report must name the adjusted sequence")
	}
}

func TestPostgresRestoreKeepsInstalledExtensions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	source := newInstall(t, "postgres")
	source.setConfig("timezone", "Europe/Berlin")
	info, err := Create(ctx, source.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// The target and the other install share a database, as an extension does
	target := newInstallAt(t, freshSchemaDSN(t))
	var available bool
	if err := target.env.Store.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_available_extensions
		WHERE name = 'hstore' AND installed_version IS NULL)`).Scan(&available); err != nil {
		t.Fatal(err)
	}
	if !available {
		t.Skip("the test needs hstore available and not already installed")
	}
	if _, err := target.env.Store.Exec(ctx, `CREATE EXTENSION hstore`); err != nil {
		t.Fatal(err)
	}
	target.setConfig("timezone", "UTC")
	before := target.read("data/secret")
	options := StageOptions{Secret: source.read("data/secret")}
	if _, err := target.restore(info.Path, options); err == nil || !strings.Contains(err.Error(), "hstore") ||
		!strings.Contains(err.Error(), "another schema") || !strings.Contains(err.Error(), "a schema of its own") {
		t.Errorf("restore must name the extension and explain how to keep it, got %v", err)
	}
	var kept bool
	if err := target.env.Store.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'hstore'
		AND extnamespace = current_schema()::regnamespace)`).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if zone := target.config("timezone"); !kept || zone != "UTC" || target.read("data/secret") != before {
		t.Fatalf("restore changed the extension, settings or files: extension kept %v, time zone %q", kept, zone)
	}
	other := newInstallAt(t, freshSchemaDSN(t))
	if _, err := other.restore(info.Path, options); err != nil {
		t.Fatalf("an extension in another schema must not prevent a restore: %v", err)
	}
	if zone := other.config("timezone"); zone != "Europe/Berlin" {
		t.Fatalf("the restore brought back time zone %q, want Europe/Berlin", zone)
	}
}

func TestPostgresRestoreKeepsExtensionMembers(t *testing.T) {
	ctx := t.Context()
	source := newInstall(t, "postgres")
	info, err := Create(ctx, source.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// An extension of one schema shows in the others of its database
	owner := newInstallAt(t, freshSchemaDSN(t))
	var available bool
	if err := owner.env.Store.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_available_extensions
		WHERE name = 'hstore' AND installed_version IS NULL)`).Scan(&available); err != nil {
		t.Fatal(err)
	}
	if !available {
		t.Skip("the test needs hstore available and not already installed")
	}
	if _, err := owner.env.Store.Exec(ctx, `CREATE EXTENSION hstore`); err != nil {
		t.Fatal(err)
	}
	target := newInstallAt(t, freshSchemaDSN(t))
	before := target.read("data/secret")
	options := StageOptions{Secret: source.read("data/secret")}
	staged, err := Stage(ctx, target.env, info.Path, options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(ctx, target.env, staged, "", Request{}); err != nil {
		t.Fatal(err)
	}
	failpoint = func(step string) error {
		if step == "before database" {
			if _, err := target.env.Store.Exec(ctx, `CREATE TABLE member (id int); ALTER EXTENSION hstore ADD TABLE member`); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}
	defer func() { failpoint = nil }()
	_, err = Apply(ctx, target.env)
	if err == nil || !strings.Contains(err.Error(), "hstore") || target.read("data/secret") != before {
		t.Error("the swap must refuse a new extension member and keep the original files")
	}
	var kept bool
	if err := target.env.Store.QueryRow(ctx, `SELECT to_regclass('member') IS NOT NULL AND EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'hstore')`).Scan(&kept); err != nil || !kept {
		t.Fatal("the extension and its member must still exist")
	}
	if _, err := Stage(ctx, target.env, info.Path, options); err == nil || !strings.Contains(err.Error(), "hstore") {
		t.Error("the initial check must also refuse a member of an extension in another schema")
	}
}

func TestPostgresRestoreLoadsAtBackupVersionBeforeUpgrading(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	source := newInstall(t, "postgres")
	known, err := store.Migrations(store.Postgres)
	if err != nil {
		t.Fatal(err)
	}
	source.close()
	source.cfg().Database.DSN = freshSchemaDSN(t)
	source.env.Store, err = store.OpenPostgres(ctx, source.cfg().Database.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer source.close()
	if _, err := source.env.Store.Exec(ctx, known[0].SQL); err != nil {
		t.Fatal(err)
	}
	if _, err := source.env.Store.Exec(ctx, `INSERT INTO schema_migrations VALUES (1, ?, now())`, known[0].Name); err != nil {
		t.Fatal(err)
	}
	source.setConfig("timezone", "Europe/Berlin")
	info, err := Create(ctx, source.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := newInstall(t, "postgres")
	result, err := target.restore(info.Path, StageOptions{Secret: source.read("data/secret")})
	if err != nil {
		t.Fatal(err)
	}
	applied, err := target.env.Store.AppliedMigrations(ctx)
	if err != nil || result.Backup.SchemaVersion != 1 || len(applied) != len(known) || target.config("timezone") != "Europe/Berlin" {
		t.Fatalf("restore from version %d reached %d: %v", result.Backup.SchemaVersion, len(applied), err)
	}
}
