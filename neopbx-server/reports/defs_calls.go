package reports

import (
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Column helpers.
func keyCol(k string, t ColumnType) Column { return Column{Key: k, Type: t} }
func sumCol(k string, t ColumnType) Column { return Column{Key: k, Type: t, Agg: AggSum} }
func maxCol(k string, t ColumnType) Column { return Column{Key: k, Type: t, Agg: AggMax} }
func hiddenSum(k string) Column            { return Column{Key: k, Type: TypeCount, Agg: AggSum, Hidden: true} }
func derivedCol(k string, t ColumnType, fn func(Row) any) Column {
	return Column{Key: k, Type: t, Agg: AggDerived, Derive: fn}
}

// The classes of a call (docs/reports.md): a fax (a call that became a
// fax: received, detected, taken as a fax, sent from a fax box), and for
// every other call by its outcome: answered, missed (nobody answered,
// busy, not reachable), abandoned (the caller hung up first) and failed
// (refused, no route, any other failure). A fax call counts as a fax only,
// never as an answered or missed call. A call that fax detection took
// from ringing phones and that brought no page (missed as a fax, #1488)
// is no fax call: it is a missed call whatever its outcome, and the time
// the fax machine was on it is no talk time.
const (
	condFax = calling.FaxCallCond
	// condFaxMachine: a fax machine was on the call, also when it brought
	// no page; queues and ring groups count no such caller (queues/wait.go).
	condFaxMachine  = "EXISTS (SELECT 1 FROM call_segments fm WHERE fm.call_id = c.id AND fm.kind = 'fax')"
	condVoice       = "NOT " + condFax
	condMissedAsFax = calling.MissedAsFaxCond
	condTalk        = condVoice + " AND NOT " + condMissedAsFax
	condAnswered    = "c.outcome = 'answered' AND " + condTalk
	condAbandoned   = "c.outcome = 'cancelled' AND " + condTalk
	condMissed      = "(c.outcome IN ('no_answer', 'busy', 'unavailable') OR " + condMissedAsFax + ") AND " + condVoice
	condFailed      = "c.outcome NOT IN ('answered', 'cancelled', 'no_answer', 'busy', 'unavailable') AND " + condTalk
)

// The classes of a call on a line (the trunk reports): what the line
// carried and costs, a fax call like any other.
const (
	lineAnswered   = "c.outcome = 'answered'"
	lineUnanswered = "c.outcome IN ('no_answer', 'busy', 'unavailable', 'cancelled')"
	lineFailed     = "c.outcome NOT IN ('answered', 'cancelled', 'no_answer', 'busy', 'unavailable')"
)

// notCalls leaves out calls still up (no outcome yet) and journal entries
// that are no calls: dial codes and pickup codes that found nothing.
const notCalls = "c.outcome NOT IN ('', 'feature', 'nothing_to_pick_up', 'pickup_refused')"

// callsWith starts a query over the calls where picks, as the table c with
// what callMeasures and directionCounts read and the columns extra. Whether
// a call is a fax takes a look into its segments, which the measures ask
// two dozen times: it is worked out once a call here, and MATERIALIZED
// keeps the database from putting it back into every measure.
func callsWith(extra, where string) string {
	return `WITH c AS MATERIALIZED (SELECT ` + extra + `, c.outcome, c.ring_ms, c.talk_ms,
		CASE WHEN ` + condFax + ` THEN 1 ELSE 0 END AS fax, CASE WHEN ` + condMissedAsFax + ` THEN 1 ELSE 0 END AS missed_as_fax
		FROM calls c WHERE ` + where + `) `
}

// flags reads the classes of a call from the columns of callsWith.
var flags = strings.NewReplacer(condFax, "c.fax = 1", condMissedAsFax, "c.missed_as_fax = 1")

// callWhere is the condition every call report starts from: calls that
// started in the period and ended (in an hourly report those that ended in
// it), no dial codes, in the reader's
// departments, with the filters the report takes. dept names the column
// the department filter and the scope apply to: "" for the call's, "-"
// for none (the report scopes by another table).
func (q *query) callWhere(dept string) string {
	if dept == "" {
		dept = "c.department_id"
	}
	w := []string{q.callsIn("c"), notCalls}
	if dept != "-" {
		w = append(w, q.inScope(dept))
		if q.p.Department != 0 {
			w = append(w, dept+" = "+id(q.p.Department))
		}
	}
	if q.p.Direction != "" {
		w = append(w, "c.direction = "+word(q.p.Direction))
	}
	if q.p.Trunk != 0 {
		w = append(w, "c.trunk_id = "+idText(q.p.Trunk))
	}
	if q.p.InboundRule != 0 {
		w = append(w, "c.inbound_rule_id = "+idText(q.p.InboundRule))
	}
	if q.p.Extension != 0 && dept != "-" {
		e := idText(q.p.Extension)
		w = append(w, "(c.from_extension_id = "+e+" OR c.to_extension_id = "+e+" OR c.answered_extension_id = "+e+")")
	}
	if q.p.Tag != "" {
		w = append(w, "EXISTS (SELECT 1 FROM call_segments tg WHERE tg.call_id = c.id AND tg.kind = 'tag' AND "+store.LowerFor("tg.detail", q.p.Tag)+" = "+store.LowerFor(q.free(q.p.Tag), q.p.Tag)+")")
	}
	switch q.p.Outcome {
	case "answered":
		w = append(w, condAnswered)
	case "missed":
		w = append(w, condMissed)
	case "abandoned":
		w = append(w, condAbandoned)
	case "failed":
		w = append(w, condFailed)
	}
	return strings.Join(w, " AND ")
}

// callMeasures are the numbers of a group of calls (callsWith).
func (q *query) callMeasures() string {
	return flags.Replace(strings.Join([]string{
		q.count(condVoice) + " AS calls",
		q.count(condFax) + " AS faxes",
		q.count(condAnswered) + " AS answered",
		q.count(condMissed) + " AS missed",
		q.count(condAbandoned) + " AS abandoned",
		q.count(condFailed) + " AS failed",
		q.sum("CASE WHEN "+condAnswered+" THEN c.ring_ms ELSE 0 END") + " AS ring_ms_sum",
		q.max("CASE WHEN "+condAnswered+" THEN c.ring_ms ELSE 0 END") + " AS ring_ms_max",
		q.sum("CASE WHEN "+condTalk+" THEN c.talk_ms ELSE 0 END") + " AS talk_ms",
		q.max("CASE WHEN "+condTalk+" THEN c.talk_ms ELSE 0 END") + " AS talk_ms_max",
	}, ", "))
}

// directionCounts count a group's calls by direction (callsWith).
func (q *query) directionCounts() string {
	return flags.Replace(strings.Join([]string{
		q.count("c.direction = 'inbound' AND "+condVoice) + " AS inbound",
		q.count("c.direction = 'outbound' AND "+condVoice) + " AS outbound",
		q.count("c.direction = 'internal' AND "+condVoice) + " AS internal",
		q.count("c.direction = 'emergency' AND "+condVoice) + " AS emergency",
	}, ", "))
}

// callColumns are the columns of callMeasures.
func callColumns() []Column {
	return []Column{
		sumCol("calls", TypeCount), sumCol("answered", TypeCount), sumCol("missed", TypeCount),
		sumCol("abandoned", TypeCount), sumCol("failed", TypeCount), sumCol("faxes", TypeCount),
		derivedCol("answered_percent", TypePercent, derivePercent("answered", "calls")),
		hiddenSum("ring_ms_sum"),
		derivedCol("ring_ms_avg", TypeDurationMS, deriveAvg("ring_ms_sum", "answered")),
		sumCol("talk_ms", TypeDurationMS),
		derivedCol("talk_ms_avg", TypeDurationMS, deriveAvg("talk_ms", "answered")),
		maxCol("talk_ms_max", TypeDurationMS),
	}
}

func directionColumns() []Column {
	return []Column{sumCol("inbound", TypeCount), sumCol("outbound", TypeCount), sumCol("internal", TypeCount), sumCol("emergency", TypeCount)}
}

func cols(groups ...[]Column) []Column {
	var out []Column
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

// byText orders rows by text columns.
func byText(keys ...string) func(a, b Row) bool {
	return func(a, b Row) bool {
		for _, k := range keys {
			if x, y := str(a, k), str(b, k); x != y {
				return x < y
			}
		}
		return false
	}
}

// byNumber orders rows by a number column.
func byNumber(k string) func(a, b Row) bool {
	return func(a, b Row) bool { return num(a, k) < num(b, k) }
}

// byInternalNumber orders rows by internal numbers in text columns.
func byInternalNumber(keys ...string) func(a, b Row) bool {
	return func(a, b Row) bool {
		for _, k := range keys {
			if x, y := str(a, k), str(b, k); x != y {
				return numberLess(x, y)
			}
		}
		return false
	}
}

// directionOrder is the order directions are shown in.
var directionOrder = map[string]int{"internal": 0, "inbound": 1, "outbound": 2, "emergency": 3}

func byDirection(a, b Row) bool {
	return directionOrder[str(a, "direction")] < directionOrder[str(b, "direction")]
}

func fillDirections(def **Definition) func(q *query, rows []Row) []Row {
	return func(q *query, rows []Row) []Row {
		have := map[string]bool{}
		for _, r := range rows {
			have[str(r, "direction")] = true
		}
		for _, d := range Directions {
			if !have[d] && (q.p.Direction == "" || q.p.Direction == d) {
				rows = append(rows, zeroRow(*def, Row{"direction": d}))
			}
		}
		return rows
	}
}

// byLocalTime reads the measures of the calls by quarter hour and folds
// them by what label makes of the reader's local time (an hour, a weekday,
// a period).
func (q *query) byLocalTime(def *Definition, label func(time.Time) Row) ([]Row, error) {
	rows, err := q.readRows(callsWith(q.quarter(q.callTime())+` AS quarter, c.direction`, q.callWhere("")) +
		`SELECT quarter, ` + q.directionCounts() + `, ` + q.callMeasures() + ` FROM c GROUP BY quarter`)
	if err != nil {
		return nil, err
	}
	return q.relabel(def, rows, label), nil
}

func init() {
	var byDir, ringTalk *Definition
	byDir = &Definition{
		ID: "calls_by_direction", Group: "calls",
		Params:  []Param{ParamDepartment, ParamExtension, ParamTrunk, ParamTag},
		Columns: cols([]Column{keyCol("direction", TypeWord)}, callColumns()),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(callsWith(`c.direction`, q.callWhere("")) +
				`SELECT c.direction AS direction, ` + q.callMeasures() + ` FROM c GROUP BY c.direction`)
			return rows, len(rows), err
		},
		sort: byDirection,
	}
	byDir.fill = fillDirections(&byDir)
	register(byDir)

	register(&Definition{
		ID: "calls_by_department", Group: "calls",
		Params:  []Param{ParamDepartment, ParamDirection, ParamTrunk, ParamTag},
		Columns: cols([]Column{keyCol("department_id", TypeText), keyCol("department", TypeText)}, directionColumns(), callColumns()),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(callsWith(`c.department_id, c.direction`, q.callWhere("")) + `SELECT ` + q.text("c.department_id") + ` AS department_id, COALESCE(MAX(d.name), '') AS department, ` +
				q.directionCounts() + `, ` + q.callMeasures() + ` FROM c LEFT JOIN departments d ON d.id = c.department_id GROUP BY c.department_id`)
			return rows, len(rows), err
		},
		sort: byText("department"),
	})

	register(&Definition{
		ID: "calls_by_extension", Group: "calls",
		Params: []Param{ParamDepartment, ParamExtension, ParamDirection, ParamTag},
		Columns: []Column{
			keyCol("extension_id", TypeText), keyCol("extension", TypeText), keyCol("name", TypeText), keyCol("department", TypeText),
			sumCol("received", TypeCount), sumCol("answered", TypeCount),
			derivedCol("missed", TypeCount, func(r Row) any { return int64(num(r, "received") - num(r, "answered")) }),
			derivedCol("answered_percent", TypePercent, derivePercent("answered", "received")),
			sumCol("made", TypeCount), sumCol("made_answered", TypeCount),
			hiddenSum("ring_ms_sum"),
			derivedCol("ring_ms_avg", TypeDurationMS, deriveAvg("ring_ms_sum", "answered")),
			sumCol("talk_ms", TypeDurationMS),
			derivedCol("talk_ms_avg", TypeDurationMS, func(r Row) any {
				return avg(num(r, "talk_ms"), num(r, "answered")+num(r, "made_answered"))
			}),
		},
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(`WITH p AS (SELECT c.from_extension_id, c.to_extension_id, c.answered_extension_id, c.outcome, c.talk_ms, c.ring_ms
				FROM calls c WHERE ` + q.callWhere("-") + ` AND ` + condVoice + `),
			r AS (
				SELECT from_extension_id AS ext, 1 AS made, CASE WHEN outcome = 'answered' THEN 1 ELSE 0 END AS made_answered,
					0 AS received, 0 AS answered, talk_ms AS talk, 0 AS ring FROM p WHERE from_extension_id <> ''
				UNION ALL
				SELECT answered_extension_id, 0, 0, 1, 1, CASE WHEN from_extension_id = answered_extension_id THEN 0 ELSE talk_ms END, ring_ms
					FROM p WHERE answered_extension_id <> ''
				UNION ALL
				SELECT to_extension_id, 0, 0, 1, 0, 0, 0 FROM p WHERE to_extension_id <> '' AND to_extension_id <> answered_extension_id
			),
			a AS (SELECT ext, ` + q.sum("received") + ` AS received, ` + q.sum("answered") + ` AS answered, ` + q.sum("made") + ` AS made, ` +
				q.sum("made_answered") + ` AS made_answered, ` + q.sum("talk") + ` AS talk_ms, ` + q.sum("ring") + ` AS ring_ms_sum FROM r GROUP BY ext)
			SELECT ` + q.text("e.id") + ` AS extension_id, e.number AS extension, e.name AS name, COALESCE(d.name, '') AS department,
				COALESCE(a.received, 0) AS received, COALESCE(a.answered, 0) AS answered, COALESCE(a.made, 0) AS made,
				COALESCE(a.made_answered, 0) AS made_answered, COALESCE(a.talk_ms, 0) AS talk_ms, COALESCE(a.ring_ms_sum, 0) AS ring_ms_sum
			FROM extensions e LEFT JOIN a ON a.ext = ` + q.text("e.id") + ` LEFT JOIN departments d ON d.id = e.department_id
			WHERE ` + q.extensionWhere("e"))
			return rows, len(rows), err
		},
		sort: byInternalNumber("extension"),
	})

	var byHour, byWeekday, byPeriod *Definition
	byHour = &Definition{
		ID: "calls_by_hour", Group: "calls",
		Params:  []Param{ParamDepartment, ParamExtension, ParamDirection, ParamTrunk, ParamTag},
		Columns: cols([]Column{keyCol("hour", TypeHour)}, directionColumns(), callColumns()),
		sort:    byNumber("hour"),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.byLocalTime(byHour, func(t time.Time) Row { return Row{"hour": int64(t.Hour())} })
			return rows, len(rows), err
		},
		fill: func(q *query, rows []Row) []Row { return fillNumbers(byHour, rows, "hour", 0, 23) },
	}
	register(byHour)

	byWeekday = &Definition{
		ID: "calls_by_weekday", Group: "calls",
		Params:  []Param{ParamDepartment, ParamExtension, ParamDirection, ParamTrunk, ParamTag},
		Columns: cols([]Column{keyCol("weekday", TypeWeekday)}, directionColumns(), callColumns()),
		sort:    byNumber("weekday"),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.byLocalTime(byWeekday, func(t time.Time) Row {
				// Monday is 1 and Sunday 7 (ISO 8601).
				return Row{"weekday": int64(t.Weekday()+6)%7 + 1}
			})
			return rows, len(rows), err
		},
		fill: func(q *query, rows []Row) []Row { return fillNumbers(byWeekday, rows, "weekday", 1, 7) },
	}
	register(byWeekday)

	byPeriod = &Definition{
		ID: "calls_by_period", Group: "calls",
		Params:  []Param{ParamDepartment, ParamExtension, ParamDirection, ParamTrunk, ParamTag},
		GroupBy: []string{"day", "week", "month", "hour"},
		Columns: cols([]Column{keyCol("period", TypePeriod)}, directionColumns(), callColumns()),
		sort:    byText("period"),
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.byLocalTime(byPeriod, func(t time.Time) Row { return Row{"period": periodOf(t, q.p.GroupBy)} })
			return rows, len(rows), err
		},
		fill: func(q *query, rows []Row) []Row { return fillPeriods(byPeriod, q, rows) },
	}
	register(byPeriod)

	ringTalk = &Definition{
		ID: "ring_and_talk_times", Group: "calls",
		Params: []Param{ParamDepartment, ParamExtension, ParamTrunk, ParamTag},
		Columns: []Column{
			keyCol("direction", TypeWord), sumCol("answered", TypeCount),
			hiddenSum("ring_ms_sum"),
			derivedCol("ring_ms_avg", TypeDurationMS, deriveAvg("ring_ms_sum", "answered")),
			maxCol("ring_ms_max", TypeDurationMS),
			sumCol("talk_ms", TypeDurationMS),
			derivedCol("talk_ms_avg", TypeDurationMS, deriveAvg("talk_ms", "answered")),
			maxCol("talk_ms_max", TypeDurationMS),
		},
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(callsWith(`c.direction`, q.callWhere("")) +
				`SELECT c.direction AS direction, ` + q.callMeasures() + ` FROM c GROUP BY c.direction`)
			return rows, len(rows), err
		},
		sort: byDirection,
	}
	ringTalk.fill = fillDirections(&ringTalk)
	register(ringTalk)

	register(&Definition{
		ID: "abandoned_calls", Group: "calls", List: true,
		Params: []Param{ParamDepartment, ParamExtension, ParamDirection, ParamTrunk, ParamTag},
		Columns: []Column{
			keyCol("call_id", TypeText), keyCol("started_at", TypeTime), keyCol("direction", TypeWord),
			keyCol("from_number", TypeNumber), keyCol("from_name", TypeText), keyCol("to_number", TypeNumber),
			keyCol("to_name", TypeText), keyCol("department", TypeText), maxCol("wait_ms", TypeDurationMS),
		},
		rows: func(q *query) ([]Row, int, error) {
			return q.listPage("", `c.id AS call_id, c.started_at AS started_at, c.direction AS direction, c.from_number AS from_number,
				c.from_name AS from_name, `+calledNumber("c")+` AS to_number, c.to_name AS to_name, COALESCE(d.name, '') AS department,
				c.ring_ms AS wait_ms`, ` FROM calls c LEFT JOIN departments d ON d.id = c.department_id WHERE `+q.callWhere("")+" AND "+condAbandoned,
				`c.started_at DESC, c.id`, "wait_ms=c.ring_ms")
		},
	})

	var activity *Definition
	activity = &Definition{
		ID: "user_activity", Group: "calls",
		Params:  []Param{ParamDepartment, ParamExtension, ParamDirection, ParamTag},
		GroupBy: []string{"day", "week", "month"},
		Columns: []Column{
			keyCol("period", TypePeriod), keyCol("extension_id", TypeText), keyCol("extension", TypeText), keyCol("name", TypeText),
			sumCol("received", TypeCount), sumCol("answered", TypeCount),
			derivedCol("unanswered", TypeCount, func(r Row) any { return int64(num(r, "received") - num(r, "answered")) }),
			sumCol("made", TypeCount), sumCol("talk_ms", TypeDurationMS),
		},
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(`WITH p AS (SELECT ` + q.localDay(q.callTime()) + ` AS period, c.from_extension_id, c.to_extension_id,
				c.answered_extension_id, c.talk_ms FROM calls c WHERE ` + q.callWhere("-") + ` AND ` + condVoice + `),
			r AS (
				SELECT period, from_extension_id AS ext, 1 AS made, 0 AS received, 0 AS answered, talk_ms AS talk FROM p WHERE from_extension_id <> ''
				UNION ALL
				SELECT period, answered_extension_id, 0, 1, 1, CASE WHEN from_extension_id = answered_extension_id THEN 0 ELSE talk_ms END
					FROM p WHERE answered_extension_id <> ''
				UNION ALL
				SELECT period, to_extension_id, 0, 1, 0, 0 FROM p WHERE to_extension_id <> '' AND to_extension_id <> answered_extension_id
			),
			a AS (SELECT period, ext, ` + q.sum("received") + ` AS received, ` + q.sum("answered") + ` AS answered, ` +
				q.sum("made") + ` AS made, ` + q.sum("talk") + ` AS talk_ms FROM r GROUP BY period, ext)
			SELECT a.period AS period, ` + q.text("e.id") + ` AS extension_id, e.number AS extension, e.name AS name,
				a.received AS received, a.answered AS answered, a.made AS made, a.talk_ms AS talk_ms
			FROM a JOIN extensions e ON ` + q.text("e.id") + ` = a.ext WHERE ` + q.extensionWhere("e"))
			if err != nil {
				return nil, 0, err
			}
			rows = foldBy(activity, rows, func(r Row) (string, Row) {
				label := periodLabel(str(r, "period"), q.p.GroupBy)
				return label + "\x00" + str(r, "extension_id"), Row{"period": label, "extension_id": r["extension_id"],
					"extension": r["extension"], "name": r["name"]}
			})
			return rows, len(rows), nil
		},
		sort: func(a, b Row) bool {
			if x, y := str(a, "period"), str(b, "period"); x != y {
				return x < y
			}
			return numberLess(str(a, "extension"), str(b, "extension"))
		},
	}
	register(activity)
}

// extensionWhere scopes a report by the department of the extension in
// table alias e, with the department and extension filters.
func (q *query) extensionWhere(e string) string {
	w := []string{q.inScope(e + ".department_id")}
	if q.p.Department != 0 {
		w = append(w, e+".department_id = "+id(q.p.Department))
	}
	if q.p.Extension != 0 {
		w = append(w, e+".id = "+id(q.p.Extension))
	}
	return strings.Join(w, " AND ")
}

// readOne reads a query of one row, nil for none.
func (q *query) readOne(sqlText string) (Row, error) {
	rows, err := q.readRows(sqlText)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// fillNumbers adds a zero row for every number from lo to hi a report
// lacks.
func fillNumbers(def *Definition, rows []Row, key string, lo, hi int64) []Row {
	have := map[int64]bool{}
	for _, r := range rows {
		have[int64(num(r, key))] = true
	}
	for n := lo; n <= hi; n++ {
		if !have[n] {
			rows = append(rows, zeroRow(def, Row{key: n}))
		}
	}
	return rows
}

// numberLess orders internal numbers by length, then as text, so 99 comes
// before 100.
func numberLess(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}
