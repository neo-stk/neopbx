package recording

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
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

// A recording that starts in the middle of a call is of the person who had
// the extension when it joined the call: of the previous one for a call that
// went on while the extension changed hands, of the next one for a call that
// came to them later, whenever the call began (#2098).
func TestARecordingIsOfThePersonWhoWasOnTheCall(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		moved := time.Now().UTC().Truncate(time.Millisecond)
		joined := map[string]time.Time{"went-on": moved.Add(-time.Minute), "came-later": moved.Add(time.Minute)}
		for id, at := range joined {
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				if err := calling.WriteCalls(ctx, tx, []engine.CallRecord{{ID: "c-" + id, Direction: engine.DirectionInbound, StartedAt: moved.Add(-time.Hour),
					Legs: []engine.LegRecord{{Channel: "a", Role: engine.RoleCaller, StartedAt: moved.Add(-time.Hour)},
						{Channel: "b", Role: engine.RoleCallee, ExtensionID: "7", StartedAt: at}}}}); err != nil {
					return err
				}
				started := store.TimeValue(moved.Add(2 * time.Minute))
				if _, err := tx.Exec(ctx, `INSERT INTO recordings (id, call_id, reason, started_at, state, created_at)
					VALUES (?, ?, 'manual', ?, 'ready', ?)`, id, "c-"+id, started, started); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `INSERT INTO recording_parties (recording_id, extension_id) VALUES (?, 7)`, id)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		for want, held := range map[string]calling.Held{"went-on": {ExtensionID: 7, Until: &moved}, "came-later": {ExtensionID: 7, Since: &moved}} {
			rows, _, err := List(ctx, db, Filter{Scope: "1=0", Own: calling.Own{Held: []calling.Held{held}}, Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].ID != want {
				t.Errorf("own recordings %+v, want only %s", rows, want)
			}
		}
	})
}
