package storetest

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Behind runs other beside a transaction of db: first, then other until it
// waits for that transaction or has ended, then then. It answers the
// transaction's error once other has ended too.
func Behind(t testing.TB, db *store.DB, first, then func(tx *store.Tx) error, other func()) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), time.Minute)
	defer cancel()
	done := make(chan struct{})
	started := false
	err := db.InTx(ctx, func(tx *store.Tx) error {
		if err := first(tx); err != nil {
			return err
		}
		waits, err := waiting(ctx, db, tx)
		if err != nil {
			return err
		}
		started = true
		go func() { defer close(done); other() }()
		for ended := false; !ended; {
			select {
			case <-done:
				ended = true
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Millisecond):
				if ended, err = waits(); err != nil {
					return err
				}
			}
		}
		return then(tx)
	})
	if started {
		<-done
	}
	return err
}

// waiting answers a function that says whether somebody waits for tx: for one
// of its locks on PostgreSQL, for the one write connection on SQLite.
func waiting(ctx context.Context, db *store.DB, tx *store.Tx) (func() (bool, error), error) {
	if !db.IsPostgres() {
		before := db.Stats().Waited
		return func() (bool, error) { return db.Stats().Waited > before, nil }, nil
	}
	var backend int
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&backend); err != nil {
		return nil, err
	}
	return func() (yes bool, err error) {
		err = db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid)))`, backend).Scan(&yes)
		return yes, err
	}, nil
}
