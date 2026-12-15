package calling

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func journalCall(id string, at time.Time) engine.CallRecord {
	return engine.CallRecord{ID: id, Direction: engine.DirectionInternal, StartedAt: at}
}

func storedCalls(t *testing.T, db *store.DB) map[string]bool {
	t.Helper()
	rows, err := db.Query(context.Background(), `SELECT id FROM calls`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[id] = true
	}
	return out
}

// A record the database refuses does not keep the others out: the batch
// is split, the others go in, and the bad one is skipped after three
// flushes (#240).
func TestJournalSkipsARecordTheDatabaseRefuses(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		j := NewJournal(db)
		j.write = func(ctx context.Context, tx *store.Tx, r engine.CallRecord) error {
			if r.ID == "bad" {
				return errors.New("value too long for the column")
			}
			return writeCall(ctx, tx, r)
		}
		at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
		for i := range 7 {
			_ = j.Save(f.ctx, journalCall(fmt.Sprintf("c%d", i), at))
			if i == 3 {
				_ = j.Save(f.ctx, journalCall("bad", at))
			}
		}
		if err := j.Flush(f.ctx); err == nil {
			t.Fatal("the first flush did not report the refused record")
		}
		got := storedCalls(t, db)
		if len(got) != 7 || got["bad"] {
			t.Fatalf("after one flush the journal has %v, want the seven good calls", got)
		}
		_ = j.Save(f.ctx, journalCall("late", at))
		for range refuseAfter - 1 {
			_ = j.Flush(f.ctx)
		}
		if err := j.Flush(f.ctx); err != nil {
			t.Fatalf("the bad record is still queued: %v", err)
		}
		if j.Refused() != 1 || !storedCalls(t, db)["late"] {
			t.Fatalf("refused %d, calls %v", j.Refused(), storedCalls(t, db))
		}
	})
}

// A database that refuses every write loses nothing: the records wait
// until it takes them again.
func TestJournalKeepsEveryRecordWhileTheDatabaseRefusesWrites(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	j := NewJournal(f.db)
	down := true
	j.write = func(ctx context.Context, tx *store.Tx, r engine.CallRecord) error {
		if down {
			return errors.New("disk full")
		}
		return writeCall(ctx, tx, r)
	}
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	for _, id := range []string{"c1", "c2", "c3"} {
		_ = j.Save(f.ctx, journalCall(id, at))
	}
	for range 2 * refuseAfter {
		if err := j.Flush(f.ctx); err == nil {
			t.Fatal("a flush into a refusing database reported no error")
		}
	}
	if j.Refused() != 0 {
		t.Fatalf("%d records were given up while the database refused everything", j.Refused())
	}
	down = false
	if err := j.Flush(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := storedCalls(t, f.db); len(got) != 3 {
		t.Fatalf("calls %v", got)
	}
}

// The queue is bounded: a full queue drops the first version of a new
// call and counts it, takes newer versions of queued calls and always
// takes an emergency call (#240).
func TestJournalQueueIsBounded(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	j := NewJournal(f.db)
	j.maxPending = 3
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	for _, id := range []string{"c1", "c2", "c3", "c4", "c5"} {
		_ = j.Save(f.ctx, journalCall(id, at))
	}
	if j.Dropped() != 2 {
		t.Fatalf("dropped %d, want 2", j.Dropped())
	}
	ended := journalCall("c1", at)
	ended.Outcome = engine.OutcomeAnswered
	_ = j.Save(f.ctx, ended)
	sos := journalCall("sos", at)
	sos.Emergency = true
	_ = j.Save(f.ctx, sos)
	if j.Dropped() != 2 {
		t.Fatalf("a newer version or an emergency call was dropped: %d", j.Dropped())
	}
	if err := j.Flush(f.ctx); err != nil {
		t.Fatal(err)
	}
	got := storedCalls(t, f.db)
	if len(got) != 4 || !got["sos"] || got["c4"] || got["c5"] {
		t.Fatalf("calls %v", got)
	}
	c, _, err := GetCall(f.ctx, f.db, "c1")
	if err != nil || c.Outcome != "answered" {
		t.Fatalf("c1 %+v %v", c, err)
	}
	// Once the queue drained, new calls are taken again.
	_ = j.Save(f.ctx, journalCall("c6", at))
	if err := j.Flush(f.ctx); err != nil || !storedCalls(t, f.db)["c6"] {
		t.Fatalf("c6 after the queue drained: %v", err)
	}
}
