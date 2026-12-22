package recording

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A person's own recordings by extension are those since they got it: the
// previous person's recordings of the extension are not theirs.
func TestOwnRecordingsStartWhenThePersonGotTheExtension(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		since := time.Now().UTC().Truncate(time.Millisecond)
		for id, at := range map[string]time.Time{"before": since.Add(-time.Hour), "after": since.Add(time.Minute)} {
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				if _, err := tx.Exec(ctx, `INSERT INTO recordings (id, call_id, reason, started_at, state, created_at)
					VALUES (?, ?, 'always', ?, 'ready', ?)`, id, "c-"+id, store.TimeValue(at), store.TimeValue(at)); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `INSERT INTO recording_parties (recording_id, extension_id) VALUES (?, 7)`, id)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		rows, _, err := List(ctx, db, Filter{Scope: "1=0", Own: calling.Own{Held: []calling.Held{{ExtensionID: 7, Since: &since}}}, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].ID != "after" {
			t.Fatalf("own recordings %+v", rows)
		}
		if rows, _, _ := List(ctx, db, Filter{Scope: "1=0", Own: calling.Own{Held: []calling.Held{{ExtensionID: 7}}}, Limit: 10}); len(rows) != 2 {
			t.Fatalf("without a time, %d recordings", len(rows))
		}
	})
}
