package recording

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The search finds a caller's and a called name in any case.
func TestTheSearchFindsANameInAnyCase(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		now := store.TimeValue(time.Now())
		if _, err := db.Exec(t.Context(), `INSERT INTO recordings (id, call_id, from_name, to_name, reason, started_at, state, created_at)
			VALUES ('r1', 'c1', 'Özil', 'Anna', 'always', ?, 'ready', ?)`, now, now); err != nil {
			t.Fatal(err)
		}
		for text, want := range map[string]int{"özil": 1, "ÖZIL": 1, "anna": 1, "ann_": 0} {
			rows, total, err := List(t.Context(), db, Filter{Scope: "1=1", Number: text})
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != want || total != want {
				t.Errorf("%q finds %d of %d recordings, want %d", text, len(rows), total, want)
			}
		}
	})
}
