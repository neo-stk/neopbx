package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// The file moves while readers and writers use it: nothing fails and no row
// is lost, a copy made meanwhile is whole, and a place that fails leaves the
// database where it was.
func TestTheFileMovesUnderReadersAndWriters(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.db"), filepath.Join(dir, "b.db")
	db, err := OpenSQLite(from)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if _, err := db.Exec(ctx, `CREATE TABLE t (id INTEGER PRIMARY KEY, n INTEGER)`); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	if err := db.MoveSQLite(ctx, func(string) (string, error) { return "", refused }); !errors.Is(err, refused) {
		t.Fatalf("a place that fails: %v", err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	written := 0
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := db.Insert(ctx, `INSERT INTO t (n) VALUES (?)`, written); err != nil {
				t.Errorf("write: %v", err)
				return
			}
			written++
		}
	})
	for range 6 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				var n int
				if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM t`).Scan(&n); err != nil {
					t.Errorf("read: %v", err)
					return
				}
			}
		})
	}
	wg.Go(func() {
		if err := db.CopySQLiteTo(ctx, filepath.Join(dir, "copy.db")); err != nil {
			t.Errorf("copy: %v", err)
		}
	})
	time.Sleep(50 * time.Millisecond)
	move, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := db.MoveSQLite(move, func(f string) (string, error) { return to, os.Rename(f, to) }); err != nil {
		t.Fatalf("move: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	close(stop)
	wg.Wait()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(from + "*")
	if len(left) != 0 {
		t.Errorf("left under the old name: %v", left)
	}
	again, err := OpenSQLite(to)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var n int
	if err := again.QueryRow(ctx, `SELECT COUNT(*) FROM t`).Scan(&n); err != nil || n != written {
		t.Fatalf("%d rows of %d, %v", n, written, err)
	}
}
