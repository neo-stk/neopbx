package backup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestPostgresRestoreTakesDataButNotStatements(t *testing.T) {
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

func TestPostgresRestoreKeepsInstalledExtensions(t *testing.T) {
	ctx := t.Context()
	source := newInstall(t, "postgres")
	source.setConfig("timezone", "Europe/Berlin")
	info, err := Create(ctx, source.env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	target := newInstall(t, "postgres")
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
		t.Error("restore must name the extension and explain how to keep it")
	}
	var kept bool
	if err := target.env.Store.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'hstore'
		AND extnamespace = current_schema()::regnamespace)`).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if !kept || target.config("timezone") != "UTC" || target.read("data/secret") != before {
		t.Fatal("restore changed the extension, settings or files")
	}
	other := newInstall(t, "postgres")
	if _, err := other.restore(info.Path, options); err != nil || other.config("timezone") != "Europe/Berlin" {
		t.Fatal("an extension in another schema must not prevent a restore")
	}
}

func TestPostgresRestoreLoadsAtBackupVersionBeforeUpgrading(t *testing.T) {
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
