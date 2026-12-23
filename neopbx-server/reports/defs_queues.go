package reports

import (
	"strconv"
	"strings"
)

// A queue visit is one call's stay in one queue, read from the journal's
// segments queue and queue_offer of that queue (docs/queues.md): when the
// caller came, how long they waited (the stretches add up, the agents'
// ringing included), whether an agent answered and who, and how the stay
// ended otherwise (abandoned, timeout, full, no agents, callback booked).

// queueVisits is the WITH clause of v (visits), va (visits with the
// call's talk time, the caller and the agent who answered) and cb (the
// callback calls the queues placed in the period).
func (q *query) queueVisits() string {
	where := q.segmentPeriod("s.started_at") + ` AND s.target_kind = 'queue' AND s.kind IN ('queue', 'queue_offer') AND s.ended_at IS NOT NULL`
	cbWhere := q.segmentIn() + ` AND s.target_kind = 'queue' AND s.kind = 'queue_callback' AND ` + notCalls
	if q.p.Queue != 0 {
		where += " AND s.target_id = " + idText(q.p.Queue)
		cbWhere += " AND s.target_id = " + idText(q.p.Queue)
	}
	return `WITH v AS (SELECT s.call_id AS call_id, s.target_id AS queue_id, MIN(s.started_at) AS entered_at, MAX(s.ended_at) AS left_at,
		` + q.sum("s.duration_ms") + ` AS wait_ms,
		MAX(CASE WHEN s.kind = 'queue_offer' AND s.result = 'answered' THEN s.position ELSE -1 END) AS answered_pos,
		MAX(CASE WHEN s.result = 'abandoned' THEN 1 ELSE 0 END) AS abandoned,
		MAX(CASE WHEN s.result = 'timeout' THEN 1 ELSE 0 END) AS timed_out,
		MAX(CASE WHEN s.result = 'full' THEN 1 ELSE 0 END) AS turned_away,
		MAX(CASE WHEN s.result = 'no_agents' THEN 1 ELSE 0 END) AS no_agents,
		MAX(CASE WHEN s.result = 'callback' THEN 1 ELSE 0 END) AS callback
		FROM call_segments s WHERE ` + where + ` GROUP BY s.call_id, s.target_id),
	va AS (SELECT v.call_id, v.queue_id, v.entered_at, v.left_at, v.wait_ms, v.answered_pos, v.abandoned, v.timed_out, v.turned_away,
		v.no_agents, v.callback, CASE WHEN v.answered_pos >= 0 THEN 1 ELSE 0 END AS answered,
		CASE WHEN v.answered_pos >= 0 THEN c.talk_ms ELSE 0 END AS talk_ms, c.from_number AS from_number, c.from_name AS from_name,
		CASE WHEN v.answered_pos >= 0 THEN COALESCE(NULLIF(t.extension_id, ''), c.answered_extension_id) ELSE '' END AS agent
		FROM v JOIN calls c ON c.id = v.call_id AND ` + notCalls + ` AND NOT ` + condFaxMachine + `
		LEFT JOIN call_segments t ON t.call_id = v.call_id AND t.position = v.answered_pos + 1
		WHERE v.entered_at < ` + q.to() + `),
	cb AS (SELECT s.target_id AS queue_id, c.id AS call_id, c.started_at AS placed_at, s.extension_id AS agent, ` + calledNumber("c") + ` AS number,
		CASE WHEN c.from_device_id <> '' THEN 1 ELSE 0 END AS taken, CASE WHEN c.answered_at IS NOT NULL THEN 1 ELSE 0 END AS reached
		FROM call_segments s JOIN calls c ON c.id = s.call_id
		WHERE ` + cbWhere + `)`
}

// A queue's chats (#523) stand beside its calls in a report of their own,
// never mixed into the call numbers. A chat waits for a queue while its
// conversation does (waiting, no assignee, the queue as destination). The
// line that ends the wait writes the queue and the wait in milliseconds
// into its internal vars _queue_id and _waited_ms (chat/queuestats.go): a
// take ("taken"), a close (by a person, the idle close, a web chat's end)
// and a hand on to a person or a destination. Each such line is one chat
// wait: taken when its code is "taken", not taken otherwise. A wait counts
// in the period in which it began, the line's time less the wait; a chat
// that still waits is left out, like a call still up.

// chatWaits is a derived table of the chat waits that began in the
// period (in an hourly report those that ended in it), one row each: queue_id, wait_ms and taken (1 or 0).
func (q *query) chatWaits() string {
	guard := `m.system_vars LIKE '%"_queue_id"%'`
	from, to := strconv.FormatInt(q.p.From().UnixMilli(), 10), strconv.FormatInt(q.p.To().UnixMilli(), 10)
	began := "x.ended_ms - x.wait_ms"
	if q.p.byEnd() {
		began = "x.ended_ms"
	}
	return `(SELECT x.queue_id AS queue_id, x.wait_ms AS wait_ms, x.taken AS taken FROM (SELECT
			CASE WHEN ` + guard + ` THEN ` + q.json("m.system_vars", "_queue_id") + ` END AS queue_id,
			CAST(CASE WHEN ` + guard + ` THEN ` + q.json("m.system_vars", "_waited_ms") + ` END AS BIGINT) AS wait_ms,
			CASE WHEN m.system_code = 'taken' THEN 1 ELSE 0 END AS taken, ` + q.epochMS("m.created_at") + ` AS ended_ms
			FROM chat_messages m WHERE m.author_kind = 'system' AND m.created_at >= ` + q.from() + ` AND ` + guard + `) x
		WHERE x.queue_id IS NOT NULL AND x.wait_ms IS NOT NULL AND ` + began + ` >= ` + from + `
		AND ` + began + ` < ` + to + `)`
}

// queueWhere scopes by the department of the queue in alias qu.
func (q *query) queueWhere(qu string) string {
	w := []string{q.inScope(qu + ".department_id")}
	if q.p.Department != 0 {
		w = append(w, qu+".department_id = "+id(q.p.Department))
	}
	if q.p.Queue != 0 {
		w = append(w, qu+".id = "+id(q.p.Queue))
	}
	return strings.Join(w, " AND ")
}

// sla is the SLA time of the queue in alias qu in seconds: the report's
// parameter, else the queue's own, else 20 seconds.
func (q *query) sla(qu string) string {
	if q.p.SLASeconds > 0 {
		return strconv.Itoa(q.p.SLASeconds)
	}
	return "(CASE WHEN " + qu + ".sla_seconds > 0 THEN " + qu + ".sla_seconds ELSE " + strconv.Itoa(DefaultSLASeconds) + " END)"
}

// DefaultSLASeconds is the SLA time of a queue that sets none.
const DefaultSLASeconds = 20

// queueKeys are the key columns of a report per queue.
func queueKeys() []Column {
	return []Column{keyCol("queue_id", TypeText), keyCol("queue", TypeText), keyCol("name", TypeText)}
}

// perQueue reads one row per queue the reader reaches: the aggregates
// selects (over va, with the queue joined as qu) and, with callbacks, the
// numbers of the callback calls.
func (q *query) perQueue(aggregates string, callbacks bool) ([]Row, error) {
	cbJoin, cbCols := "", ""
	if callbacks {
		cbJoin = ` LEFT JOIN (SELECT queue_id, ` + q.sum("taken") + ` AS callbacks_placed,
			` + q.sum("CASE WHEN taken = 1 AND reached = 1 THEN 1 ELSE 0 END") + ` AS callbacks_answered,
			` + q.sum("CASE WHEN taken = 1 AND reached = 0 THEN 1 ELSE 0 END") + ` AS callbacks_failed,
			` + q.sum("CASE WHEN taken = 0 THEN 1 ELSE 0 END") + ` AS callbacks_not_taken
			FROM cb GROUP BY queue_id) b ON b.queue_id = ` + q.text("qu.id")
		cbCols = `, COALESCE(b.callbacks_placed, 0) AS callbacks_placed, COALESCE(b.callbacks_answered, 0) AS callbacks_answered,
			COALESCE(b.callbacks_failed, 0) AS callbacks_failed, COALESCE(b.callbacks_not_taken, 0) AS callbacks_not_taken`
	}
	return q.readRows(q.queueVisits() + `
		SELECT ` + q.text("qu.id") + ` AS queue_id, qu.number AS queue, qu.name AS name, a.* ` + cbCols + `
		FROM queues qu LEFT JOIN (SELECT va.queue_id AS visit_queue, ` + aggregates + `
			FROM va JOIN queues qu ON ` + q.text("qu.id") + ` = va.queue_id GROUP BY va.queue_id) a ON a.visit_queue = ` + q.text("qu.id") +
		cbJoin + ` WHERE ` + q.queueWhere("qu"))
}

// zeroNulls sets the numbers of queues without a visit to 0.
func zeroNulls(def *Definition, rows []Row) []Row {
	for _, r := range rows {
		for _, c := range def.Columns {
			if (c.Agg == AggSum || c.Agg == AggMax) && r[c.Key] == nil {
				r[c.Key] = int64(0)
			}
		}
	}
	return rows
}

// visitOutcome is the word of how a visit ended.
const visitOutcome = `CASE WHEN va.answered = 1 THEN 'answered' WHEN va.abandoned = 1 THEN 'abandoned' WHEN va.timed_out = 1 THEN 'timeout'
	WHEN va.turned_away = 1 THEN 'full' WHEN va.no_agents = 1 THEN 'no_agents' WHEN va.callback = 1 THEN 'callback' ELSE 'other' END`

func init() {
	var perf, details, team, byWait, slaDef, callbacks *Definition
	perf = &Definition{
		ID: "queue_performance", Group: "queues",
		Params: []Param{ParamDepartment, ParamQueue},
		Columns: cols(queueKeys(), []Column{
			sumCol("received", TypeCount), sumCol("handled", TypeCount),
			derivedCol("not_handled", TypeCount, func(r Row) any { return int64(num(r, "received") - num(r, "handled")) }),
			derivedCol("handled_percent", TypePercent, derivePercent("handled", "received")),
			sumCol("abandoned", TypeCount), sumCol("timed_out", TypeCount), sumCol("turned_away", TypeCount),
			sumCol("no_agents", TypeCount), sumCol("callbacks_booked", TypeCount),
		}),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.perQueue(`COUNT(*) AS received, `+q.sum("va.answered")+` AS handled,
				`+q.sum("CASE WHEN va.answered = 0 THEN va.abandoned ELSE 0 END")+` AS abandoned,
				`+q.sum("va.timed_out")+` AS timed_out, `+q.sum("va.turned_away")+` AS turned_away,
				`+q.sum("va.no_agents")+` AS no_agents, `+q.sum("va.callback")+` AS callbacks_booked`, false)
			return zeroNulls(perf, rows), len(rows), err
		},
		sort: byInternalNumber("queue"),
	}
	register(perf)

	details = &Definition{
		ID: "queue_details", Group: "queues",
		Params: []Param{ParamDepartment, ParamQueue},
		Columns: cols(queueKeys(), []Column{
			sumCol("calls", TypeCount), sumCol("answered", TypeCount), sumCol("abandoned", TypeCount),
			derivedCol("serviced_percent", TypePercent, derivePercent("answered", "calls")),
			hiddenSum("answered_wait_ms"),
			derivedCol("wait_ms_avg", TypeDurationMS, deriveAvg("answered_wait_ms", "answered")),
			maxCol("wait_ms_max", TypeDurationMS),
			sumCol("talk_ms", TypeDurationMS),
			derivedCol("talk_ms_avg", TypeDurationMS, deriveAvg("talk_ms", "answered")),
			sumCol("callbacks_booked", TypeCount), sumCol("callbacks_answered", TypeCount), sumCol("callbacks_failed", TypeCount),
		}),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.perQueue(`COUNT(*) AS calls, `+q.sum("va.answered")+` AS answered,
				`+q.sum("CASE WHEN va.answered = 0 THEN va.abandoned ELSE 0 END")+` AS abandoned,
				`+q.sum("CASE WHEN va.answered = 1 THEN va.wait_ms ELSE 0 END")+` AS answered_wait_ms,
				`+q.max("va.wait_ms")+` AS wait_ms_max, `+q.sum("va.talk_ms")+` AS talk_ms, `+q.sum("va.callback")+` AS callbacks_booked`, true)
			return zeroNulls(details, rows), len(rows), err
		},
		sort: byInternalNumber("queue"),
	}
	register(details)

	team = &Definition{
		ID: "queue_team", Group: "queues",
		Params: []Param{ParamDepartment, ParamQueue},
		Columns: cols(queueKeys(), []Column{
			keyCol("agents", TypeCount), keyCol("logged_in", TypeCount), keyCol("agents_answering", TypeCount),
			sumCol("answered", TypeCount),
			derivedCol("answered_per_agent", TypeCount, deriveAvg("answered", "agents_answering")),
			sumCol("talk_ms", TypeDurationMS),
			derivedCol("talk_ms_avg", TypeDurationMS, deriveAvg("talk_ms", "answered")),
		}),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(q.queueVisits() + `
				SELECT ` + q.text("qu.id") + ` AS queue_id, qu.number AS queue, qu.name AS name,
					(SELECT COUNT(*) FROM queue_agents qa WHERE qa.queue_id = qu.id) AS agents,
					(SELECT COUNT(*) FROM queue_agents qa WHERE qa.queue_id = qu.id AND qa.logged_in = 1) AS logged_in,
					COALESCE(a.agents_answering, 0) AS agents_answering, COALESCE(a.answered, 0) AS answered, COALESCE(a.talk_ms, 0) AS talk_ms
				FROM queues qu LEFT JOIN (SELECT queue_id, COUNT(DISTINCT CASE WHEN answered = 1 AND agent <> '' THEN agent END) AS agents_answering,
					` + q.sum("answered") + ` AS answered, ` + q.sum("talk_ms") + ` AS talk_ms FROM va GROUP BY queue_id) a ON a.queue_id = ` + q.text("qu.id") + `
				WHERE ` + q.queueWhere("qu"))
			return rows, len(rows), err
		},
		sort: byInternalNumber("queue"),
	}
	register(team)

	buckets := []struct {
		key    string
		lo, hi int
	}{{"wait_0_10", 0, 10}, {"wait_10_20", 10, 20}, {"wait_20_30", 20, 30}, {"wait_30_60", 30, 60},
		{"wait_60_120", 60, 120}, {"wait_120_300", 120, 300}, {"wait_300_plus", 300, 0}}
	waitCols := []Column{sumCol("answered", TypeCount)}
	var waitSQL []string
	for _, b := range buckets {
		waitCols = append(waitCols, sumCol(b.key, TypeCount))
		cond := "va.answered = 1 AND va.wait_ms >= " + strconv.Itoa(b.lo*1000)
		if b.hi > 0 {
			cond += " AND va.wait_ms < " + strconv.Itoa(b.hi*1000)
		}
		waitSQL = append(waitSQL, "SUM(CASE WHEN "+cond+" THEN 1 ELSE 0 END) AS "+b.key)
	}
	byWait = &Definition{
		ID: "queue_answered_by_wait", Group: "queues",
		Params:  []Param{ParamDepartment, ParamQueue},
		Columns: cols(queueKeys(), waitCols),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.perQueue(q.sum("va.answered")+` AS answered, `+strings.Join(waitSQL, ", "), false)
			return zeroNulls(byWait, rows), len(rows), err
		},
		sort: byInternalNumber("queue"),
	}
	register(byWait)

	slaDef = &Definition{
		ID: "queue_sla", Group: "queues",
		Params: []Param{ParamDepartment, ParamQueue, ParamSLASeconds, ParamShortAbandon},
		Columns: cols(queueKeys(), []Column{
			keyCol("sla_seconds", TypeSeconds),
			sumCol("calls", TypeCount), sumCol("short_abandoned", TypeCount),
			derivedCol("counted", TypeCount, func(r Row) any { return int64(num(r, "calls") - num(r, "short_abandoned")) }),
			sumCol("answered_in_sla", TypeCount), sumCol("answered_after_sla", TypeCount),
			derivedCol("unanswered", TypeCount, func(r Row) any {
				return int64(num(r, "calls") - num(r, "short_abandoned") - num(r, "answered_in_sla") - num(r, "answered_after_sla"))
			}),
			derivedCol("missed_sla", TypeCount, func(r Row) any {
				return int64(num(r, "calls") - num(r, "short_abandoned") - num(r, "answered_in_sla"))
			}),
			derivedCol("sla_percent", TypePercent, func(r Row) any {
				return percent(num(r, "answered_in_sla"), num(r, "calls")-num(r, "short_abandoned"))
			}),
		}),
		rows: func(q *query) ([]Row, int, error) {
			slaMS := q.sla("qu") + " * 1000"
			short := strconv.Itoa(q.p.ShortAbandon * 1000)
			rows, err := q.perQueue(`MAX(`+q.sla("qu")+`) AS sla_seconds, COUNT(*) AS calls,
				`+q.sum("CASE WHEN va.answered = 0 AND va.abandoned = 1 AND va.wait_ms < "+short+" THEN 1 ELSE 0 END")+` AS short_abandoned,
				`+q.sum("CASE WHEN va.answered = 1 AND va.wait_ms < "+slaMS+" THEN 1 ELSE 0 END")+` AS answered_in_sla,
				`+q.sum("CASE WHEN va.answered = 1 AND va.wait_ms >= "+slaMS+" THEN 1 ELSE 0 END")+` AS answered_after_sla`, false)
			for _, r := range rows {
				if r["sla_seconds"] == nil {
					r["sla_seconds"] = nil
				}
			}
			return zeroNulls(slaDef, rows), len(rows), err
		},
		fill: func(q *query, rows []Row) []Row {
			// A queue without calls still says its SLA time.
			missing := false
			for _, r := range rows {
				if r["sla_seconds"] == nil {
					missing = true
				}
			}
			if !missing {
				return rows
			}
			times, err := q.readRows(`SELECT ` + q.text("qu.id") + ` AS queue_id, ` + q.sla("qu") + ` AS sla_seconds FROM queues qu`)
			if err != nil {
				return rows
			}
			byID := map[string]any{}
			for _, t := range times {
				byID[str(t, "queue_id")] = asInt(t["sla_seconds"])
			}
			for _, r := range rows {
				if r["sla_seconds"] == nil {
					r["sla_seconds"] = byID[str(r, "queue_id")]
				}
			}
			return rows
		},
		sort: byInternalNumber("queue"),
	}
	register(slaDef)

	register(&Definition{
		ID: "queue_sla_breaches", Group: "queues", List: true,
		Params: []Param{ParamDepartment, ParamQueue, ParamSLASeconds},
		Columns: []Column{
			keyCol("call_id", TypeText), keyCol("entered_at", TypeTime), keyCol("queue", TypeText), keyCol("name", TypeText),
			keyCol("from_number", TypeNumber), keyCol("from_name", TypeText), maxCol("wait_ms", TypeDurationMS),
			keyCol("sla_seconds", TypeSeconds), keyCol("outcome", TypeWord), keyCol("agent", TypeText),
		},
		rows: func(q *query) ([]Row, int, error) {
			from := ` FROM va JOIN queues qu ON ` + q.text("qu.id") + ` = va.queue_id LEFT JOIN extensions e ON ` + q.text("e.id") + ` = va.agent
				WHERE ` + q.queueWhere("qu") + ` AND va.wait_ms >= ` + q.sla("qu") + ` * 1000`
			return q.listPage(q.queueVisits(), `va.call_id AS call_id, va.entered_at AS entered_at, qu.number AS queue,
				qu.name AS name, va.from_number AS from_number, va.from_name AS from_name, va.wait_ms AS wait_ms,
				`+q.sla("qu")+` AS sla_seconds, `+visitOutcome+` AS outcome, COALESCE(e.number, '') AS agent`, from,
				`va.entered_at DESC, va.call_id`, "wait_ms=va.wait_ms")
		},
	})

	register(&Definition{
		ID: "queue_abandoned", Group: "queues", List: true,
		Params: []Param{ParamDepartment, ParamQueue},
		Columns: []Column{
			keyCol("call_id", TypeText), keyCol("entered_at", TypeTime), keyCol("queue", TypeText), keyCol("name", TypeText),
			keyCol("from_number", TypeNumber), keyCol("from_name", TypeText), maxCol("wait_ms", TypeDurationMS),
			keyCol("agents_polled", TypeCount),
		},
		rows: func(q *query) ([]Row, int, error) {
			from := ` FROM va JOIN queues qu ON ` + q.text("qu.id") + ` = va.queue_id WHERE ` + q.queueWhere("qu") +
				` AND va.answered = 0 AND va.abandoned = 1`
			return q.listPage(q.queueVisits(), `va.call_id AS call_id, va.entered_at AS entered_at, qu.number AS queue,
				qu.name AS name, va.from_number AS from_number, va.from_name AS from_name, va.wait_ms AS wait_ms,
				(SELECT COUNT(DISTINCT l.extension_id) FROM call_legs l WHERE l.call_id = va.call_id AND l.role = 'callee'
					AND l.extension_id <> '' AND l.started_at >= va.entered_at AND l.started_at <= va.left_at) AS agents_polled`, from,
				`va.entered_at DESC, va.call_id`, "wait_ms=va.wait_ms")
		},
	})

	callbacks = &Definition{
		ID: "queue_callbacks", Group: "queues",
		Params: []Param{ParamDepartment, ParamQueue},
		Columns: cols(queueKeys(), []Column{
			sumCol("callbacks_booked", TypeCount), sumCol("callbacks_placed", TypeCount), sumCol("callbacks_answered", TypeCount),
			sumCol("callbacks_failed", TypeCount), sumCol("callbacks_not_taken", TypeCount),
		}),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.perQueue(q.sum("va.callback")+` AS callbacks_booked`, true)
			return zeroNulls(callbacks, rows), len(rows), err
		},
		sort: byInternalNumber("queue"),
	}
	register(callbacks)

	register(&Definition{
		ID: "queue_callbacks_failed", Group: "queues", List: true,
		Params: []Param{ParamDepartment, ParamQueue, ParamExtension},
		Columns: []Column{
			keyCol("call_id", TypeText), keyCol("placed_at", TypeTime), keyCol("queue", TypeText), keyCol("name", TypeText),
			keyCol("agent", TypeText), keyCol("agent_name", TypeText), keyCol("number", TypeNumber),
		},
		rows: func(q *query) ([]Row, int, error) {
			from := ` FROM cb JOIN queues qu ON ` + q.text("qu.id") + ` = cb.queue_id LEFT JOIN extensions e ON ` + q.text("e.id") + ` = cb.agent
				WHERE ` + q.queueWhere("qu") + ` AND cb.taken = 1 AND cb.reached = 0`
			if q.p.Extension != 0 {
				from += " AND cb.agent = " + idText(q.p.Extension)
			}
			return q.listPage(q.queueVisits(), `cb.call_id AS call_id, cb.placed_at AS placed_at, qu.number AS queue,
				qu.name AS name, COALESCE(e.number, '') AS agent, COALESCE(e.name, '') AS agent_name, cb.number AS number`, from,
				`cb.placed_at DESC, cb.call_id`)
		},
	})

	// The SLA time is the report's, else the queue's, else 20 seconds, as
	// for the calls; a chat is taken within it when its wait is at most the
	// SLA time, as on the live board. The share is of the chats taken: one
	// that was not taken is not in it, as on the live board.
	var chats *Definition
	chats = &Definition{
		ID: "queue_chats", Group: "queues",
		Params: []Param{ParamDepartment, ParamQueue, ParamSLASeconds},
		Columns: cols(queueKeys(), []Column{
			keyCol("sla_seconds", TypeSeconds),
			sumCol("chats", TypeCount), sumCol("chats_taken", TypeCount), sumCol("chats_not_taken", TypeCount),
			sumCol("chats_taken_in_sla", TypeCount),
			derivedCol("sla_percent", TypePercent, derivePercent("chats_taken_in_sla", "chats_taken")),
			hiddenSum("taken_wait_ms"),
			derivedCol("wait_ms_avg", TypeDurationMS, deriveAvg("taken_wait_ms", "chats_taken")),
			maxCol("wait_ms_max", TypeDurationMS),
		}),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(`SELECT ` + q.text("qu.id") + ` AS queue_id, qu.number AS queue, qu.name AS name,
					` + q.sla("qu") + ` AS sla_seconds, ch.chats AS chats, ch.chats_taken AS chats_taken,
					ch.chats_not_taken AS chats_not_taken, ch.chats_taken_in_sla AS chats_taken_in_sla,
					ch.taken_wait_ms AS taken_wait_ms, ch.wait_ms_max AS wait_ms_max
				FROM queues qu LEFT JOIN (SELECT w.queue_id AS queue_id, COUNT(*) AS chats, ` + q.sum("w.taken") + ` AS chats_taken,
					` + q.sum("1 - w.taken") + ` AS chats_not_taken,
					` + q.count("w.taken = 1 AND w.wait_ms <= "+q.sla("cq")+" * 1000") + ` AS chats_taken_in_sla,
					` + q.sum("CASE WHEN w.taken = 1 THEN w.wait_ms ELSE 0 END") + ` AS taken_wait_ms, ` + q.max("w.wait_ms") + ` AS wait_ms_max
					FROM ` + q.chatWaits() + ` w JOIN queues cq ON ` + q.text("cq.id") + ` = w.queue_id GROUP BY w.queue_id) ch
					ON ch.queue_id = ` + q.text("qu.id") + `
				WHERE ` + q.queueWhere("qu"))
			return zeroNulls(chats, rows), len(rows), err
		},
		sort: byInternalNumber("queue"),
	}
	register(chats)
}
