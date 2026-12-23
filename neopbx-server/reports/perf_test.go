package reports_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
)

// PerfRowsEnv names how many calls the performance test writes; the test
// is skipped without it. CI runs it with 200,000 calls on PostgreSQL.
const PerfRowsEnv = "NEOPBX_TEST_REPORT_ROWS"

// PerfFileEnv names a SQLite file the test keeps its calls in and reads
// them from on the next run, to try indexes without writing them again.
const PerfFileEnv = "NEOPBX_TEST_REPORT_DB"

// MaxReportTime is how long any report may take over a month of a year of
// calls.
const MaxReportTime = time.Second

// TestEveryReportAnswersInASecondOverAMillionCalls writes a year of calls
// (as many as PerfRowsEnv says): internal, inbound and outbound calls of
// 40 extensions in four departments, a fifth of them through one of four
// queues, a tenth through one of three ring groups, with their segments
// and the agents' legs, plus agent states and audit entries. Then each
// report runs over one month, as a whole and for one department, and
// must answer within MaxReportTime. One that takes longer is asked twice
// more and the fastest answer counts, so a busy machine fails nothing.
func TestEveryReportAnswersInASecondOverAMillionCalls(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv(PerfRowsEnv))
	if n <= 0 {
		t.Skipf("%s is not set", PerfRowsEnv)
	}
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		if keep := os.Getenv(PerfFileEnv); keep != "" && !db.IsPostgres() {
			if _, err := os.Stat(keep); err == nil {
				saved, err := store.OpenSQLite(keep)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = saved.Close() })
				db = saved
			}
		}
		var have int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM calls`).Scan(&have)
		if have == 0 {
			began := time.Now()
			fillYear(t, db, n, end)
			scoreQueueCalls(t, db)
			t.Logf("%d calls written in %s", n, time.Since(began).Round(time.Millisecond))
			if keep := os.Getenv(PerfFileEnv); keep != "" && !db.IsPostgres() {
				if err := db.CopySQLiteTo(ctx, keep); err != nil {
					t.Fatal(err)
				}
			}
		}
		if db.IsPostgres() {
			if _, err := db.Exec(ctx, `ANALYZE`); err != nil {
				t.Fatal(err)
			}
		} else if _, err := db.Exec(ctx, `ANALYZE`); err != nil {
			t.Fatal(err)
		}
		vals := map[string]string{"from": "2026-10-01", "to": "2026-10-31", "time_zone": "Europe/Berlin"}
		for _, scope := range []access.Scope{{All: true}, {IDs: []int64{2}}} {
			for _, def := range reports.All() {
				p, err := reports.Parse(def, func(k string) string { return vals[k] }, end, time.UTC)
				if err != nil {
					t.Fatal(err)
				}
				var res *reports.Result
				took := time.Hour
				for try := 0; try < 3 && took > MaxReportTime; try++ {
					began := time.Now()
					if res, err = reports.Run(ctx, db, def, p, scope, 50, 0, end); err != nil {
						t.Fatalf("%s: %v", def.ID, err)
					}
					took = min(took, time.Since(began))
				}
				t.Logf("%-28s %-6v %4d rows of %6d in %s", def.ID, scope.All, len(res.Rows), res.Total, took.Round(time.Millisecond))
				if took > MaxReportTime {
					t.Errorf("%s (all departments %v) took %s", def.ID, scope.All, took)
				}
			}
		}
	})
}

// scoreQueueCalls gives every call an agent of a queue took a recording
// with a sentiment score.
func scoreQueueCalls(t *testing.T, db *store.DB) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO recordings (id, call_id, reason, state, started_at, created_at)
			SELECT 'r' || s.call_id, s.call_id, 'rule', 'ready', s.started_at, s.started_at FROM call_segments s WHERE s.kind = 'queue_offer' AND s.result = 'answered'`,
		`INSERT INTO speech_results (recording_id, sentiment_score, created_at, updated_at)
			SELECT id, 1 + LENGTH(id || call_id) % 5, created_at, created_at FROM recordings`,
	} {
		if _, err := db.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
}

// fillYear writes n calls over the year before end.
func fillYear(t *testing.T, db *store.DB, n int, end time.Time) {
	t.Helper()
	ctx := context.Background()
	rnd := rand.New(rand.NewPCG(7, 11))
	ts := func(tm time.Time) string { return httpx.ISOTime(tm) }
	now := ts(end)
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatalf("%.200s: %v", q, err)
		}
	}
	exec(`INSERT INTO departments (id, name, created_at, updated_at) VALUES (2, 'Support', '` + now + `', '` + now + `'),
		(3, 'Sales', '` + now + `', '` + now + `'), (4, 'Accounting', '` + now + `', '` + now + `')`)
	var rows []string
	for i := 1; i <= 40; i++ {
		rows = append(rows, fmt.Sprintf("(%d, '%d', %d, 'Person %d', '%s', '%s')", i, 200+i, 1+i%4, i, now, now))
	}
	exec(`INSERT INTO extensions (id, number, department_id, name, created_at, updated_at) VALUES ` + strings.Join(rows, ", "))
	exec(`INSERT INTO trunks (id, name, created_at, updated_at) VALUES (1, 'Main line', '` + now + `', '` + now + `'), (2, 'Backup line', '` + now + `', '` + now + `')`)
	rows = nil
	for i := 1; i <= 4; i++ {
		rows = append(rows, fmt.Sprintf("(%d, '%d', %d, 'Queue %d', 'ring_all', 20, '%s', '%s')", i, 700+i, 1+i%4, i, now, now))
	}
	exec(`INSERT INTO queues (id, number, department_id, name, strategy, sla_seconds, created_at, updated_at) VALUES ` + strings.Join(rows, ", "))
	exec(`INSERT INTO ring_groups (id, department_id, number, name, created_at, updated_at) VALUES (1, 1, '601', 'Group 1', '` + now + `', '` + now + `'),
		(2, 2, '602', 'Group 2', '` + now + `', '` + now + `'), (3, 3, '603', 'Group 3', '` + now + `', '` + now + `')`)
	start := end.AddDate(-1, 0, 0)
	span := end.Sub(start)
	// The journal writes calls as they happen, so they lie in the table in
	// the order they started.
	times := make([]time.Time, n)
	for i := range times {
		times[i] = start.Add(time.Duration(rnd.Int64N(int64(span)))).Truncate(time.Millisecond)
	}
	slices.SortFunc(times, func(a, b time.Time) int { return a.Compare(b) })
	var calls, segs, legs, states, quality []string
	flush := func(tx *store.Tx) {
		t.Helper()
		write := func(head string, list *[]string) {
			if len(*list) == 0 {
				return
			}
			if _, err := tx.Exec(ctx, head+strings.Join(*list, ", ")); err != nil {
				t.Fatalf("%s: %v", head, err)
			}
			*list = (*list)[:0]
		}
		write(`INSERT INTO calls (id, department_id, direction, from_number, from_extension_id, to_number, to_extension_id,
			answered_extension_id, trunk_id, did, started_at, answered_at, ended_at, ring_ms, talk_ms, outcome, ended_by) VALUES `, &calls)
		write(`INSERT INTO call_segments (call_id, position, kind, extension_id, target_kind, target_id, started_at, ended_at, duration_ms, result) VALUES `, &segs)
		write(`INSERT INTO call_legs (call_id, position, channel_id, role, extension_id, started_at, ended_at, result) VALUES `, &legs)
		write(`INSERT INTO call_quality (call_id, channel_id, device_id, reported_at, level, summary) VALUES `, &quality)
		write(`INSERT INTO queue_agent_states (queue_id, extension_id, state, started_at, ended_at) VALUES `, &states)
	}
	q := func(s string) string { return "'" + s + "'" }
	err := db.InTx(ctx, func(tx *store.Tx) error {
		for i := 0; i < n; i++ {
			at := times[i]
			id := fmt.Sprintf("p%07d", i)
			from := 1 + rnd.IntN(40)
			to := 1 + rnd.IntN(40)
			dept := 1 + from%4
			ring := time.Duration(rnd.IntN(30000)) * time.Millisecond
			talk := time.Duration(rnd.IntN(600000)) * time.Millisecond
			answered := rnd.IntN(10) < 7
			outcome := "answered"
			if !answered {
				outcome = []string{"no_answer", "busy", "cancelled", "failed"}[rnd.IntN(4)]
				talk = 0
			}
			direction, trunk, did, fromNum, toNum := "internal", "", "", strconv.Itoa(200+from), strconv.Itoa(200+to)
			fromExt, toExt := strconv.Itoa(from), strconv.Itoa(to)
			switch r := rnd.IntN(10); {
			case r < 4:
				direction, trunk, did, fromNum, fromExt = "inbound", strconv.Itoa(1+rnd.IntN(2)), fmt.Sprintf("+4930231250%02d", rnd.IntN(20)), fmt.Sprintf("+4930231259%02d", rnd.IntN(100)), ""
			case r < 7:
				direction, trunk, toNum, toExt = "outbound", strconv.Itoa(1+rnd.IntN(2)), fmt.Sprintf("+493023125%03d", rnd.IntN(1000)), ""
			}
			ansExt := ""
			if answered && toExt != "" {
				ansExt = toExt
			}
			answeredAt, endedAt := "NULL", q(ts(at.Add(ring+talk)))
			if answered {
				answeredAt = q(ts(at.Add(ring)))
			}
			kind := rnd.IntN(10)
			if direction == "inbound" && kind < 5 {
				// through a queue: the wait, an offer, maybe the answer
				queue := strconv.Itoa(1 + rnd.IntN(4))
				agent := strconv.Itoa(1 + rnd.IntN(40))
				result := "answered"
				if !answered {
					result = "abandoned"
				}
				toExt, ansExt = "", ""
				if answered {
					ansExt = agent
				}
				half := ring / 2
				segs = append(segs,
					fmt.Sprintf("(%s, 0, 'queue', '', 'queue', '%s', %s, %s, %d, '')", q(id), queue, q(ts(at)), q(ts(at.Add(half))), half.Milliseconds()),
					fmt.Sprintf("(%s, 1, 'queue_offer', '%s', 'queue', '%s', %s, %s, %d, '%s')", q(id), agent, queue, q(ts(at.Add(half))), q(ts(at.Add(ring))), (ring-half).Milliseconds(), result))
				legs = append(legs, fmt.Sprintf("(%s, 1, '%s-1', 'callee', '%s', %s, %s, '%s')", q(id), id, agent, q(ts(at.Add(half))), q(ts(at.Add(ring))), result))
				if answered {
					segs = append(segs, fmt.Sprintf("(%s, 2, 'talk', '%s', '', '', %s, %s, %d, 'answered')", q(id), agent, q(ts(at.Add(ring))), endedAt, talk.Milliseconds()))
				}
			} else if direction == "internal" && kind < 2 {
				group := strconv.Itoa(1 + rnd.IntN(3))
				for m := 0; m < 3; m++ {
					res := "no_answer"
					if answered && m == 0 {
						res = "answered"
					}
					segs = append(segs, fmt.Sprintf("(%s, %d, 'ring_group_member', '%d', 'ring_group', '%s', %s, %s, %d, '%s')",
						q(id), m, 1+(from+m)%40, group, q(ts(at)), q(ts(at.Add(ring))), ring.Milliseconds(), res))
				}
			}
			if fromExt != "" && answered {
				// the caller's web caller measured the call, and a call flow tagged some
				legs = append(legs, fmt.Sprintf("(%s, 0, '%s-0', 'caller', '%s', %s, %s, 'answered')", q(id), id, fromExt, q(ts(at)), endedAt))
				level := []string{"good", "good", "fair", "poor"}[rnd.IntN(4)]
				quality = append(quality, fmt.Sprintf(`(%s, '%s-0', '%s', %s, '%s', '{"mos":3.4,"level":"%s","reason":"jitter","relayed":true}')`,
					q(id), id, fromExt, endedAt, level, level))
			}
			if i%10 == 0 {
				segs = append(segs, fmt.Sprintf("(%s, 9, 'tag', '', '', '', %s, %s, 0, '')", q(id), q(ts(at)), q(ts(at))))
			}
			calls = append(calls, fmt.Sprintf("(%s, %d, '%s', '%s', '%s', '%s', '%s', '%s', '%s', '%s', %s, %s, %s, %d, %d, '%s', 'caller')",
				q(id), dept, direction, fromNum, fromExt, toNum, toExt, ansExt, trunk, did, q(ts(at)), answeredAt, endedAt,
				ring.Milliseconds(), talk.Milliseconds(), outcome))
			if i%20 == 0 {
				st := at.Truncate(time.Second)
				states = append(states, fmt.Sprintf("(%d, %d, '%s', %s, %s)", 1+rnd.IntN(4), 1+rnd.IntN(40),
					[]string{"available", "ringing", "busy", "wrap_up", "on_break"}[rnd.IntN(5)], q(ts(st)), q(ts(st.Add(time.Duration(rnd.IntN(900))*time.Second)))))
			}
			if len(calls) >= 400 {
				flush(tx)
			}
		}
		flush(tx)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
