package reports_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// The reports over queue callbacks, menu paths, agent logins and the
// audit log read what other parts write: the callback calls a queue
// places, the menu segments of the digital receptionist and the audit
// entries of logins, breaks and changes. This test writes those rows the
// way their writers do, on the day of the scripted morning, and holds
// each report against numbers worked out by hand:
//
//	08:30 UTC a caller on queue 700 books a callback after 40 s.
//	08:40 Bob (202) takes the callback; the caller answers after 6 s.
//	08:50 Dave (204) takes one; nobody answers in 30 s.
//	08:55 one is never taken by an agent.
//	10:00, 10:05, 10:10 three callers in menu 800: key 1 after 8 s,
//	      key 1 after 12 s, no choice after 15 s.
//	Audit: Bob logs in to 700 at 07:00, Dave's break from 08:00 to 08:15,
//	Bob logged out by the system at 11:00, a change in Sales at 09:30 and
//	a login the evening before (22:30 UTC on Sunday, before the Berlin day).
func TestReportsOverCallbacksMenusAndTheAuditLogCountWhatWasWritten(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		seed(t, db, played{})
		ctx := context.Background()
		at := func(s string) time.Time {
			v, err := time.Parse("15:04:05", s)
			if err != nil {
				t.Fatal(err)
			}
			return day.Add(time.Duration(v.Hour()-9)*time.Hour + time.Duration(v.Minute())*time.Minute + time.Duration(v.Second())*time.Second)
		}
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := db.Exec(ctx, q, args...); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		now := store.TimeValue(day.Add(-time.Hour))
		exec(`INSERT INTO ivr_menus (id, number, department_id, name, created_at, updated_at) VALUES (1, '800', 2, 'Front desk', ?, ?)`, now, now)

		queue := engine.Ref{Kind: queues.Kind, ID: "1"}
		menu := engine.Ref{Kind: ivr.Kind, ID: "1"}
		caller := engine.Party{Number: "+493023125501"}
		records := []engine.CallRecord{{
			ID: "q1", Direction: engine.DirectionInbound, DepartmentID: "2", From: caller, To: engine.Party{Number: "700"},
			StartedAt: at("08:30:00"), EndedAt: at("08:30:40"), Outcome: engine.OutcomeCancelled,
			Segments: []engine.Segment{{Kind: "queue", Target: queue, StartedAt: at("08:30:00"), EndedAt: at("08:30:40"), Result: "callback"}},
		}, {
			ID: "cb1", Direction: engine.DirectionOutbound, DepartmentID: "2",
			From:      engine.Party{ExtensionID: "2", Extension: "202", Name: "Bob", DeviceID: "dev-202", Number: "202"},
			To:        caller,
			StartedAt: at("08:40:00"), AnsweredAt: at("08:40:06"), EndedAt: at("08:42:00"), Outcome: engine.OutcomeAnswered,
			Segments: []engine.Segment{{Kind: queues.SegmentCallback, ExtensionID: "2", Target: queue, StartedAt: at("08:40:00"), EndedAt: at("08:40:06"), Result: "answered"}},
		}, {
			ID: "cb2", Direction: engine.DirectionOutbound, DepartmentID: "2",
			From:      engine.Party{ExtensionID: "4", Extension: "204", Name: "Dave", DeviceID: "dev-204", Number: "204"},
			To:        caller,
			StartedAt: at("08:50:00"), EndedAt: at("08:50:30"), Outcome: engine.OutcomeNoAnswer,
			Segments: []engine.Segment{{Kind: queues.SegmentCallback, ExtensionID: "4", Target: queue, StartedAt: at("08:50:00"), EndedAt: at("08:50:30"), Result: "no_answer"}},
		}, {
			ID: "cb3", Direction: engine.DirectionOutbound, DepartmentID: "2", From: engine.Party{Number: "700"}, To: caller,
			StartedAt: at("08:55:00"), EndedAt: at("08:56:00"), Outcome: engine.OutcomeNoAnswer,
			Segments: []engine.Segment{{Kind: queues.SegmentCallback, Target: queue, StartedAt: at("08:55:00"), EndedAt: at("08:56:00"), Result: "not_taken"}},
		}}
		for i, m := range []struct {
			start  string
			secs   int
			result string
			keys   string
		}{{"10:00:00", 8, ivr.ResultKey, "1"}, {"10:05:00", 12, ivr.ResultKey, "1"}, {"10:10:00", 15, ivr.ResultTimeout, ""}} {
			s := at(m.start)
			e := s.Add(time.Duration(m.secs) * time.Second)
			records = append(records, engine.CallRecord{
				ID: "m" + string(rune('1'+i)), Direction: engine.DirectionInbound, DepartmentID: "2", From: caller, To: engine.Party{Number: "800"},
				StartedAt: s, EndedAt: e.Add(time.Minute), Outcome: engine.OutcomeCancelled,
				Segments: []engine.Segment{{Kind: ivr.SegmentIVR, Target: menu, StartedAt: s, EndedAt: e, Result: m.result, Detail: m.keys}},
			})
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error { return calling.WriteCalls(ctx, tx, records) }); err != nil {
			t.Fatal(err)
		}
		for _, a := range []struct {
			at, actor, via, action, targetType, targetID string
			dept                                         int
			details                                      string
		}{
			{"07:00:00", "Bob", "session", "queue.agent_logged_in", "queue", "1", 2, `{"extension_id":"2","reason":"self"}`},
			{"08:00:00", "Dave", "session", "queue.break_started", "extension", "4", 2, `{}`},
			{"08:15:00", "Dave", "session", "queue.break_ended", "extension", "4", 2, `{}`},
			{"11:00:00", "", "system", "queue.agent_logged_out", "queue", "1", 2, `{"extension_id":"2","reason":"missed_calls"}`},
			{"09:30:00", "Admin", "session", "extension.updated", "extension", "3", 3, `{}`},
		} {
			exec(`INSERT INTO audit_log (at, actor_name, via, ip, action, target_type, target_id, department_id, details)
				VALUES (?, ?, ?, '', ?, ?, ?, ?, ?)`, store.TimeValue(at(a.at)), a.actor, a.via, a.action, a.targetType, a.targetID, a.dept, a.details)
		}
		exec(`INSERT INTO audit_log (at, actor_name, via, ip, action, target_type, target_id, department_id, details)
			VALUES (?, 'Bob', 'session', '', 'queue.agent_logged_in', 'queue', '1', 2, '{"extension_id":"2","reason":"self"}')`,
			store.TimeValue(time.Date(2026, 12, 6, 22, 30, 0, 0, time.UTC)))

		end := at("12:00:00")
		support := access.Scope{IDs: []int64{2}}
		sales := access.Scope{IDs: []int64{3}}

		t.Run("queue callbacks", func(t *testing.T) {
			res := report(t, db, "queue_callbacks", all, end)
			check(t, res, expect{key: "queue", rows: map[string]map[string]any{"700": {
				"callbacks_booked": 1, "callbacks_placed": 2, "callbacks_answered": 1, "callbacks_failed": 1, "callbacks_not_taken": 1,
			}}})
			res = report(t, db, "queue_callbacks_failed", all, end)
			if len(res.Rows) != 1 || res.Total != 1 {
				t.Fatalf("failed callbacks: %v", res.Rows)
			}
			check(t, res, expect{key: "call_id", rows: map[string]map[string]any{"cb2": {
				"queue": "700", "agent": "204", "agent_name": "Dave", "number": "+493023125501",
			}}})
			if res := report(t, db, "queue_callbacks_failed", all, end, "extension_id", "2"); len(res.Rows) != 0 {
				t.Errorf("Bob's callbacks did not fail: %v", res.Rows)
			}
			if res := report(t, db, "queue_callbacks", sales, end); len(res.Rows) != 0 {
				t.Errorf("Sales sees the Support queue: %v", res.Rows)
			}
		})

		t.Run("menu paths", func(t *testing.T) {
			res := report(t, db, "ivr_paths", all, end)
			if len(res.Rows) != 2 {
				t.Fatalf("menu paths: %v", res.Rows)
			}
			first := res.Rows[0]
			if first["result"] != "key" || first["keys"] != "1" || !same(first["calls"], 2) || !same(first["duration_ms_avg"], 10000) {
				t.Errorf("most taken path: %v", first)
			}
			second := res.Rows[1]
			if second["result"] != "timeout" || !same(second["calls"], 1) || !same(second["duration_ms_avg"], 15000) {
				t.Errorf("second path: %v", second)
			}
			checkTotals(t, res, map[string]any{"calls": 3})
			if res := report(t, db, "ivr_paths", sales, end); len(res.Rows) != 0 {
				t.Errorf("Sales sees the Support menu: %v", res.Rows)
			}
		})

		t.Run("agent logins", func(t *testing.T) {
			res := report(t, db, "agent_logins", all, end)
			if res.Total != 4 || len(res.Rows) != 4 {
				t.Fatalf("logins: %d %v", res.Total, res.Rows)
			}
			want := []map[string]any{
				{"action": "agent_logged_out", "extension": "202", "name": "Bob", "queue": "700", "reason": "missed_calls", "actor": ""},
				{"action": "break_ended", "extension": "204", "name": "Dave", "queue": ""},
				{"action": "break_started", "extension": "204", "name": "Dave", "queue": "", "actor": "Dave"},
				{"action": "agent_logged_in", "extension": "202", "queue": "700", "queue_name": "Support queue", "reason": "self"},
			}
			for i, w := range want {
				for k, v := range w {
					if !same(res.Rows[i][k], v) {
						t.Errorf("row %d: %s is %v, want %v", i, k, res.Rows[i][k], v)
					}
				}
			}
			if res := report(t, db, "agent_logins", all, end, "extension_id", "4"); res.Total != 2 {
				t.Errorf("Dave's entries: %v", res.Rows)
			}
			if res := report(t, db, "agent_logins", all, end, "queue_id", "1"); res.Total != 2 {
				t.Errorf("entries of queue 700: %v", res.Rows)
			}
			if res := report(t, db, "agent_logins", sales, end); res.Total != 0 {
				t.Errorf("Sales sees Support's logins: %v", res.Rows)
			}
		})

		t.Run("audit log", func(t *testing.T) {
			res := report(t, db, "audit", all, end)
			if res.Total != 5 {
				t.Fatalf("audit entries: %d %v", res.Total, res.Rows)
			}
			if res.Rows[0]["action"] != "queue.agent_logged_out" || res.Rows[0]["via"] != "system" {
				t.Errorf("newest entry: %v", res.Rows[0])
			}
			if res := report(t, db, "audit", support, end); res.Total != 4 {
				t.Errorf("Support's entries: %d", res.Total)
			}
			if res := report(t, db, "audit", all, end, "action", "queue"); res.Total != 4 {
				t.Errorf("queue entries: %d", res.Total)
			}
			if res := report(t, db, "audit", all, end, "action", "queue.break_started"); res.Total != 1 {
				t.Errorf("break starts: %d", res.Total)
			}
			if res := report(t, db, "audit", all, end, "action", "queue.break"); res.Total != 0 {
				t.Errorf("a part of a word matched: %d", res.Total)
			}
			if res := report(t, db, "audit", sales, end); res.Total != 1 || res.Rows[0]["department"] != "Sales" {
				t.Errorf("Sales' entries: %v", res.Rows)
			}
		})
	})
}
