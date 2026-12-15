package reports

import (
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"strings"
)

// destinationName names a destination {kind, id} of the known kinds from
// their tables, "" for others.
func (q *query) destinationName(kind, ref string) string {
	named := func(table string) string {
		return `(SELECT t.number || ' ' || t.name FROM ` + table + ` t WHERE ` + q.text("t.id") + ` = ` + ref + `)`
	}
	return `COALESCE(CASE ` + kind +
		` WHEN 'extension' THEN ` + named("extensions") +
		` WHEN 'ring_group' THEN ` + named("ring_groups") +
		` WHEN 'queue' THEN ` + named("queues") +
		` WHEN 'ivr_menu' THEN ` + named("ivr_menus") +
		` END, '')`
}

func init() {
	register(&Definition{
		ID: "did_routing", Group: "system",
		Params: []Param{ParamDepartment, ParamTrunk},
		Columns: []Column{
			keyCol("did", TypeNumber), keyCol("did_name", TypeText), keyCol("trunk", TypeText), keyCol("department", TypeText),
			keyCol("destination_kind", TypeWord), keyCol("destination", TypeText), sumCol("inbound_rules", TypeCount),
		},
		rows: func(q *query) ([]Row, int, error) {
			w := []string{q.inScope("n.department_id")}
			if q.p.Department != 0 {
				w = append(w, "n.department_id = "+id(q.p.Department))
			}
			if q.p.Trunk != 0 {
				w = append(w, "n.trunk_id = "+id(q.p.Trunk))
			}
			rows, err := q.readRows(`SELECT n.number AS did, n.name AS did_name, COALESCE(t.name, '') AS trunk, COALESCE(d.name, '') AS department,
				n.destination_kind AS destination_kind, ` + q.destinationName("n.destination_kind", "n.destination_id") + ` AS destination,
				(SELECT COUNT(*) FROM inbound_rules r WHERE r.did_id = n.id) AS inbound_rules
				FROM dids n LEFT JOIN trunks t ON t.id = n.trunk_id LEFT JOIN departments d ON d.id = n.department_id
				WHERE ` + strings.Join(w, " AND "))
			return rows, len(rows), err
		},
		sort: byText("did"),
	})

	register(&Definition{
		ID: "audit", Group: "system", List: true, Permission: "audit.view",
		Params: []Param{ParamDepartment, ParamAction},
		Columns: []Column{
			keyCol("at", TypeTime), keyCol("actor", TypeText), keyCol("action", TypeText), keyCol("target_type", TypeText),
			keyCol("target_id", TypeText), keyCol("department", TypeText), keyCol("via", TypeWord), keyCol("address", TypeText),
		},
		rows: func(q *query) ([]Row, int, error) {
			w := []string{q.period("a.at"), q.inScope("a.department_id")}
			if q.p.Department != 0 {
				w = append(w, "a.department_id = "+id(q.p.Department))
			}
			if q.p.Action != "" {
				w = append(w, "(a.action = "+word(q.p.Action)+" OR SUBSTR(a.action, 1, "+itoa(len(q.p.Action)+1)+") = "+word(q.p.Action+".")+")")
			}
			from := ` FROM audit_log a LEFT JOIN departments d ON d.id = a.department_id WHERE ` + strings.Join(w, " AND ")
			return q.listPage("", `a.at AS at, a.actor_name AS actor, a.action AS action, a.target_type AS target_type,
				a.target_id AS target_id, COALESCE(d.name, '') AS department, a.via AS via, `+auditlog.AddressSQL("a.ip", q.scope.All)+` AS address`, from, `a.at DESC, a.id DESC`)
		},
	})
}

func itoa(n int) string { return id(int64(n)) }
