package reports

import (
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// billedMinutes is the minutes of a call counted per started minute.
const billedMinutes = "CASE WHEN c.talk_ms > 0 THEN (c.talk_ms + 59999) / 60000 ELSE 0 END"

func init() {
	register(&Definition{
		ID: "calls_by_trunk", Group: "trunks",
		Params: []Param{ParamDepartment, ParamTrunk, ParamTag},
		Columns: []Column{
			keyCol("trunk_id", TypeText), keyCol("trunk", TypeText),
			sumCol("inbound", TypeCount), sumCol("inbound_answered", TypeCount),
			sumCol("outbound", TypeCount), sumCol("outbound_answered", TypeCount),
			sumCol("emergency", TypeCount), sumCol("calls", TypeCount),
			sumCol("talk_ms", TypeDurationMS), sumCol("billed_minutes", TypeMinutes),
		},
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(`SELECT c.trunk_id AS trunk_id, COALESCE(MAX(t.name), '') AS trunk,
				` + q.count("c.direction = 'inbound'") + ` AS inbound,
				` + q.count("c.direction = 'inbound' AND "+lineAnswered) + ` AS inbound_answered,
				` + q.count("c.direction = 'outbound'") + ` AS outbound,
				` + q.count("c.direction = 'outbound' AND "+lineAnswered) + ` AS outbound_answered,
				` + q.count("c.direction = 'emergency'") + ` AS emergency,
				` + q.count("1=1") + ` AS calls, ` + q.sum("c.talk_ms") + ` AS talk_ms, ` + q.sum(billedMinutes) + ` AS billed_minutes
				FROM calls c LEFT JOIN trunks t ON ` + q.text("t.id") + ` = c.trunk_id
				WHERE ` + q.callWhere("") + ` AND c.trunk_id <> '' GROUP BY c.trunk_id`)
			return rows, len(rows), err
		},
		sort: byText("trunk"),
	})

	register(&Definition{
		ID: "calls_by_did", Group: "trunks",
		Params:  []Param{ParamDepartment, ParamTrunk, ParamInboundRule, ParamTag},
		GroupBy: []string{"number", "rule"},
		Columns: cols([]Column{keyCol("did", TypeNumber), keyCol("did_name", TypeText),
			{Key: "rule_id", Type: TypeText, Groups: []string{"rule"}}, {Key: "rule", Type: TypeText, Groups: []string{"rule"}},
			keyCol("trunk", TypeText), keyCol("department", TypeText)},
			withoutKeys(callColumns(), "failed")),
		rows: func(q *query) ([]Row, int, error) {
			rule, extra, groupBy := "", "", ""
			if q.p.GroupBy == "rule" {
				// A rule that is gone, or that now belongs to a department the
				// reader does not reach, shows by its id
				rule, extra, groupBy = `c.inbound_rule_id AS rule_id, CASE WHEN c.inbound_rule_id = '' THEN ''
					ELSE COALESCE((SELECT CASE WHEN r.name = '' THEN r.caller_pattern ELSE r.name END FROM inbound_rules r
						WHERE `+q.text("r.id")+` = c.inbound_rule_id AND `+q.inScope("r.department_id")+`), '#' || c.inbound_rule_id) END AS rule, `,
					`, c.inbound_rule_id`, `, c.inbound_rule_id`
			}
			rows, err := q.readRows(callsWith(`c.did, c.trunk_id, c.department_id`+extra, q.callWhere("")+` AND c.direction = 'inbound' AND c.did <> ''`) +
				`SELECT c.did AS did, COALESCE(MAX(n.name), '') AS did_name, ` + rule + `COALESCE(MAX(t.name), '') AS trunk,
				COALESCE(MAX(d.name), '') AS department, ` + q.callMeasures() + `
				FROM c LEFT JOIN dids n ON n.number = c.did LEFT JOIN trunks t ON ` + q.text("t.id") + ` = c.trunk_id
				LEFT JOIN departments d ON d.id = c.department_id GROUP BY c.did` + groupBy)
			return rows, len(rows), err
		},
		sort: byText("did", "rule"),
	})

	register(&Definition{
		ID: "outbound_by_rule", Group: "trunks",
		Params: []Param{ParamDepartment, ParamExtension, ParamTrunk},
		Columns: []Column{
			keyCol("rule", TypeText), keyCol("trunk", TypeText),
			sumCol("calls", TypeCount), sumCol("answered", TypeCount),
			sumCol("unanswered", TypeCount), sumCol("failed", TypeCount),
			derivedCol("answered_percent", TypePercent, derivePercent("answered", "calls")),
			sumCol("talk_ms", TypeDurationMS), sumCol("billed_minutes", TypeMinutes),
		},
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(`SELECT COALESCE(MAX(o.name), '') AS rule, COALESCE(MAX(t.name), '') AS trunk,
				` + q.count("1=1") + ` AS calls, ` + q.count(lineAnswered) + ` AS answered,
				` + q.count(lineUnanswered) + ` AS unanswered, ` + q.count(lineFailed) + ` AS failed,
				` + q.sum("c.talk_ms") + ` AS talk_ms, ` + q.sum(billedMinutes) + ` AS billed_minutes
				FROM calls c LEFT JOIN outbound_rules o ON ` + q.text("o.id") + ` = c.outbound_rule_id
				LEFT JOIN trunks t ON ` + q.text("t.id") + ` = c.trunk_id
				WHERE ` + q.callWhere("") + ` AND c.direction = 'outbound' GROUP BY c.outbound_rule_id, c.trunk_id`)
			return rows, len(rows), err
		},
		sort: byText("rule", "trunk"),
	})

	var minutes *Definition
	minutes = &Definition{
		ID: "call_minutes_by_destination", Group: "calls",
		Params:  []Param{ParamDepartment, ParamExtension, ParamTrunk, ParamTag},
		GroupBy: []string{"class", "extension", "department"},
		Columns: []Column{
			keyCol("class", TypeWord), keyCol("extension", TypeText), keyCol("name", TypeText), keyCol("department", TypeText),
			sumCol("calls", TypeCount), sumCol("answered", TypeCount),
			sumCol("talk_ms", TypeDurationMS), sumCol("billed_minutes", TypeMinutes),
		},
		rows: func(q *query) ([]Row, int, error) {
			group, groupBy, join := "''", "", ""
			switch q.p.GroupBy {
			case "extension":
				group = "c.from_extension_id"
			case "department":
				group = q.text("c.department_id")
			}
			if group != "''" {
				groupBy = ", " + group
			}
			rows, err := q.readRows(`SELECT SUBSTR(c.to_number, 1, 10) AS prefix, c.direction AS direction, ` + group + ` AS grp,
				` + q.count("1=1") + ` AS calls, ` + q.count(lineAnswered) + ` AS answered, ` + q.sum("c.talk_ms") + ` AS talk_ms,
				` + q.sum(billedMinutes) + ` AS billed_minutes FROM calls c ` + join + `
				WHERE ` + q.callWhere("") + ` AND c.direction IN ('outbound', 'emergency')
				GROUP BY SUBSTR(c.to_number, 1, 10), c.direction` + groupBy)
			if err != nil {
				return nil, 0, err
			}
			plan, err := q.plan()
			if err != nil {
				return nil, 0, err
			}
			names, err := q.groupNames(q.p.GroupBy)
			if err != nil {
				return nil, 0, err
			}
			for _, r := range rows {
				r["class"] = destinationClass(plan, str(r, "prefix"), str(r, "direction"))
			}
			rows = foldBy(minutes, rows, func(r Row) (string, Row) {
				g := str(r, "grp")
				set := Row{"class": r["class"], "extension": "", "name": "", "department": ""}
				if n, ok := names[g]; ok {
					for k, v := range n {
						set[k] = v
					}
				}
				return str(r, "class") + "\x00" + g, set
			})
			return rows, len(rows), nil
		},
		sort: func(a, b Row) bool {
			if x, y := classOrder[str(a, "class")], classOrder[str(b, "class")]; x != y {
				return x < y
			}
			if x, y := str(a, "department"), str(b, "department"); x != y {
				return x < y
			}
			return numberLess(str(a, "extension"), str(b, "extension"))
		},
	}
	register(minutes)

	var usage *Definition
	usage = &Definition{
		ID: "trunk_usage", Group: "trunks",
		Params: []Param{ParamDepartment, ParamTrunk},
		Columns: []Column{
			keyCol("trunk_id", TypeText), keyCol("trunk", TypeText),
			sumCol("calls", TypeCount), sumCol("inbound", TypeCount), sumCol("outbound", TypeCount),
			sumCol("talk_ms", TypeDurationMS), sumCol("billed_minutes", TypeMinutes),
			maxCol("peak_calls", TypeCount), keyCol("call_limit", TypeCount),
			derivedCol("peak_percent", TypePercent, func(r Row) any { return percent(num(r, "peak_calls"), num(r, "call_limit")) }),
		},
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(`SELECT c.trunk_id AS trunk_id, COALESCE(MAX(t.name), '') AS trunk, COALESCE(MAX(t.call_limit), 0) AS call_limit,
				` + q.count("1=1") + ` AS calls, ` + q.count("c.direction = 'inbound'") + ` AS inbound,
				` + q.count("c.direction IN ('outbound', 'emergency')") + ` AS outbound,
				` + q.sum("c.talk_ms") + ` AS talk_ms, ` + q.sum(billedMinutes) + ` AS billed_minutes
				FROM calls c LEFT JOIN trunks t ON ` + q.text("t.id") + ` = c.trunk_id
				WHERE ` + q.callWhere("") + ` AND c.trunk_id <> '' GROUP BY c.trunk_id`)
			if err != nil {
				return nil, 0, err
			}
			spans, err := q.spans("c.trunk_id <> ''", "c.trunk_id")
			if err != nil {
				return nil, 0, err
			}
			peaks := map[string]int64{}
			for key, list := range spans {
				peaks[key] = peak(list)
			}
			for _, r := range rows {
				r["peak_calls"] = peaks[str(r, "trunk_id")]
			}
			return rows, len(rows), nil
		},
		sort: byText("trunk"),
	}
	register(usage)

	var concurrent *Definition
	concurrent = &Definition{
		ID: "concurrent_calls", Group: "trunks",
		Params:  []Param{ParamDepartment, ParamTrunk, ParamDirection},
		GroupBy: []string{"hour", "day"},
		Columns: []Column{keyCol("period", TypePeriod), sumCol("calls", TypeCount), maxCol("peak_calls", TypeCount)},
		rows: func(q *query) ([]Row, int, error) {
			spans, err := q.spans("1=1", "''")
			if err != nil {
				return nil, 0, err
			}
			changes := changesOf(spans[""])
			labels := periodLabels(q.p)
			rows := make([]Row, 0, len(labels))
			i, n := 0, int64(0)
			for b, label := range labels {
				start, end := labelStart(label, q.p), q.p.To()
				if start.Before(q.p.From()) {
					start = q.p.From()
				}
				if b+1 < len(labels) {
					end = labelStart(labels[b+1], q.p)
				}
				// the calls up when the bucket begins
				for i < len(changes) && (changes[i].at.Before(start) || changes[i].at.Equal(start) && changes[i].d < 0) {
					n += changes[i].d
					i++
				}
				top, started := n, int64(0)
				for i < len(changes) && changes[i].at.Before(end) {
					n += changes[i].d
					if changes[i].d > 0 {
						started++
					}
					top = max(top, n)
					i++
				}
				rows = append(rows, Row{"period": label, "calls": started, "peak_calls": top})
			}
			return rows, len(rows), nil
		},
		sort: byText("period"),
	}
	register(concurrent)
}

// labelStart is the first instant of a period label of an hour or a day.
func labelStart(label string, p Params) time.Time {
	if t, err := time.ParseInLocation("2006-01-02 15:04", label, p.Location); err == nil {
		return t
	}
	t, _ := time.ParseInLocation("2006-01-02", label, p.Location)
	return t
}

// span is a call from its start to its end.
type span struct{ start, end time.Time }

// spans reads the calls of the period with when they started and ended,
// keyed by an expression (a trunk), for the concurrent calls: those that
// started up to a day before the period and ended in it count too.
func (q *query) spans(cond, key string) (map[string][]span, error) {
	where := strings.Replace(q.callWhere(""), q.period("c.started_at"),
		"c.started_at >= "+q.ts(q.p.From().Add(-24*time.Hour))+" AND c.started_at < "+q.to()+" AND c.ended_at > "+q.from(), 1)
	rows, err := q.db.Query(q.ctx, `SELECT `+key+`, c.started_at, c.ended_at FROM calls c WHERE `+where+` AND `+cond)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]span{}
	for rows.Next() {
		var k string
		var s, e any
		if err := rows.Scan(&k, &s, &e); err != nil {
			return nil, err
		}
		st, et := asTime(s), asTime(e)
		if st.IsZero() || et.IsZero() {
			continue
		}
		out[k] = append(out[k], span{st, et})
	}
	return out, rows.Err()
}

func asTime(v any) time.Time {
	switch x := v.(type) {
	case time.Time:
		return x
	case string:
		t, _ := time.Parse(time.RFC3339Nano, x)
		return t
	case []byte:
		t, _ := time.Parse(time.RFC3339Nano, string(x))
		return t
	}
	return time.Time{}
}

// change is a call starting (+1) or ending (-1).
type change struct {
	at time.Time
	d  int64
}

// changesOf puts the starts and ends of calls in order; at the same moment
// ends come first, so a call that ends when another starts does not
// overlap it.
func changesOf(list []span) []change {
	changes := make([]change, 0, 2*len(list))
	for _, s := range list {
		changes = append(changes, change{s.start, 1}, change{s.end, -1})
	}
	sort.Slice(changes, func(i, j int) bool {
		if !changes[i].at.Equal(changes[j].at) {
			return changes[i].at.Before(changes[j].at)
		}
		return changes[i].d < changes[j].d
	})
	return changes
}

// peak is the most calls up at once.
func peak(list []span) int64 {
	var n, top int64
	for _, c := range changesOf(list) {
		n += c.d
		top = max(top, n)
	}
	return top
}

// withoutKeys drops columns by key.
func withoutKeys(list []Column, keys ...string) []Column {
	var out []Column
	for _, c := range list {
		if !contains(keys, c.Key) {
			out = append(out, c)
		}
	}
	return out
}

// classOrder is the order of the destination classes.
var classOrder = map[string]int{"national": 0, "mobile": 1, "international": 2, "special": 3, "emergency": 4, "other": 5}

// destinationClass sorts an outside number by its first digits: an
// emergency call, a special number (a range the country refuses by
// default, such as premium rate), a mobile number, a national or an
// international one, or other for what is no E.164 number.
func destinationClass(plan *numbering.Plan, prefix, direction string) string {
	if direction == "emergency" {
		return "emergency"
	}
	if !strings.HasPrefix(prefix, "+") || plan == nil {
		return "other"
	}
	if !plan.Domestic(prefix) {
		return "international"
	}
	ranges := make([]string, len(plan.RefusedByDefault))
	for i, r := range plan.RefusedByDefault {
		ranges[i] = r.Prefix
	}
	if plan.Refuses(ranges, nil, prefix) {
		return "special"
	}
	if plan.Mobile(prefix) {
		return "mobile"
	}
	return "national"
}

// plan is the number plan of the server's country.
func (q *query) plan() (*numbering.Plan, error) {
	country := "DE"
	var v string
	err := q.db.QueryRow(q.ctx, `SELECT value FROM server_config WHERE key = 'calling.country'`).Scan(&v)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if v != "" {
		country = v
	}
	p, err := numbering.Get(country)
	if err != nil {
		return nil, nil
	}
	return p, nil
}

// groupNames names the extensions or departments a report groups by: id
// to the row's key columns.
func (q *query) groupNames(groupBy string) (map[string]Row, error) {
	out := map[string]Row{}
	var sqlText string
	switch groupBy {
	case "extension":
		sqlText = `SELECT ` + q.text("e.id") + ` AS id, e.number AS extension, e.name AS name, COALESCE(d.name, '') AS department
			FROM extensions e LEFT JOIN departments d ON d.id = e.department_id`
	case "department":
		sqlText = `SELECT ` + q.text("d.id") + ` AS id, '' AS extension, '' AS name, d.name AS department FROM departments d`
	default:
		return out, nil
	}
	rows, err := q.readRows(sqlText)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[str(r, "id")] = Row{"extension": str(r, "extension"), "name": str(r, "name"), "department": str(r, "department")}
	}
	return out, nil
}
