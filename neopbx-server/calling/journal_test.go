package calling

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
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

// The journal gives a call's legs and segments back for the adoption of a
// call that was up at a restart (#2016): from its queue before a flush,
// from the database after one, and nothing for an unknown call.
func TestJournalGivesBackACallsHistory(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) { journalHistory(t, db) })
}

func journalHistory(t *testing.T, db *store.DB) {
	ctx := context.Background()
	j := NewJournal(db)
	at := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	rec := journalCall("c1", at)
	rec.Legs = []engine.LegRecord{
		{Channel: "1796461200.1", Role: engine.RoleCaller, ExtensionID: "1", DeviceID: "a1", StartedAt: at, AnsweredAt: at},
		{Channel: "c1-1", Role: engine.RoleCallee, TrunkID: "2", Number: "+493023125099", StartedAt: at,
			RingingAt: at.Add(time.Second), AnsweredAt: at.Add(2 * time.Second), Result: engine.LegAnswered},
	}
	rec.Segments = []engine.Segment{
		{Kind: "ring", ExtensionID: "2", StartedAt: at, EndedAt: at.Add(2 * time.Second), Result: "answered"},
		{Kind: "talk", ExtensionID: "2", DeviceID: "b1", StartedAt: at.Add(2 * time.Second), Target: engine.Ref{Kind: "queue", ID: "7"},
			Detail: "1", RecordingID: "r1"},
	}
	must := func(legs []engine.LegRecord, segs []engine.Segment, ok bool, err error) {
		t.Helper()
		if err != nil || !ok {
			t.Fatalf("history: %v %v", ok, err)
		}
		if fmt.Sprint(legs) != fmt.Sprint(rec.Legs) || fmt.Sprint(segs) != fmt.Sprint(rec.Segments) {
			t.Fatalf("history\n%v\n%v\nwant\n%v\n%v", legs, segs, rec.Legs, rec.Segments)
		}
	}
	if err := j.Save(ctx, rec); err != nil {
		t.Fatal(err)
	}
	must(j.History(ctx, "c1"))
	if err := j.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	must(j.History(ctx, "c1"))
	if _, _, ok, err := j.History(ctx, "c9"); ok || err != nil {
		t.Fatalf("an unknown call: %v %v", ok, err)
	}
}

// The journal lists the emergency calls of the last hour for the engine's
// start (#2581): an ended one, one still open and one waiting in the
// queue, but not an older one or an ordinary call.
func TestJournalListsTheRecentEmergencyCalls(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		j := NewJournal(db)
		now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
		call := func(id string, ago, length time.Duration, emergency bool) engine.CallRecord {
			r := journalCall(id, now.Add(-ago))
			r.Direction, r.Emergency, r.DepartmentID, r.TrunkID, r.CallerIDPresented = engine.DirectionEmergency, emergency, "7", "2", "+493023125001"
			if length > 0 {
				r.EndedAt = r.StartedAt.Add(length)
			}
			return r
		}
		for _, r := range []engine.CallRecord{
			call("recent", 20*time.Minute, 5*time.Minute, true),
			call("long", 3*time.Hour, 2*time.Hour+50*time.Minute, true),
			call("open", 2*time.Hour, 0, true),
			call("old", 2*time.Hour, 5*time.Minute, true),
			call("ordinary", 10*time.Minute, time.Minute, false),
		} {
			if err := j.Save(ctx, r); err != nil {
				t.Fatal(err)
			}
		}
		if err := j.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		if err := j.Save(ctx, call("queued", 5*time.Minute, time.Minute, true)); err != nil {
			t.Fatal(err)
		}
		recs, err := j.EmergencyCallsSince(ctx, now.Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]engine.CallRecord{}
		for _, r := range recs {
			got[r.ID] = r
		}
		if len(got) != 4 || got["recent"].ID == "" || got["long"].ID == "" || got["open"].ID == "" || got["queued"].ID == "" {
			t.Fatalf("got %v", got)
		}
		if r := got["recent"]; r.DepartmentID != "7" || r.TrunkID != "2" || r.CallerIDPresented != "+493023125001" ||
			!r.EndedAt.Equal(now.Add(-15*time.Minute)) || !got["open"].EndedAt.IsZero() {
			t.Fatalf("recent %+v, open %+v", r, got["open"])
		}
	})
}

// A record the database refuses that waits alone on a quiet server is
// tried less and less often, not on every tick (#327), and goes when a
// new record goes in beside it.
func TestJournalBacksOffARecordRefusedAlone(t *testing.T) {
	f := newFixture(t, storetest.Migrated(t))
	j := NewJournal(f.db)
	j.tick = 2 * time.Millisecond
	var tries atomic.Int64
	j.write = func(ctx context.Context, tx *store.Tx, r engine.CallRecord) error {
		if r.ID == "bad" {
			tries.Add(1)
			return errors.New("value too long")
		}
		return writeCall(ctx, tx, r)
	}
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	_ = j.Save(f.ctx, journalCall("bad", at))
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan struct{})
	go func() { j.Run(ctx); close(done) }()
	time.Sleep(300 * time.Millisecond)
	// Every 2 ms that is 150 tries; doubling from 2 ms, about 8
	if n := tries.Load(); n > 15 {
		cancel()
		<-done
		t.Fatalf("the lone refused record was tried %d times in 300 ms", n)
	}
	_ = j.Save(f.ctx, journalCall("good", at))
	for deadline := time.Now().Add(5 * time.Second); j.Pending() > 0 && time.Now().Before(deadline); {
		_ = j.Save(f.ctx, journalCall("good", at))
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if j.Pending() != 0 || j.Refused() != 1 {
		t.Fatalf("pending %d, refused %d", j.Pending(), j.Refused())
	}
}
