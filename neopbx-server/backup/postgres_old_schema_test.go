package backup

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// oldSchemas counts the replaced schemas of an install's own schema.
func oldSchemas(t *testing.T, in *install) int {
	t.Helper()
	conn, err := connectPostgres(t.Context(), in.cfg().Database.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	var n int
	if err := conn.QueryRow(t.Context(), `SELECT count(*) FROM pg_namespace WHERE starts_with(nspname::text, $1)
		AND obj_description(oid, 'pg_namespace') = 'neopbx data before a restore of schema ' || current_schema()`, oldSchemaPrefix).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The restore commits before the old data goes (#2583), so no transaction
// locks both. An old schema that cannot be dropped leaves the restore done,
// and the next start drops it.
func TestAPostgresRestoreDropsTheOldDataAfterItsCommit(t *testing.T) {
	ctx := t.Context()
	a := newInstall(t, "postgres")
	a.setConfig("timezone", "Europe/Berlin")
	info, err := Create(ctx, a.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	b := newInstall(t, "postgres")
	b.setConfig("timezone", "UTC")
	watch, err := pgx.Connect(ctx, b.cfg().Database.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close(context.Background())
	held := map[string]int{}
	fail := ""
	failpoint = func(step string) error {
		if step != "before commit" && step != "drop old schema" {
			return nil
		}
		// A transaction keeps its locks to its end, so this is its peak
		var n int
		if err := watch.QueryRow(ctx, `SELECT COALESCE(max(n), 0) FROM (SELECT count(*) AS n FROM pg_locks
			WHERE pid <> pg_backend_pid() GROUP BY pid) held`).Scan(&n); err != nil {
			return err
		}
		held[step] = n
		if step == fail {
			return errors.New("not now")
		}
		return nil
	}
	defer func() { failpoint = nil }()

	fail = "before commit"
	if _, err := b.restore(info.Path, StageOptions{Passphrase: testPassphrase}); err == nil {
		t.Fatal("the restore went through")
	}
	if b.config("timezone") != "UTC" || oldSchemas(t, b) != 0 {
		t.Error("a restore that failed before its commit changed the database")
	}
	fail = "drop old schema"
	if _, err := b.restore(info.Path, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Fatal(err)
	}
	if b.config("timezone") != "Europe/Berlin" || oldSchemas(t, b) != 1 {
		t.Error("a failed drop must leave the restore done and the old data for the next start")
	}
	fail = ""
	DropOldSchemas(ctx, b.cfg())
	if b.config("timezone") != "Europe/Berlin" || oldSchemas(t, b) != 0 {
		t.Error("the next start did not drop the old data, or dropped more")
	}
	restore, drop := held["before commit"], held["drop old schema"]
	t.Logf("locks held: %d by the restore, %d by the drop, %d in one transaction", restore, drop, restore+drop)
	if both := restore + drop; restore == 0 || drop == 0 || max(restore, drop) > both*7/10 {
		t.Errorf("the restore holds %d locks and the drop %d: one of them still does the other's work", restore, drop)
	}
}

func TestAFullLockTableNamesTheSetting(t *testing.T) {
	err := error(&lockMemoryError{cause: &pgconn.PgError{Code: "53200", Message: "out of shared memory",
		Hint: `You might need to increase "max_locks_per_transaction".`}})
	if !outOfLockMemory(err) || !strings.Contains(err.Error(), "max_locks_per_transaction = 256") || !strings.Contains(err.Error(), "unchanged") {
		t.Errorf("%v", err)
	}
	if outOfLockMemory(&pgconn.PgError{Code: "53200", Message: "out of memory"}) {
		t.Error("a server without memory is told to set the lock table's size")
	}
}
