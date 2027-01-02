package reports

import (
	"strings"
)

// ringGroupVisits is the WITH clause of g: one row per call and ring group
// from the segments ring_group_member of that group (docs/ring-groups.md),
// with when the group began to ring, whether a member answered and when,
// and whether the caller hung up while it rang.
func (q *query) ringGroupVisits() string {
	where := q.segmentPeriod("s.started_at") + ` AND s.target_kind = 'ring_group' AND s.kind = 'ring_group_member' AND s.ended_at IS NOT NULL`
	if q.p.RingGroup != 0 {
		where += " AND s.target_id = " + idText(q.p.RingGroup)
	}
	return `WITH g0 AS (SELECT s.call_id AS call_id, s.target_id AS group_id, MIN(s.started_at) AS rang_at, MAX(s.ended_at) AS left_at,
		MAX(CASE WHEN s.result = 'answered' THEN 1 ELSE 0 END) AS answered,
		MAX(CASE WHEN s.result = 'cancelled' THEN 1 ELSE 0 END) AS cancelled,
		MAX(CASE WHEN s.result = 'answered' THEN s.ended_at END) AS answered_at
		FROM call_segments s WHERE ` + where + ` GROUP BY s.call_id, s.target_id),
	g AS (SELECT g0.*, c.talk_ms AS call_talk_ms FROM g0 JOIN calls c ON c.id = g0.call_id AND ` + notCalls + ` AND NOT ` + condFaxMachine + `
		WHERE g0.rang_at < ` + q.to() + `)`
}

// ringGroupWhere scopes by the department of the ring group in alias rg.
func (q *query) ringGroupWhere(rg string) string {
	w := []string{q.inScope(rg + ".department_id")}
	if q.p.Department != 0 {
		w = append(w, rg+".department_id = "+id(q.p.Department))
	}
	if q.p.RingGroup != 0 {
		w = append(w, rg+".id = "+id(q.p.RingGroup))
	}
	return strings.Join(w, " AND ")
}

func init() {
	var groups, members *Definition
	groups = &Definition{
		ID: "ring_groups", Group: "groups",
		Params: []Param{ParamDepartment, ParamRingGroup},
		Columns: []Column{
			keyCol("ring_group_id", TypeText), keyCol("ring_group", TypeText), keyCol("name", TypeText),
			sumCol("calls", TypeCount), sumCol("answered", TypeCount), sumCol("abandoned", TypeCount),
			derivedCol("not_answered", TypeCount, func(r Row) any {
				return int64(num(r, "calls") - num(r, "answered") - num(r, "abandoned"))
			}),
			derivedCol("answered_percent", TypePercent, derivePercent("answered", "calls")),
			hiddenSum("answered_wait_ms"),
			derivedCol("wait_ms_avg", TypeDurationMS, deriveAvg("answered_wait_ms", "answered")),
			sumCol("talk_ms", TypeDurationMS),
			derivedCol("talk_ms_avg", TypeDurationMS, deriveAvg("talk_ms", "answered")),
		},
		rows: func(q *query) ([]Row, int, error) {
			rows, err := q.readRows(q.ringGroupVisits() + `
				SELECT ` + q.text("rg.id") + ` AS ring_group_id, rg.number AS ring_group, rg.name AS name,
					COALESCE(a.calls, 0) AS calls, COALESCE(a.answered, 0) AS answered, COALESCE(a.abandoned, 0) AS abandoned,
					COALESCE(a.answered_wait_ms, 0) AS answered_wait_ms, COALESCE(a.talk_ms, 0) AS talk_ms
				FROM ring_groups rg LEFT JOIN (SELECT group_id, COUNT(*) AS calls, ` + q.sum("answered") + ` AS answered,
					` + q.sum("CASE WHEN answered = 0 AND cancelled = 1 THEN 1 ELSE 0 END") + ` AS abandoned,
					` + q.sum("CASE WHEN answered = 1 THEN "+q.ms("rang_at", "answered_at")+" ELSE 0 END") + ` AS answered_wait_ms,
					` + q.sum("CASE WHEN answered = 1 THEN call_talk_ms ELSE 0 END") + ` AS talk_ms
					FROM g GROUP BY group_id) a ON a.group_id = ` + q.text("rg.id") + `
				WHERE ` + q.ringGroupWhere("rg"))
			return rows, len(rows), err
		},
		sort: byInternalNumber("ring_group"),
	}
	register(groups)

	members = &Definition{
		ID: "ring_group_members", Group: "groups",
		Params: []Param{ParamDepartment, ParamRingGroup, ParamExtension},
		Columns: []Column{
			keyCol("ring_group_id", TypeText), keyCol("ring_group", TypeText), keyCol("ring_group_name", TypeText),
			keyCol("extension_id", TypeText), keyCol("extension", TypeText), keyCol("name", TypeText),
			sumCol("rung", TypeCount), sumCol("answered", TypeCount),
			derivedCol("missed", TypeCount, func(r Row) any { return int64(num(r, "rung") - num(r, "answered")) }),
			sumCol("skipped", TypeCount),
			derivedCol("answered_percent", TypePercent, derivePercent("answered", "rung")),
		},
		rows: func(q *query) ([]Row, int, error) {
			where := q.segmentIn() + ` AND s.target_kind = 'ring_group' AND s.kind = 'ring_group_member' AND s.ended_at IS NOT NULL`
			if q.p.RingGroup != 0 {
				where += " AND s.target_id = " + idText(q.p.RingGroup)
			}
			if q.p.Extension != 0 {
				where += " AND s.extension_id = " + idText(q.p.Extension)
			}
			rows, err := q.readRows(`SELECT a.group_id AS ring_group_id, rg.number AS ring_group, rg.name AS ring_group_name,
					a.extension_id AS extension_id, COALESCE(e.number, '') AS extension, COALESCE(e.name, '') AS name,
					a.rung AS rung, a.answered AS answered, a.skipped AS skipped
				FROM (SELECT s.target_id AS group_id, s.extension_id AS extension_id,
					` + q.count("s.result NOT IN ('in_call', 'status')") + ` AS rung,
					` + q.count("s.result = 'answered'") + ` AS answered,
					` + q.count("s.result IN ('in_call', 'status')") + ` AS skipped
					FROM call_segments s JOIN calls c ON c.id = s.call_id AND ` + notCalls + ` AND NOT ` + condFaxMachine + `
					WHERE ` + where + ` GROUP BY s.target_id, s.extension_id) a
				JOIN ring_groups rg ON ` + q.text("rg.id") + ` = a.group_id LEFT JOIN extensions e ON ` + q.text("e.id") + ` = a.extension_id
				WHERE ` + q.ringGroupWhere("rg"))
			return rows, len(rows), err
		},
		sort: func(a, b Row) bool {
			if x, y := str(a, "ring_group"), str(b, "ring_group"); x != y {
				return numberLess(x, y)
			}
			return numberLess(str(a, "extension"), str(b, "extension"))
		},
	}
	register(members)

	register(&Definition{
		ID: "ivr_paths", Group: "groups",
		Params: []Param{ParamDepartment, ParamIVRMenu},
		Columns: []Column{
			keyCol("ivr_menu_id", TypeText), keyCol("ivr_menu", TypeText), keyCol("name", TypeText),
			keyCol("result", TypeWord), keyCol("keys", TypeText), sumCol("calls", TypeCount),
			hiddenSum("duration_ms_sum"),
			derivedCol("duration_ms_avg", TypeDurationMS, deriveAvg("duration_ms_sum", "calls")),
		},
		rows: func(q *query) ([]Row, int, error) {
			where := q.segmentIn() + ` AND s.target_kind = 'ivr_menu' AND s.kind = 'ivr' AND s.ended_at IS NOT NULL`
			if q.p.IVRMenu != 0 {
				where += " AND s.target_id = " + idText(q.p.IVRMenu)
			}
			w := []string{q.inScope("m.department_id")}
			if q.p.Department != 0 {
				w = append(w, "m.department_id = "+id(q.p.Department))
			}
			rows, err := q.readRows(`SELECT a.menu_id AS ivr_menu_id, m.number AS ivr_menu, m.name AS name, a.result AS result, a.keys AS keys,
					a.calls AS calls, a.duration_ms_sum AS duration_ms_sum
				FROM (SELECT s.target_id AS menu_id, s.result AS result, s.detail AS keys, COUNT(*) AS calls, ` + q.sum("s.duration_ms") + ` AS duration_ms_sum
					FROM call_segments s JOIN calls c ON c.id = s.call_id AND ` + notCalls + `
					WHERE ` + where + ` GROUP BY s.target_id, s.result, s.detail) a
				JOIN ivr_menus m ON ` + q.text("m.id") + ` = a.menu_id WHERE ` + strings.Join(w, " AND "))
			return rows, len(rows), err
		},
		sort: func(a, b Row) bool {
			if x, y := str(a, "ivr_menu"), str(b, "ivr_menu"); x != y {
				return numberLess(x, y)
			}
			if x, y := num(a, "calls"), num(b, "calls"); x != y {
				return x > y
			}
			return str(a, "keys") < str(b, "keys")
		},
	})
}
