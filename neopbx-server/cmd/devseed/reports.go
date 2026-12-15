package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
)

// The reports' sample week (docs/reports.md): on the six days before the
// seed, calls through the support queue (answered, abandoned, a booked
// callback that was called back and one that failed), through ring group
// 600 and the main menu 800, the queue agents' states and logins, events
// of the server, and two scheduled reports with their runs. Outside
// numbers come from +49 30 23125 (decision P24).
// seedTimeZone is the server's time zone the seed sets.
const seedTimeZone = "Europe/Berlin"

// sampleDay0 is the day after the sample weeks of calls: today's date in
// the seed's time zone, at 00:00 UTC. The reports' default period is the
// last seven days in that zone, and from 23:00 UTC (22:00 in summer) its
// date is a day ahead of UTC's: weeks counted back from the UTC date would
// lose their first day (#783). The calls keep their UTC hours.
func sampleDay0(now time.Time) time.Time {
	loc, err := time.LoadLocation(seedTimeZone)
	if err != nil {
		loc = time.UTC
	}
	y, m, d := now.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func seedReports(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	id := func(sqlText string, args ...any) (int64, error) {
		var n int64
		err := tx.QueryRow(ctx, sqlText, args...).Scan(&n)
		return n, err
	}
	queue, err := id(`SELECT id FROM queues WHERE number = '700'`)
	if err != nil {
		return "", fmt.Errorf("queue 700: %w", err)
	}
	group, err := id(`SELECT id FROM ring_groups WHERE number = '600'`)
	if err != nil {
		return "", fmt.Errorf("ring group 600: %w", err)
	}
	menu, err := id(`SELECT id FROM ivr_menus WHERE number = '800'`)
	if err != nil {
		return "", fmt.Errorf("menu 800: %w", err)
	}
	ext := func(n string) string { return fmt.Sprint(s.extensions[n]) }
	plusnet := fmt.Sprint(s.trunks["plusnet"])
	fernhill := fmt.Sprint(s.departments["Fernhill IT"])
	support := fmt.Sprint(s.departments["Support"])
	qref := engine.Ref{Kind: "queue", ID: fmt.Sprint(queue)}
	gref := engine.Ref{Kind: "ring_group", ID: fmt.Sprint(group)}
	mref := engine.Ref{Kind: "ivr_menu", ID: fmt.Sprint(menu)}
	day0 := sampleDay0(s.now)
	var recs []engine.CallRecord
	seq := 0
	// One day of the support queue: the wait, which agents rang, who
	// answered (or how it ended) and the talk.
	queuePlan := []struct {
		hour, minute int
		wait         time.Duration
		ring         []string
		answered     string
		end          string // abandoned, callback
		talk         time.Duration
	}{
		{8, 5, 12 * time.Second, []string{"202"}, "202", "", 3*time.Minute + 10*time.Second},
		{8, 40, 34 * time.Second, []string{"202", "203"}, "203", "", 6 * time.Minute},
		{9, 15, 18 * time.Second, []string{"203"}, "203", "", 2*time.Minute + 30*time.Second},
		{10, 2, 47 * time.Second, []string{"202", "203"}, "", "abandoned", 0},
		{11, 30, 8 * time.Second, []string{"200"}, "200", "", 9*time.Minute + 5*time.Second},
		{13, 10, 95 * time.Second, []string{"202", "203", "200"}, "", "callback", 0},
		{14, 45, 25 * time.Second, []string{"202"}, "202", "", 4 * time.Minute},
		{16, 20, 21 * time.Second, []string{"203", "202"}, "", "abandoned", 0},
	}
	for d := 6; d >= 1; d-- {
		day := day0.Add(-time.Duration(d) * 24 * time.Hour)
		for i, p := range queuePlan {
			seq++
			cid := fmt.Sprintf("rep%04d", seq)
			start := day.Add(time.Duration(p.hour)*time.Hour + time.Duration(p.minute+d)*time.Minute)
			wait := p.wait + time.Duration(d)*time.Second
			caller := fmt.Sprintf("+4930231253%02d", (i*7+d)%100)
			r := engine.CallRecord{ID: cid, Direction: engine.DirectionInbound, DepartmentID: fernhill, TrunkID: plusnet, DID: "+493023125006",
				From: engine.Party{Number: caller, TrunkID: plusnet}, To: engine.Party{Number: "+493023125006", Name: "Support line"},
				StartedAt: start, Cause: asterisk.CauseNormal}
			legs := []engine.LegRecord{{Channel: asterisk.ChannelID(cid + "-1"), Role: engine.RoleCaller, TrunkID: plusnet, Number: caller, StartedAt: start}}
			// the agents ring one after the other over the wait
			slice := wait / time.Duration(len(p.ring)+1)
			at := start
			segs := []engine.Segment{{Kind: "queue", Target: qref, StartedAt: at, EndedAt: at.Add(slice)}}
			at = at.Add(slice)
			for j, a := range p.ring {
				end := at.Add(slice)
				if j == len(p.ring)-1 {
					end = start.Add(wait)
				}
				result := "no_answer"
				if a == p.answered {
					result = "answered"
				} else if j == len(p.ring)-1 && p.end != "" {
					result = p.end
				}
				segs = append(segs, engine.Segment{Kind: "queue_offer", ExtensionID: ext(a), Target: qref, StartedAt: at, EndedAt: end, Result: result})
				leg := engine.LegRecord{Channel: asterisk.ChannelID(fmt.Sprintf("%s-%d", cid, j+2)), Role: engine.RoleCallee, ExtensionID: ext(a),
					Number: a, StartedAt: at, RingingAt: at.Add(200 * time.Millisecond), EndedAt: end, Result: engine.LegNoAnswer}
				if a == p.answered {
					leg.AnsweredAt, leg.Result = end, engine.LegAnswered
				} else if result != "no_answer" {
					leg.Result = engine.LegCancelled
				}
				legs = append(legs, leg)
				at = end
			}
			switch {
			case p.answered != "":
				r.AnsweredAt, r.EndedAt = start.Add(wait), start.Add(wait+p.talk)
				r.AnsweredBy = &engine.Party{ExtensionID: ext(p.answered)}
				r.Outcome, r.EndedBy = engine.OutcomeAnswered, engine.EndedByCaller
				segs = append(segs, engine.Segment{Kind: "talk", ExtensionID: ext(p.answered), StartedAt: r.AnsweredAt, EndedAt: r.EndedAt, Result: "answered"})
				legs[0].AnsweredAt = r.AnsweredAt
				for k := range legs {
					if legs[k].Result == engine.LegAnswered {
						legs[k].EndedAt = r.EndedAt
					}
				}
			default:
				r.EndedAt = start.Add(wait)
				r.Outcome, r.EndedBy = engine.OutcomeCancelled, engine.EndedByCaller
			}
			legs[0].EndedAt, legs[0].Result = r.EndedAt, engine.LegHungUp
			r.Segments, r.Legs = segs, legs
			recs = append(recs, r)
			if p.end == "callback" {
				// The queue calls back an hour later: the agent takes it;
				// on even days the caller answers, on odd days not.
				seq++
				cb := fmt.Sprintf("rep%04d", seq)
				placed := start.Add(time.Hour)
				agent := "202"
				c := engine.CallRecord{ID: cb, Direction: engine.DirectionOutbound, DepartmentID: fernhill, TrunkID: plusnet, StartedAt: placed,
					From: engine.Party{ExtensionID: ext(agent), Extension: agent, DeviceID: "1", Number: agent}, To: engine.Party{Number: caller},
					Cause: asterisk.CauseNormal, EndedBy: engine.EndedByCaller}
				c.Segments = []engine.Segment{{Kind: "queue_callback", ExtensionID: ext(agent), Target: qref, StartedAt: placed, EndedAt: placed.Add(6 * time.Second)}}
				if d%2 == 0 {
					c.AnsweredAt, c.EndedAt, c.Outcome = placed.Add(14*time.Second), placed.Add(3*time.Minute), engine.OutcomeAnswered
				} else {
					c.EndedAt, c.Outcome = placed.Add(40*time.Second), engine.OutcomeNoAnswer
				}
				recs = append(recs, c)
			}
		}
		// Ring group 600: answered, nobody answers, the caller gives up.
		for k, kind := range []string{"answered", "no_answer", "cancelled"} {
			seq++
			cid := fmt.Sprintf("rep%04d", seq)
			start := day.Add(time.Duration(9+3*k)*time.Hour + time.Duration(17+d)*time.Minute)
			ring := time.Duration(6+k*7) * time.Second
			r := engine.CallRecord{ID: cid, Direction: engine.DirectionInternal, DepartmentID: support, StartedAt: start, Cause: asterisk.CauseNormal,
				From: engine.Party{ExtensionID: ext("202"), Extension: "202", Number: "202", Name: "Lea Brandt"},
				To:   engine.Party{Number: "600", Name: "Support line"}}
			members := []string{"300", "301", "302"}
			for j, m := range members {
				res := kind
				if kind == "answered" && j > 0 {
					res = "answered_elsewhere"
				}
				r.Segments = append(r.Segments, engine.Segment{Kind: "ring_group_member", ExtensionID: ext(m), Target: gref, StartedAt: start,
					EndedAt: start.Add(ring), Result: res})
			}
			switch kind {
			case "answered":
				r.AnsweredAt, r.EndedAt, r.Outcome, r.EndedBy = start.Add(ring), start.Add(ring+2*time.Minute), engine.OutcomeAnswered, engine.EndedByCallee
				r.AnsweredBy = &engine.Party{ExtensionID: ext("300")}
			case "no_answer":
				r.EndedAt, r.Outcome, r.EndedBy = start.Add(ring), engine.OutcomeNoAnswer, engine.EndedBySystem
			default:
				r.EndedAt, r.Outcome, r.EndedBy = start.Add(ring), engine.OutcomeCancelled, engine.EndedByCaller
			}
			recs = append(recs, r)
		}
		// The main menu: keys pressed, a wrong key, a timeout.
		for k, path := range []struct{ result, keys string }{{"key", "1"}, {"key", "2"}, {"key", "9,1"}, {"timeout", ""}} {
			seq++
			cid := fmt.Sprintf("rep%04d", seq)
			start := day.Add(time.Duration(10+k*2)*time.Hour + time.Duration(31+d)*time.Minute)
			caller := fmt.Sprintf("+4930231254%02d", (k*11+d)%100)
			r := engine.CallRecord{ID: cid, Direction: engine.DirectionInbound, DepartmentID: fernhill, TrunkID: plusnet, DID: "+493023125000",
				From: engine.Party{Number: caller, TrunkID: plusnet}, To: engine.Party{Number: "+493023125000", Name: "Main menu"}, StartedAt: start,
				EndedAt: start.Add(time.Duration(9+k*4) * time.Second), Outcome: engine.OutcomeNoAnswer, EndedBy: engine.EndedByCaller, Cause: asterisk.CauseNormal}
			r.Segments = []engine.Segment{{Kind: "ivr", Target: mref, StartedAt: start, EndedAt: r.EndedAt, Result: path.result, Detail: path.keys}}
			recs = append(recs, r)
		}
	}
	if err := calling.WriteCalls(ctx, tx, recs); err != nil {
		return "", err
	}
	// The agents' states: each working day from eight to five.
	states := 0
	for d := 6; d >= 1; d-- {
		day := day0.Add(-time.Duration(d) * 24 * time.Hour)
		for _, a := range []string{"202", "203", "200"} {
			at := day.Add(8 * time.Hour)
			plan := []struct {
				state string
				dur   time.Duration
			}{{"available", 50 * time.Minute}, {"ringing", 40 * time.Second}, {"busy", 6 * time.Minute}, {"wrap_up", 15 * time.Second},
				{"available", 2 * time.Hour}, {"on_break", 30 * time.Minute}, {"available", 3 * time.Hour}, {"busy", 9 * time.Minute},
				{"wrap_up", 15 * time.Second}, {"available", 2*time.Hour + 30*time.Minute}}
			for _, p := range plan {
				if _, err := tx.Exec(ctx, `INSERT INTO queue_agent_states (queue_id, extension_id, state, started_at, ended_at) VALUES (?, ?, ?, ?, ?)`,
					queue, s.extensions[a], p.state, store.TimeValue(at), store.TimeValue(at.Add(p.dur))); err != nil {
					return "", err
				}
				at = at.Add(p.dur)
				states++
			}
		}
	}
	// Logins and breaks in the audit log, as the queues write them.
	sys := auditlog.Actor{Via: auditlog.ViaSystem}
	for _, e := range []struct {
		action, ext, reason string
		hoursAgo            int
	}{{"queue.agent_logged_in", "201", "self", 30}, {"queue.agent_logged_out", "201", "missed_calls", 27}, {"queue.break_started", "203", "", 26},
		{"queue.break_ended", "203", "", 25}} {
		entry := auditlog.Entry{Action: e.action, DepartmentID: s.departments["Fernhill IT"]}
		if e.reason != "" {
			entry.TargetType, entry.TargetID, entry.Details = "queue", fmt.Sprint(queue), map[string]any{"extension_id": ext(e.ext), "reason": e.reason}
		} else {
			entry.TargetType, entry.TargetID = "extension", ext(e.ext)
		}
		if err := auditlog.Write(ctx, tx, sys, entry); err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `UPDATE audit_log SET at = ? WHERE id = (SELECT MAX(id) FROM audit_log)`,
			store.TimeValue(s.now.Add(-time.Duration(e.hoursAgo)*time.Hour))); err != nil {
			return "", err
		}
	}
	// Events of the server.
	for _, e := range []struct {
		code     string
		details  map[string]string
		hoursAgo time.Duration
	}{
		{eventlog.CodeServerStarted, map[string]string{"version": "0.0.60"}, 140},
		{eventlog.CodeCertificateWarning, map[string]string{"host": "pbx.fernhill.example", "warning": "self_signed"}, 139},
		{eventlog.CodeTrunkDown, map[string]string{"trunk_id": plusnet, "name": "Main line", "registration": "Rejected"}, 76},
		{eventlog.CodeTrunkUp, map[string]string{"trunk_id": plusnet, "name": "Main line", "registration": "Registered"}, 75},
		{eventlog.CodeBackupFailed, map[string]string{"trigger": "schedule", "error": "backup_upload_failed"}, 50},
		{eventlog.CodeAsteriskLost, nil, 30},
		{eventlog.CodeAsteriskConnected, nil, 29},
		{eventlog.CodeServerStopped, nil, 3},
		{eventlog.CodeServerStarted, map[string]string{"version": "0.0.65"}, 2},
	} {
		if err := eventlog.Write(ctx, tx, e.code, e.details, s.now.Add(-e.hoursAgo*time.Hour)); err != nil {
			return "", err
		}
	}
	// Two scheduled reports with their runs.
	owner, err := id(`SELECT id FROM accounts WHERE username = 'e2e_owner'`)
	if err != nil {
		return "", err
	}
	manager, err := id(`SELECT id FROM accounts WHERE username = 'e2e_manager'`)
	if err != nil {
		return "", err
	}
	params, _ := json.Marshal(map[string]string{"queue_id": fmt.Sprint(queue)})
	next := func(days int, hour int) any {
		return store.TimeValue(day0.AddDate(0, 0, days).Add(time.Duration(hour) * time.Hour))
	}
	weekly, err := tx.Insert(ctx, `INSERT INTO report_schedules (department_id, account_id, name, report_id, params, format, frequency, hour, weekday,
		month_day, time_zone, enabled, next_run_at, last_run_at, created_at, updated_at) VALUES (?, ?, 'Support queue, weekly', 'queue_performance', ?,
		'pdf', 'weekly', 7, 1, 1, 'Europe/Berlin', 1, ?, ?, ?, ?)`, s.departments["Fernhill IT"], owner, string(params), next(7, 6), next(-6, 6),
		store.TimeValue(s.now.Add(-20*24*time.Hour)), store.TimeValue(s.now.Add(-20*24*time.Hour)))
	if err != nil {
		return "", err
	}
	daily, err := tx.Insert(ctx, `INSERT INTO report_schedules (department_id, account_id, name, report_id, params, format, frequency, hour, weekday,
		month_day, time_zone, enabled, next_run_at, last_run_at, created_at, updated_at) VALUES (?, ?, 'Support extensions, daily', 'calls_by_extension',
		'{}', 'csv', 'daily', 8, 1, 1, '', 1, ?, ?, ?, ?)`, s.departments["Support"], manager, next(1, 7), next(0, 7),
		store.TimeValue(s.now.Add(-10*24*time.Hour)), store.TimeValue(s.now.Add(-10*24*time.Hour)))
	if err != nil {
		return "", err
	}
	for _, r := range [][2]int64{{weekly, owner}, {weekly, manager}, {daily, manager}} {
		if _, err := tx.Exec(ctx, `INSERT INTO report_schedule_recipients (schedule_id, account_id) VALUES (?, ?)`, r[0], r[1]); err != nil {
			return "", err
		}
	}
	runs := 0
	for _, r := range []struct {
		schedule        int64
		status, errText string
		daysAgo, rows   int
		recipients      int
		days            int
	}{
		{weekly, "sent", "", 13, 3, 2, 7}, {weekly, "sent", "", 6, 3, 2, 7},
		{daily, "failed", "mail_not_configured", 3, 0, 0, 1}, {daily, "sent", "", 2, 4, 1, 1}, {daily, "sent", "", 1, 4, 1, 1},
	} {
		started := day0.AddDate(0, 0, -r.daysAgo).Add(7 * time.Hour)
		if _, err := tx.Exec(ctx, `INSERT INTO report_runs (schedule_id, kind, status, period_from, period_to, row_count, recipient_count, error,
			started_at, finished_at) VALUES (?, 'schedule', ?, ?, ?, ?, ?, ?, ?, ?)`, r.schedule, r.status,
			store.TimeValue(day0.AddDate(0, 0, -r.daysAgo-r.days)), store.TimeValue(day0.AddDate(0, 0, -r.daysAgo)), r.rows, r.recipients, r.errText,
			store.TimeValue(started), store.TimeValue(started.Add(2*time.Second))); err != nil {
			return "", err
		}
		runs++
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.reports_seeded", TargetType: "report_schedule",
		Details: map[string]any{"calls": len(recs), "agent_states": states, "schedules": 2, "runs": runs}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d calls through the support queue, ring group 600 and menu 800, %d agent states, server events, 2 scheduled reports with %d runs",
		len(recs), states, runs), nil
}
