package calling

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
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

// The question that reads the open calls by the index on started_at finds what
// the one before found, which read every call there is (#3595), but for a call
// that was up for more than a day: that one is read by its id, with the same
// answer.
func TestTheOpenCallsOfTheLastDayAreTheOnesTheWholeTableHas(t *testing.T) {
	const whole = `SELECT id FROM calls WHERE ended_at IS NULL UNION SELECT id FROM calls WHERE started_at >= ? AND outcome = ?`
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		now := time.Now().Truncate(time.Second)
		j := NewJournal(db)
		var long []string
		save := func(id string, ago time.Duration, ended bool, outcome engine.Outcome, parts int, also func(*engine.CallRecord)) {
			at := now.Add(-ago)
			rec := engine.CallRecord{ID: id, StartedAt: at, Direction: engine.DirectionInternal, Outcome: outcome}
			if ended {
				rec.EndedAt = at.Add(time.Minute)
			}
			for i := range parts {
				from := at.Add(time.Duration(i) * time.Second)
				rec.Legs = append(rec.Legs, engine.LegRecord{Channel: asterisk.ChannelID(fmt.Sprintf("%s-%d", id, i)), Role: engine.RoleCallee, ExtensionID: "1", StartedAt: from})
				rec.Segments = append(rec.Segments, engine.Segment{Kind: "ring", ExtensionID: fmt.Sprint(i), StartedAt: from, EndedAt: from.Add(time.Second)})
			}
			if also != nil {
				also(&rec)
			}
			if err := j.Save(ctx, rec); err != nil {
				t.Fatal(err)
			}
			if !ended && ago > openFor && !slices.Contains(long, id) {
				long = append(long, id)
			}
		}
		for i, ago := range []time.Duration{time.Minute, 23 * time.Hour, 25 * time.Hour, 60 * 24 * time.Hour} {
			// The ids stand in no order of time
			id := func(kind string) string { return fmt.Sprintf("%d%s", 9-i, kind) }
			save(id("open"), ago, false, "", 2, nil)
			save(id("bare"), ago, false, "", 0, nil)
			save(id("parts"), ago, false, engine.OutcomeAnswered, 12, nil)
			save(id("ended"), ago, true, engine.OutcomeAnswered, 2, nil)
			save(id("cut"), ago, true, engine.OutcomeInterrupted, 3, nil)
			save(id("taken"), ago, false, "", 2, nil)
			// Taken over by a server that could not read what it did before
			save(id("taken"), ago, false, "", 3, func(r *engine.CallRecord) { r.Continued = true })
		}
		if err := j.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		for _, closed := range []bool{false, true} {
			if closed {
				if n, err := CloseInterrupted(ctx, db, now.Add(-12*time.Hour)); err != nil || n != 12 {
					t.Fatalf("closed %d: %v", n, err)
				}
				long = nil // it reads as interrupted now, which neither question looks for that far back
			}
			want, err := readHistories(ctx, db, whole, store.TimeValue(j.since.Add(-openFor)), string(engine.OutcomeInterrupted))
			if err != nil {
				t.Fatal(err)
			}
			got, err := j.OpenHistories(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range long {
				legs, segs, ok, err := j.History(ctx, id)
				if err != nil || !ok {
					t.Fatal(id, ok, err)
				}
				if _, twice := got[id]; twice {
					t.Errorf("%s was up for more than a day", id)
				}
				got[id] = engine.CallHistory{Legs: legs, Segments: segs}
			}
			if !reflect.DeepEqual(got, want) || len(want) != map[bool]int{false: 18, true: 10}[closed] {
				t.Errorf("closed %v: %v, want %v", closed, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
			}
		}
	})
}
