package store_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Every migration changes something. A file that only runs SELECT 1 holds
// another pull request's number until that one is merged (a branch that
// needs a later number); it must never reach main, where a database would
// record the number as applied and never run the real file.
func TestNoMigrationIsAStandIn(t *testing.T) {
	for _, d := range []store.Dialect{store.SQLite, store.Postgres} {
		ms, err := store.Migrations(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			stmts := store.SplitStatements(m.SQL)
			for i, s := range stmts {
				var kept []string
				for _, line := range strings.Split(s, "\n") {
					if l := strings.TrimSpace(line); l != "" && !strings.HasPrefix(l, "--") {
						kept = append(kept, l)
					}
				}
				stmts[i] = strings.ToUpper(strings.Join(kept, " "))
			}
			if len(stmts) == 0 || (len(stmts) == 1 && stmts[0] == "SELECT 1") {
				t.Errorf("%s migration %04d_%s changes nothing: merge the pull request that brings the real file first", d, m.Version, m.Name)
			}
		}
	}
}

// Both folders hold the same numbers with the same names.
func TestBothDialectsHaveTheSameMigrations(t *testing.T) {
	lite, err := store.Migrations(store.SQLite)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := store.Migrations(store.Postgres)
	if err != nil {
		t.Fatal(err)
	}
	if len(lite) == 0 {
		t.Fatal("no migrations")
	}
	names := func(ms []store.Migration) []string {
		var out []string
		for _, m := range ms {
			out = append(out, m.Name)
		}
		return out
	}
	if !reflect.DeepEqual(names(lite), names(pg)) {
		t.Errorf("sqlite has %v, postgres has %v", names(lite), names(pg))
	}
}

// After every migration both dialects have the same tables with the same
// columns, and the same columns are NOT NULL. The PostgreSQL half runs
// where NEOPBX_TEST_POSTGRES_DSN names a server (CI does).
func TestBothDialectsEndWithTheSameTables(t *testing.T) {
	ctx := context.Background()
	shape := func(t *testing.T, db *store.DB) map[string][]store.Column {
		t.Helper()
		if _, err := db.Migrate(ctx); err != nil {
			t.Fatalf("migrate %s: %v", db.Dialect(), err)
		}
		tables, err := db.Tables(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string][]store.Column{}
		for _, table := range tables {
			cols, err := db.Columns(ctx, table)
			if err != nil {
				t.Fatal(err)
			}
			out[table] = cols
		}
		return out
	}
	lite := shape(t, storetest.SQLite(t))
	if _, ok := lite["server_config"]; !ok {
		t.Fatalf("sqlite tables %v lack server_config", lite)
	}
	pg := shape(t, storetest.Postgres(t))
	for table, cols := range lite {
		if !reflect.DeepEqual(cols, pg[table]) {
			t.Errorf("table %s: sqlite %+v, postgres %+v", table, cols, pg[table])
		}
	}
	for table := range pg {
		if _, ok := lite[table]; !ok {
			t.Errorf("table %s is only on postgres", table)
		}
	}
}

func TestMigrateAppliesEachFileOnceAndRecordsIt(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		first, err := db.Migrate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if first.From != 0 || first.To != len(all) || len(first.Applied) != len(all) {
			t.Errorf("first run %+v, want 0 to %d", first, len(all))
		}
		second, err := db.Migrate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if second.From != len(all) || len(second.Applied) != 0 {
			t.Errorf("second run %+v applied something again", second)
		}
		applied, err := db.AppliedMigrations(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(applied) != len(all) || applied[0].Version != 1 || applied[0].Name != all[0].Name || applied[0].AppliedAt.IsZero() {
			t.Errorf("schema_migrations holds %+v", applied)
		}
	})
}

// Two extra migrations on top of the real ones: the second fails, and the
// database keeps the first and nothing of the second.
func TestAFailedMigrationLeavesNothingOfItself(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		n := len(all)
		more := append(append([]store.Migration{}, all...),
			store.Migration{Version: n + 1, Name: "good", SQL: "CREATE TABLE good_one (id INTEGER PRIMARY KEY);"},
			store.Migration{Version: n + 2, Name: "bad", SQL: "CREATE TABLE half_done (id INTEGER PRIMARY KEY);\nINSERT INTO no_such_table VALUES (1);"},
		)
		res, err := db.MigrateWith(ctx, more)
		if err == nil || !strings.Contains(err.Error(), "_bad") {
			t.Fatalf("error %v, want one that names the failed migration", err)
		}
		if len(res.Applied) != n+1 {
			t.Errorf("applied %d migrations, want %d", len(res.Applied), n+1)
		}
		for table, want := range map[string]bool{"good_one": true, "half_done": false} {
			if got, err := db.TableExists(ctx, table); err != nil || got != want {
				t.Errorf("table %s exists %v (%v), want %v", table, got, err, want)
			}
		}
		applied, _ := db.AppliedMigrations(ctx)
		if len(applied) != n+1 {
			t.Errorf("schema_migrations has %d rows, want %d", len(applied), n+1)
		}
	})
}

// A database a newer release migrated is refused, and nothing is applied.
func TestMigrateRefusesANewerDatabase(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		newer := append(append([]store.Migration{}, all...),
			store.Migration{Version: len(all) + 1, Name: "from_the_future", SQL: "CREATE TABLE future (id INTEGER PRIMARY KEY);"})
		if _, err := db.MigrateWith(ctx, newer); err != nil {
			t.Fatal(err)
		}
		_, err = db.Migrate(ctx)
		if !errors.Is(err, store.ErrDatabaseNewer) {
			t.Fatalf("error %v, want ErrDatabaseNewer", err)
		}
		if !strings.Contains(err.Error(), "from_the_future") {
			t.Errorf("error %q does not name the newer migration", err)
		}
	})
}

// Servers that start together on one PostgreSQL database migrate one
// after the other (the advisory lock): every one of them succeeds and each
// migration is applied once.
func TestServersStartingTogetherMigrateOnce(t *testing.T) {
	const servers = 4
	dbs := storetest.PostgresHandles(t, servers)
	ctx := context.Background()
	results := make([]store.MigrateResult, servers)
	errs := make([]error, servers)
	var wg sync.WaitGroup
	for i, db := range dbs {
		wg.Go(func() { results[i], errs[i] = db.Migrate(ctx) })
	}
	wg.Wait()
	applied := 0
	for i := range dbs {
		if errs[i] != nil {
			t.Errorf("server %d: %v", i, errs[i])
		}
		applied += len(results[i].Applied)
	}
	all, err := store.Migrations(store.Postgres)
	if err != nil {
		t.Fatal(err)
	}
	if applied != len(all) {
		t.Errorf("the servers applied %d migrations together, want %d", applied, len(all))
	}
}

// A database whose recorded migration has another name than the binary's
// file of that number is refused.
func TestMigrateRefusesARenamedMigration(t *testing.T) {
	db := storetest.SQLite(t)
	ctx := context.Background()
	all, err := store.Migrations(db.Dialect())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	renamed := append([]store.Migration{}, all...)
	renamed[0].Name = "other"
	if _, err := db.MigrateWith(ctx, renamed); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("error %v, want a mismatch", err)
	}
}

func TestReadMigrationsChecksNamesAndNumbers(t *testing.T) {
	ok := fstest.MapFS{
		"m/0002_second.sql": {Data: []byte("SELECT 2;")},
		"m/0001_first.sql":  {Data: []byte("SELECT 1;")},
		"m/.gitkeep":        {},
	}
	got, err := store.ReadMigrations(ok, "m")
	if err != nil || len(got) != 2 || got[0].Name != "first" || got[1].Version != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	for name, fsys := range map[string]fstest.MapFS{
		"gap":       {"m/0001_a.sql": {}, "m/0003_c.sql": {}},
		"bad name":  {"m/0001_First.sql": {}},
		"no number": {"m/first.sql": {}},
		"two ones":  {"m/0001_a.sql": {}, "m/0001_b.sql": {}},
	} {
		if _, err := store.ReadMigrations(fsys, "m"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestSplitStatements(t *testing.T) {
	text := `-- a comment; with a semicolon
CREATE TABLE a (x TEXT DEFAULT 'one;two');
CREATE TABLE "b;c" (y INTEGER); -- trailing
-- only a comment;
INSERT INTO a VALUES ('it''s;')`
	want := []string{
		"-- a comment; with a semicolon\nCREATE TABLE a (x TEXT DEFAULT 'one;two')",
		`CREATE TABLE "b;c" (y INTEGER)`,
		"-- trailing\n-- only a comment;\nINSERT INTO a VALUES ('it''s;')",
	}
	if got := store.SplitStatements(text); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestConfigValues(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		if _, err := db.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := db.GetConfig(ctx, "a.b"); err != nil || ok {
			t.Fatalf("unsaved key: ok %v, %v", ok, err)
		}
		if err := db.SetConfig(ctx, "a.b", "one"); err != nil {
			t.Fatal(err)
		}
		if err := db.SetConfig(ctx, "a.b", "two"); err != nil {
			t.Fatal(err)
		}
		if v, ok, err := db.GetConfig(ctx, "a.b"); err != nil || !ok || v != "two" {
			t.Errorf("GetConfig = %q, %v, %v", v, ok, err)
		}
		if err := db.SetConfig(ctx, "c", ""); err != nil {
			t.Fatal(err)
		}
		all, err := db.AllConfig(ctx)
		if err != nil || !reflect.DeepEqual(all, map[string]string{"a.b": "two", "c": ""}) {
			t.Errorf("AllConfig = %v, %v", all, err)
		}
		if err := db.DeleteConfig(ctx, "a.b"); err != nil {
			t.Fatal(err)
		}
		if _, ok, _ := db.GetConfig(ctx, "a.b"); ok {
			t.Error("the deleted key is still there")
		}
	})
}

// Upgrading into app_sign_in preserves existing browser-session mobile push
// rows and keeps foreign key cascades intact on both SQLite and PostgreSQL.
func TestAppSignInMigrationPreservesMobilePushRows(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		idx := -1
		for i, m := range all {
			if m.Name == "app_sign_in" {
				idx = i
				break
			}
		}
		if idx < 0 {
			t.Fatal("app_sign_in migration not found")
		}
		if _, err := db.MigrateWith(ctx, all[:idx]); err != nil {
			t.Fatalf("migrate before app_sign_in: %v", err)
		}
		now := store.TimeValue(time.Now().UTC())
		later := store.TimeValue(time.Now().UTC().Add(time.Hour))
		var deptID, accID, sessID, extID, devID int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			if err := tx.QueryRow(ctx, `INSERT INTO departments (name, created_at, updated_at) VALUES ('MigrationAppSignIn', ?, ?) RETURNING id`, now, now).Scan(&deptID); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('ada', ?, ?) RETURNING id`, now, now).Scan(&accID); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO sessions (token_hash, account_id, created_at, last_seen_at, expires_at) VALUES ('tok', ?, ?, ?, ?) RETURNING id`, accID, now, now, later).Scan(&sessID); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO extensions (number, department_id, account_id, name, created_at, updated_at) VALUES ('201', ?, ?, 'Ada', ?, ?) RETURNING id`, deptID, accID, now, now).Scan(&extID); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO devices (extension_id, name, kind, sip_password, created_at, updated_at) VALUES (?, 'Phone', 'app', 'sealed', ?, ?) RETURNING id`, extID, now, now).Scan(&devID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO mobile_push_devices (device_id, session_id, credential_hash) VALUES (?, ?, 'credhash')`, devID, sessID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO mobile_push_tokens (device_id, platform, kind, app_version, app_id, sealed_token, token_hash) VALUES (?, 'android', 'alert', '1.0', 'org.neopbx.app', 'sealed', 'tokhash')`, devID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO mobile_push_pending (handle, device_id, session_id, kind, item_id, state, boot_id, created_at) VALUES ('h1', ?, ?, 'message', '1', 'new', 'b1', ?)`, devID, sessID, now)
			return err
		}); err != nil {
			t.Fatal(err)
		}

		// Upgrade through app_sign_in (and any later migrations).
		if _, err := db.Migrate(ctx); err != nil {
			t.Fatalf("migrate through app_sign_in: %v", err)
		}
		if db.Dialect() == store.SQLite {
			rows, err := db.Query(ctx, `PRAGMA foreign_key_check`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			if rows.Next() {
				t.Fatal("PRAGMA foreign_key_check reported broken foreign keys after app_sign_in")
			}
		}
		for _, table := range []string{"mobile_push_devices", "mobile_push_tokens", "mobile_push_pending"} {
			var n int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM `+table+` WHERE device_id = ?`, devID).Scan(&n); err != nil || n != 1 {
				t.Fatalf("%s after app_sign_in: got %d (%v), want 1", table, n, err)
			}
		}
		// Deleting the device still cascades through rebuilt SQLite and altered PostgreSQL tables.
		if _, err := db.Exec(ctx, `DELETE FROM devices WHERE id = ?`, devID); err != nil {
			t.Fatal(err)
		}
		for _, table := range []string{"mobile_push_devices", "mobile_push_tokens", "mobile_push_pending"} {
			var n int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM `+table+` WHERE device_id = ?`, devID).Scan(&n); err != nil || n != 0 {
				t.Fatalf("%s after device delete: got %d (%v), want 0", table, n, err)
			}
		}
	})
}

func TestLookupSearchMigrationGrantsBuiltInRolesWithoutTouchingCustomRoles(t *testing.T) {
	storetest.Each(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		all, err := store.Migrations(db.Dialect())
		if err != nil {
			t.Fatal(err)
		}
		idx := -1
		for i, m := range all {
			if m.Name == "lookup_search" {
				idx = i
				break
			}
		}
		if idx < 0 {
			t.Fatal("lookup_search migration not found")
		}
		if _, err := db.MigrateWith(ctx, all[:idx]); err != nil {
			t.Fatalf("migrate before lookup_search: %v", err)
		}
		// Existing custom role based on receptionist, and a revoked built-in override.
		if _, err := db.Exec(ctx, `INSERT INTO custom_roles (key, name, description, base_role, created_at, updated_at)
			VALUES ('front_desk', 'Front desk', '', 'receptionist', '2026-12-05T00:00:00.000Z', '2026-12-05T00:00:00.000Z')`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO role_permissions (role, permission, granted) VALUES ('front_desk', 'phonebook.view', 1)`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.MigrateWith(ctx, all[:idx+1]); err != nil {
			t.Fatalf("migrate lookup_search: %v", err)
		}
		for _, role := range []string{"system_admin", "manager", "group_admin", "receptionist"} {
			var granted int
			if err := db.QueryRow(ctx, `SELECT granted FROM role_permissions WHERE role = ? AND permission = 'lookup.search'`, role).Scan(&granted); err != nil || granted != 1 {
				t.Errorf("built-in role %s: granted=%d err=%v", role, granted, err)
			}
		}
		for _, role := range []string{"user", "front_desk"} {
			var count int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM role_permissions WHERE role = ? AND permission = 'lookup.search'`, role).Scan(&count); err != nil || count != 0 {
				t.Errorf("role %s should not receive lookup.search: count=%d err=%v", role, count, err)
			}
		}
	})
}
