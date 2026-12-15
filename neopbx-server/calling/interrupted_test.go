package calling

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A call that ran while the server stopped keeps no open record: the next
// start ends it as interrupted, by the system, at the last moment its
// record knew of the call, with its open legs and segments (#1470). Calls
// of the running server and calls that ended are left alone.
func TestARestartEndsTheCallsAStoppedServerLeftOpen(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
		talking := journalCall("talking", at)
		talking.AnsweredAt = at.Add(5 * time.Second)
		talking.Legs = []engine.LegRecord{
			{Channel: "talking-1", Role: engine.RoleCaller, StartedAt: at, AnsweredAt: at.Add(5 * time.Second)},
			{Channel: "talking-2", Role: engine.RoleCallee, StartedAt: at.Add(time.Second), RingingAt: at.Add(2 * time.Second),
				AnsweredAt: at.Add(5 * time.Second)},
		}
		talking.Segments = []engine.Segment{{Kind: "talk", StartedAt: at.Add(5 * time.Second)},
			{Kind: "hold", StartedAt: at.Add(40 * time.Second), EndedAt: at.Add(70 * time.Second), Result: "resumed"}}
		ringing := journalCall("ringing", at.Add(time.Minute))
		ringing.Legs = []engine.LegRecord{{Channel: "ringing-2", Role: engine.RoleCallee, StartedAt: at.Add(time.Minute),
			RingingAt: at.Add(61 * time.Second)}}
		ended := journalCall("ended", at)
		ended.EndedAt, ended.Outcome, ended.EndedBy = at.Add(9*time.Second), engine.OutcomeNoAnswer, engine.EndedByCaller
		mine := journalCall("mine", at.Add(2*time.Hour))
		for _, r := range []engine.CallRecord{talking, ringing, ended, mine} {
			if err := db.InTx(f.ctx, func(tx *store.Tx) error { return writeCall(f.ctx, tx, r) }); err != nil {
				t.Fatal(err)
			}
		}
		n, err := CloseInterrupted(f.ctx, db, at.Add(time.Hour))
		if err != nil || n != 2 {
			t.Fatalf("ended %d records: %v, want talking and ringing", n, err)
		}
		type row struct {
			ended       httpx.Time
			outcome, by string
			talk        int64
		}
		get := func(id string) row {
			var r row
			if err := db.QueryRow(f.ctx, `SELECT ended_at, outcome, ended_by, talk_ms FROM calls WHERE id = ?`, id).Scan(&r.ended, &r.outcome, &r.by, &r.talk); err != nil {
				t.Fatal(err)
			}
			return r
		}
		if r := get("talking"); !r.ended.Time.Equal(at.Add(70*time.Second)) || r.outcome != "interrupted" || r.by != "system" || r.talk != 65000 {
			t.Errorf("the talking call ends %v, %s by %s, talk %d ms; want at the end of its hold, 65000 ms", r.ended.Time, r.outcome, r.by, r.talk)
		}
		if r := get("ringing"); !r.ended.Time.Equal(at.Add(61*time.Second)) || r.outcome != "interrupted" || r.talk != 0 {
			t.Errorf("the ringing call ends %v, %s, talk %d", r.ended.Time, r.outcome, r.talk)
		}
		if r := get("ended"); r.outcome != "no_answer" || !r.ended.Time.Equal(at.Add(9*time.Second)) {
			t.Errorf("an ended call changed: %+v", r)
		}
		if r := get("mine"); !r.ended.Time.IsZero() || r.outcome != "" {
			t.Errorf("a call of the running server was ended: %+v", r)
		}
		var openLegs, openSegs int
		_ = db.QueryRow(f.ctx, `SELECT COUNT(*) FROM call_legs WHERE call_id IN ('talking', 'ringing') AND ended_at IS NULL`).Scan(&openLegs)
		_ = db.QueryRow(f.ctx, `SELECT COUNT(*) FROM call_segments WHERE call_id IN ('talking', 'ringing') AND ended_at IS NULL`).Scan(&openSegs)
		var talk int64
		var result string
		_ = db.QueryRow(f.ctx, `SELECT duration_ms, result FROM call_segments WHERE call_id = 'talking' AND kind = 'talk'`).Scan(&talk, &result)
		if openLegs != 0 || openSegs != 0 || talk != 65000 || result != "interrupted" {
			t.Errorf("open legs %d, open segments %d, the talk segment %d ms %q", openLegs, openSegs, talk, result)
		}
	})
}

// The journal ends them when it starts, before it writes anything of the
// running server.
func TestTheJournalEndsTheLeftCallsWhenItStarts(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		f := newFixture(t, db)
		left := journalCall("left", time.Now().Add(-time.Hour))
		if err := db.InTx(f.ctx, func(tx *store.Tx) error { return writeCall(f.ctx, tx, left) }); err != nil {
			t.Fatal(err)
		}
		j := NewJournal(db)
		ctx, cancel := context.WithCancel(f.ctx)
		done := make(chan struct{})
		go func() { j.Run(ctx); close(done) }()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var outcome string
			_ = db.QueryRow(f.ctx, `SELECT outcome FROM calls WHERE id = 'left'`).Scan(&outcome)
			if outcome == "interrupted" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the journal did not end the record left open")
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		<-done
	})
}
