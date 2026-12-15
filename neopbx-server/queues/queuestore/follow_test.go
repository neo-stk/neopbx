package queuestore

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A change of core calling (an extension deleted, a destination cleared)
// makes the running service read the queues again (#361).
func TestTheQueuesFollowCoreCallingsChanges(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		cs, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		f.s.Follow(cs)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); f.s.Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
		wait := func(n int64) {
			t.Helper()
			deadline := time.Now().Add(20 * time.Second)
			for f.s.loads.Load() < n {
				if time.Now().After(deadline) {
					t.Fatalf("%d readings, want %d", f.s.loads.Load(), n)
				}
				time.Sleep(5 * time.Millisecond)
			}
		}
		wait(1)
		x := f.extension("201")
		f.tx(func(tx *store.Tx) error { _, err := cs.DeleteExtension(f.ctx, tx, x); return err })
		cs.Changed()
		wait(2)
	})
}
