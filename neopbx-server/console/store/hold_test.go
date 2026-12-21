package store_test

import (
	"bytes"
	"database/sql"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// syncBuffer is a log destination the timer's goroutine and the test share.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureSharedLog(t *testing.T) *syncBuffer {
	t.Helper()
	out := &syncBuffer{}
	old, flags := log.Writer(), log.Flags()
	log.SetOutput(out)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(old); log.SetFlags(flags) })
	return out
}

// A transaction that keeps the SQLite write connection past the limit is
// logged with the function that started it, while it runs and when it
// ends; a short one is not.
func TestALongHoldOfTheWriteConnectionIsLogged(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "hold.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	// A limit no statement reaches: on a runner with a slow disk one
	// INSERT can take longer than the 100 ms the transaction below waits
	// for, and the short statement must not be logged
	t.Cleanup(store.SetHoldWarnAfter(time.Hour))
	ctx := testContext(t)
	if _, err := db.Exec(ctx, `CREATE TABLE t (n INTEGER)`); err != nil {
		t.Fatal(err)
	}
	logged := captureSharedLog(t)

	if _, err := db.Exec(ctx, `INSERT INTO t (n) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	if got := logged.String(); got != "" {
		t.Fatalf("a short statement was logged: %q", got)
	}
	store.SetHoldWarnAfter(100 * time.Millisecond)

	var during string
	err = db.InTx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO t (n) VALUES (2)`); err != nil {
			return err
		}
		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(logged.String(), "has held") && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		during = logged.String()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "a transaction from console/store_test.TestALongHoldOfTheWriteConnectionIsLogged (store/hold_test.go:"
	if !strings.Contains(during, "[store] WARN: "+want) || !strings.Contains(during, "has held the write connection for 100ms") {
		t.Fatalf("while the transaction ran, the log was %q", during)
	}
	if after := strings.TrimPrefix(logged.String(), during); !strings.Contains(after, want) || !strings.Contains(after, "held the write connection for ") {
		t.Fatalf("after the transaction, the log added %q", after)
	}

}

// A statement that waits because another connection to the file holds its
// write lock (another process, as the old server on its way out after an
// update) is logged as waiting for the lock, not as holding the write
// connection that long by itself (#2462).
func TestAWaitForTheFilesLockIsToldApart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock.sqlite3")
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := testContext(t)
	if _, err := db.Exec(ctx, `CREATE TABLE t (n INTEGER)`); err != nil {
		t.Fatal(err)
	}
	other, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })
	conn, err := other.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.SetHoldWarnAfter(100 * time.Millisecond))
	logged := captureSharedLog(t)

	done := make(chan error, 1)
	go func() {
		_, err := db.Exec(ctx, `INSERT INTO t (n) VALUES (1)`)
		done <- err
	}()
	for deadline := time.Now().Add(4 * time.Second); !strings.Contains(logged.String(), "has waited") && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	during := logged.String()
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(during, "a statement from console/store_test.TestAWaitForTheFilesLockIsToldApart") ||
		!strings.Contains(during, "has waited 100ms for the database file's write lock") {
		t.Fatalf("while the statement waited, the log was %q", during)
	}
	if after := strings.TrimPrefix(logged.String(), during); !strings.Contains(after, "waiting for the database file's write lock") {
		t.Fatalf("after the statement, the log added %q", after)
	}
}
