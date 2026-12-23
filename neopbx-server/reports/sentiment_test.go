package reports_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The sentiment report (#601) answers an average per queue and day, and
// only of a day that is over, with at least five scored calls of at least
// two agents: anything less would show single calls or rate one person.
// Queue 700 on Monday: the answered scores 5, 4, 4, 2 and 2 (one
// call with the recordings 1 and 3), no score, an abandoned call and an
// emergency call; on Tuesday four calls. Queue 701 (Sales) has one on
// Monday, and on Tuesday five that one agent took.
func TestTheSentimentReportAveragesAQueuesDay(t *testing.T) {
	p := play(t)
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		seed(t, db, p)
		ctx := context.Background()
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := db.Exec(ctx, q, args...); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		created := store.TimeValue(day.Add(-48 * time.Hour))
		exec(`INSERT INTO queues (id, number, department_id, name, strategy, sla_seconds, created_at, updated_at)
			VALUES (2, '701', 3, 'Sales queue', 'hunt', 60, ?, ?)`, created, created)
		n, agent := 0, func(n int) int { return 1 + n%2 }
		call := func(queue int, at time.Time, result string, emergency int, scores ...any) {
			t.Helper()
			n++
			id := fmt.Sprintf("mood-%d", n)
			from, to := store.TimeValue(at), store.TimeValue(at.Add(10*time.Second))
			exec(`INSERT INTO calls (id, department_id, direction, started_at, ended_at, talk_ms, outcome, answered_extension_id)
				VALUES (?, 2, 'inbound', ?, ?, 60000, 'answered', ?)`, id, from, to, fmt.Sprint(agent(n)))
			exec(`INSERT INTO call_segments (call_id, position, kind, target_kind, target_id, started_at, ended_at, result)
				VALUES (?, 0, 'queue_offer', 'queue', ?, ?, ?, ?)`, id, fmt.Sprint(queue), from, to, result)
			for i, score := range scores {
				rec := fmt.Sprintf("%s-%d", id, i)
				exec(`INSERT INTO recordings (id, call_id, reason, state, emergency, started_at, created_at) VALUES (?, ?, 'rule', 'ready', ?, ?, ?)`,
					rec, id, emergency, from, from)
				exec(`INSERT INTO speech_results (recording_id, sentiment_score, created_at, updated_at) VALUES (?, ?, ?, ?)`, rec, score, from, from)
			}
		}
		tuesday := day.Add(24 * time.Hour)
		for i, scores := range [][]any{{5}, {4}, {4}, {2}, {1, 3}, {nil}} {
			call(1, day.Add(time.Duration(i)*time.Minute), "answered", 0, scores...)
		}
		call(1, day, "abandoned", 0, 1)
		call(1, day, "answered", 1, 1)
		for range 4 {
			call(1, tuesday, "answered", 0, 1)
		}
		call(2, day, "answered", 0, 1)
		agent = func(int) int { return 7 }
		for range 5 {
			call(2, tuesday, "answered", 0, 1)
		}

		end := tuesday.Add(24 * time.Hour)
		res := report(t, db, "queue_sentiment", all, end, "to", "2026-12-08")
		if len(res.Rows) != 4 {
			t.Fatalf("rows %v", res.Rows)
		}
		for i, want := range []struct {
			period, queue string
			calls         int
			avg           any
		}{{"2026-12-07", "700", 5, 3.4}, {"2026-12-07", "701", 1, nil}, {"2026-12-08", "700", 4, nil}, {"2026-12-08", "701", 5, nil}} {
			r := res.Rows[i]
			if r["period"] != want.period || r["queue"] != want.queue || !same(r["scored_calls"], want.calls) || !same(r["sentiment_avg"], want.avg) {
				t.Errorf("row %d is %v, want %+v", i, r, want)
			}
			for _, hidden := range []string{"score_sum", "shown_calls"} {
				if _, ok := r[hidden]; ok {
					t.Errorf("%s is answered: it gives the days with few calls away", hidden)
				}
			}
		}
		// The total has only the days shown, so it gives no other day away.
		checkTotals(t, res, map[string]any{"scored_calls": 15, "sentiment_avg": 3.4})

		// A department sees its own queues.
		res = report(t, db, "queue_sentiment", access.Scope{IDs: []int64{3}}, end, "to", "2026-12-08")
		if len(res.Rows) != 2 || res.Rows[0]["queue"] != "701" || res.Rows[1]["queue"] != "701" {
			t.Errorf("Sales sees %v", res.Rows)
		}

		// While the day runs each new call would show in the average, and
		// in another time zone the day would have other calls.
		if res = report(t, db, "queue_sentiment", all, day.Add(2*time.Hour)); res.Rows[0]["sentiment_avg"] != nil || !same(res.Rows[0]["scored_calls"], 5) {
			t.Errorf("the day that runs: %v", res.Rows[0])
		}
		if res = report(t, db, "queue_sentiment", all, end, "time_zone", "Pacific/Kiritimati"); res.Rows[0]["period"] != "2026-12-07" ||
			!same(res.Rows[0]["scored_calls"], 5) || res.Params.Location != time.UTC {
			t.Errorf("another time zone: %v", res.Rows[0])
		}
	})
}
