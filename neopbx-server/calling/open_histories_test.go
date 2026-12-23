package calling

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The engine gets what every call that was up did so far with one read, also
// once the start of the server closed their records, and nothing of others.
func TestTheOpenCallsAreReadTogether(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		before := NewJournal(db)
		at := time.Now().Add(-time.Hour).Truncate(time.Second)
		call := func(id string, ended time.Time) engine.CallRecord {
			return engine.CallRecord{ID: id, StartedAt: at, EndedAt: ended, Direction: engine.DirectionInternal, Outcome: engine.OutcomeAnswered,
				Legs:     []engine.LegRecord{{Channel: "ch-1", Role: engine.RoleCaller, ExtensionID: "1", StartedAt: at}, {Channel: "ch-2", Role: engine.RoleCallee, ExtensionID: "2", StartedAt: at}},
				Segments: []engine.Segment{{Kind: "ring", StartedAt: at, EndedAt: at.Add(time.Second)}, {Kind: "recording", StartedAt: at.Add(time.Second), RecordingID: "0123456789abcdef"}}}
		}
		for _, rec := range []engine.CallRecord{call("one", time.Time{}), call("two", time.Time{}), call("over", at.Add(time.Minute))} {
			if err := before.Save(ctx, rec); err != nil {
				t.Fatal(err)
			}
		}
		if err := before.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		after := NewJournal(db)
		for _, closed := range []bool{false, true} {
			if closed {
				if n, err := CloseInterrupted(ctx, db, time.Now()); err != nil || n != 2 {
					t.Fatalf("closed %d: %v", n, err)
				}
			}
			all, err := after.OpenHistories(ctx)
			if err != nil || len(all) != 2 {
				t.Fatalf("closed %v: %d calls, %v", closed, len(all), err)
			}
			for _, id := range []string{"one", "two"} {
				h := all[id]
				if len(h.Legs) != 2 || h.Legs[1].Channel != "ch-2" || len(h.Segments) != 2 || h.Segments[0].Kind != "ring" || h.Segments[1].RecordingID != "0123456789abcdef" {
					t.Errorf("closed %v: %s: %+v", closed, id, h)
				}
				legs, segs, ok, err := after.History(ctx, id)
				if err != nil || !ok || len(legs) != 2 || len(segs) != 2 {
					t.Errorf("closed %v: %s alone: %d legs, %d segments, %v %v", closed, id, len(legs), len(segs), ok, err)
				}
			}
		}
	})
}
