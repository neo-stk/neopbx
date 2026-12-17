package reports_test

import (
	"context"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
)

// The queue chats report (#523) reads the lines that end a chat's wait
// for a queue, as the chat service writes them: the take, the close, the
// hand on, each with the queue and the wait as internal vars. The
// scripted morning's calls stay in the store, so the call reports must
// not move. The report runs for Monday 2026-12-07 in Berlin, which is
// 2026-12-06 23:00 to 2026-12-07 23:00 UTC. Queue 700 (Support, SLA 20 s):
//
//	09:00:15 taken after 15 s            within the SLA
//	09:01:00 taken after 20 s            within the SLA (at most the SLA time)
//	09:05:00 taken after 50 s            after the SLA
//	09:10:00 closed after 5 min          not taken
//	09:12:00 handed on after 30 s        not taken
//	23:00:05 (Dec 6) taken after 5 s     began at the period's first instant
//	23:00:10 (Dec 6) taken after 11 s    began before the period: left out
//	23:01:00 (Dec 7) taken after 2 min   began in the period, ended after it
//	23:00:40 (Dec 7) taken after 10 s    began after the period: left out
//
// Queue 701 (Sales, SLA 60 s): one chat taken after 45 s. Queue 702
// (Support) has no chats. A take of a chat that waited for no queue, and
// a contact's message, count nowhere.
func TestTheQueueChatsReportCountsEachQueuesChatWaits(t *testing.T) {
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
			VALUES (2, '701', 3, 'Sales queue', 'hunt', 60, ?, ?), (3, '702', 2, 'Quiet queue', 'hunt', 30, ?, ?)`, created, created, created, created)
		exec(`INSERT INTO chat_conversations (id, kind, department_id, state, destination_kind, destination_id, created_at, updated_at)
			VALUES (1, 'external', 2, 'active', 'queue', '1', ?, ?)`, created, created)
		end := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		calls := report(t, db, "queue_performance", all, end)
		for _, l := range []struct {
			at, code, vars string
		}{
			{"2026-12-07T09:00:15Z", "taken", `{"name":"Bob","_queue_id":"1","_waited_ms":"15000"}`},
			{"2026-12-07T09:01:00Z", "taken", `{"name":"Bob","_queue_id":"1","_waited_ms":"20000"}`},
			{"2026-12-07T09:05:00Z", "taken", `{"name":"Dave","_queue_id":"1","_waited_ms":"50000"}`},
			{"2026-12-07T09:10:00Z", "closed", `{"name":"Mia","_queue_id":"1","_waited_ms":"300000"}`},
			{"2026-12-07T09:12:00Z", "transferred_to_destination", `{"name":"Mia","to":"Sales","_queue_id":"1","_waited_ms":"30000"}`},
			{"2026-12-06T23:00:05Z", "taken", `{"name":"Bob","_queue_id":"1","_waited_ms":"5000"}`},
			{"2026-12-06T23:00:10Z", "taken", `{"name":"Bob","_queue_id":"1","_waited_ms":"11000"}`},
			{"2026-12-07T23:01:00Z", "taken", `{"name":"Bob","_queue_id":"1","_waited_ms":"120000"}`},
			{"2026-12-07T23:00:40Z", "taken", `{"name":"Bob","_queue_id":"1","_waited_ms":"10000"}`},
			{"2026-12-07T10:00:00Z", "taken", `{"name":"Carol","_queue_id":"2","_waited_ms":"45000"}`},
			{"2026-12-07T10:30:00Z", "taken", `{"name":"Carol"}`},
			{"2026-12-07T10:31:00Z", "", ``},
		} {
			at, err := time.Parse(time.RFC3339, l.at)
			if err != nil {
				t.Fatal(err)
			}
			kind := "system"
			if l.code == "" {
				kind = "contact"
			}
			exec(`INSERT INTO chat_messages (conversation_id, author_kind, body, system_code, system_vars, created_at)
				VALUES (1, ?, 'a body that names "_queue_id"', ?, ?, ?)`, kind, l.code, l.vars, store.TimeValue(at))
		}

		res := report(t, db, "queue_chats", all, end)
		if len(res.Rows) != 3 {
			t.Fatalf("rows %v, want the three queues", res.Rows)
		}
		check(t, res, expect{key: "queue", rows: map[string]map[string]any{
			"700": {"name": "Support queue", "sla_seconds": 20, "chats": 7, "chats_taken": 5, "chats_not_taken": 2, "chats_taken_in_sla": 3,
				"sla_percent": 60.0, "wait_ms_avg": 42000, "wait_ms_max": 300000},
			"701": {"sla_seconds": 60, "chats": 1, "chats_taken": 1, "chats_not_taken": 0, "chats_taken_in_sla": 1,
				"sla_percent": 100.0, "wait_ms_avg": 45000, "wait_ms_max": 45000},
			"702": {"sla_seconds": 30, "chats": 0, "chats_taken": 0, "chats_not_taken": 0, "chats_taken_in_sla": 0,
				"sla_percent": nil, "wait_ms_avg": nil, "wait_ms_max": 0},
		}})
		if _, ok := res.Rows[0]["taken_wait_ms"]; ok {
			t.Error("the wait sum is answered")
		}
		checkTotals(t, res, map[string]any{"chats": 8, "chats_taken": 6, "chats_not_taken": 2, "chats_taken_in_sla": 4,
			"sla_percent": 66.7, "wait_ms_avg": 42500, "wait_ms_max": 300000, "sla_seconds": nil})

		// The report's SLA time holds for every queue.
		res = report(t, db, "queue_chats", all, end, "sla_seconds", "50")
		check(t, res, expect{key: "queue", rows: map[string]map[string]any{
			"700": {"sla_seconds": 50, "chats_taken_in_sla": 4, "sla_percent": 80.0},
			"701": {"sla_seconds": 50, "chats_taken_in_sla": 1},
		}})

		// One queue, and a department, see only their own chats.
		res = report(t, db, "queue_chats", all, end, "queue_id", "2")
		if len(res.Rows) != 1 {
			t.Fatalf("queue 701 alone: %v", res.Rows)
		}
		check(t, res, expect{key: "queue", rows: map[string]map[string]any{"701": {"chats": 1, "chats_taken": 1}}})
		res = report(t, db, "queue_chats", access.Scope{IDs: []int64{3}}, end)
		if len(res.Rows) != 1 || res.Rows[0]["queue"] != "701" {
			t.Fatalf("Sales sees %v", res.Rows)
		}

		// The next day holds the chat that began after midnight.
		res = report(t, db, "queue_chats", all, end, "from", "2026-12-08", "to", "2026-12-08")
		check(t, res, expect{key: "queue", rows: map[string]map[string]any{"700": {"chats": 1, "chats_taken": 1, "wait_ms_avg": 10000}}})

		// The call reports do not move.
		after := report(t, db, "queue_performance", all, end)
		for i, r := range calls.Rows {
			for k, v := range r {
				if !same(after.Rows[i][k], v) && !(v == nil && after.Rows[i][k] == nil) {
					t.Errorf("queue_performance %s %s: %v with chats, %v without", r["queue"], k, after.Rows[i][k], v)
				}
			}
		}
		check(t, after, expect{key: "queue", rows: map[string]map[string]any{"700": {"received": 3, "handled": 1}}})

		// The CSV file carries the chat columns, the wait in seconds.
		x := reports.Texts{T: func(key string, _ i18n.Vars) string { return key }, H: humanize.New(humanize.Prefs{Language: "en", Zone: time.UTC}), Lang: "en"}
		raw, err := x.CSV(report(t, db, "queue_chats", all, end))
		if err != nil {
			t.Fatal(err)
		}
		lines, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(raw), exportfile.BOM))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"server.reports.col.queue", "server.reports.col.name", "server.reports.col.sla_seconds", "server.reports.col.chats",
			"server.reports.col.chats_taken", "server.reports.col.chats_not_taken", "server.reports.col.chats_taken_in_sla",
			"server.reports.col.sla_percent", "server.reports.in_seconds", "server.reports.in_seconds"}
		if strings.Join(lines[0], "|") != strings.Join(want, "|") {
			t.Errorf("header %q", lines[0])
		}
		if got := strings.Join(lines[1], "|"); got != "700|Support queue|20|7|5|2|3|60.0|42|300" {
			t.Errorf("queue 700 in the CSV: %s", got)
		}
	})
}
