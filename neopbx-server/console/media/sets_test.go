package media

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Uploads of the same sound to one set at once all succeed, one after the
// other, and the set keeps one recording of it (#260). Only PostgreSQL
// runs the transactions side by side; SQLite has one writer.
func TestUploadsOfOneSoundAtOnceAllSucceed(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		if db.Dialect() != store.Postgres {
			return
		}
		ctx := context.Background()
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
		var set int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			set, err = CreateSet(ctx, tx, dept, "Christmas", now)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		const n = 8
		for round := 0; round < 5; round++ {
			var wg sync.WaitGroup
			errs := make([]error, n)
			for i := 0; i < n; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					errs[i] = db.InTx(ctx, func(tx *store.Tx) error {
						_, _, err := PutRecording(ctx, tx, set, Recording{Language: "de", SoundID: "queue.full",
							Folder: fmt.Sprintf("%s/%d/%d-%d", CustomDir, set, round, i), OriginalName: "x.wav", OriginalType: "audio/wav"}, 0, now)
						return err
					})
				}(i)
			}
			wg.Wait()
			for i, err := range errs {
				if err != nil {
					t.Fatalf("round %d upload %d: %v", round, i, err)
				}
			}
		}
		var rows int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM prompt_recordings WHERE set_id = ?`, set).Scan(&rows); err != nil || rows != 1 {
			t.Fatalf("%d recordings of the sound, want 1: %v", rows, err)
		}
	})
}
