package reports

import "math"

// The call quality reports read what a web or app device measured on its
// leg of a call and sent when the call ended (calling.QualitySummary,
// docs/call-quality.md). Desk phones and lines send nothing, so their
// calls are not in these reports. A row counts legs: a call between two
// web callers was measured twice.

// notListening leaves out the calls of supervisors who listen in, whisper
// or barge: the call log shows them only to who may listen there too.
const notListening = "NOT EXISTS (SELECT 1 FROM call_segments li WHERE li.call_id = c.id AND li.kind IN ('listen', 'whisper', 'barge'))"

// qualityWith are the extensions the reader reaches and the devices, with
// their ids as the journal writes them.
func (q *query) qualityWith() string {
	return `WITH ex AS MATERIALIZED (SELECT ` + q.text("e.id") + ` AS id, e.number AS number, e.name AS name FROM extensions e WHERE ` + q.extensionWhere("e") + `),
		dv AS MATERIALIZED (SELECT ` + q.text("d.id") + ` AS id, d.name AS name FROM devices d)`
}

// qualityFrom are the measured legs of the period with their call, their
// extension and their device. A device that is gone shows none. The joins
// on text with || ” keep the database from starting at the extensions,
// which reads the legs of every period: the period's calls come first.
func (q *query) qualityFrom() string {
	return ` FROM calls c JOIN call_quality cq ON cq.call_id = c.id
		JOIN call_legs l ON l.call_id = c.id AND l.channel_id || '' = cq.channel_id
		JOIN ex ON ex.id = l.extension_id || ''
		LEFT JOIN dv ON dv.id = cq.device_id || ''
		WHERE ` + q.callWhere("-") + " AND " + notListening
}

// The parts of a stored summary, as SQL.
func (q *query) qualityMOS() string {
	return "CAST(" + q.json("cq.summary", "mos") + " AS DOUBLE PRECISION)"
}

func (q *query) qualityReason() string {
	return "COALESCE(" + q.json("cq.summary", "reason") + ", 'no_problem')"
}

func (q *query) qualityNetwork() string {
	// SQLite reads a JSON true as 1, PostgreSQL as the text true
	return "CASE WHEN CAST(" + q.json("cq.summary", "relayed") + " AS TEXT) IN ('1', 'true') THEN 'relayed' ELSE 'not_relayed' END"
}

func init() {
	var quality *Definition
	quality = &Definition{
		ID: "call_quality", Group: "calls",
		Params:  []Param{ParamDepartment, ParamExtension, ParamDirection, ParamTag},
		GroupBy: []string{"day", "extension", "device", "network", "reason"},
		Columns: []Column{
			{Key: "period", Type: TypePeriod, Groups: []string{"day"}},
			{Key: "extension_id", Type: TypeText, Groups: []string{"extension", "device"}},
			{Key: "extension", Type: TypeText, Groups: []string{"extension", "device"}},
			{Key: "name", Type: TypeText, Groups: []string{"extension", "device"}},
			{Key: "device", Type: TypeText, Groups: []string{"device"}},
			{Key: "network", Type: TypeWord, Groups: []string{"network"}},
			{Key: "quality_reason", Type: TypeWord, Groups: []string{"reason"}},
			sumCol("measured", TypeCount), sumCol("quality_good", TypeCount), sumCol("quality_fair", TypeCount), sumCol("quality_poor", TypeCount),
			derivedCol("poor_percent", TypePercent, derivePercent("quality_poor", "measured")),
			{Key: "mos_sum", Type: TypeScore, Agg: AggSum, Hidden: true},
			derivedCol("mos_avg", TypeScore, func(r Row) any {
				n := num(r, "measured")
				if n == 0 {
					return nil
				}
				return math.Round(num(r, "mos_sum")/n*10) / 10
			}),
		},
		rows: func(q *query) ([]Row, int, error) {
			// Grouped by its place where the key may be a constant (the day of a
			// report over one day), which PostgreSQL refuses in GROUP BY
			keys, group := "", ""
			switch q.p.GroupBy {
			case "day":
				keys, group = q.localDay("c.started_at")+" AS period", "1"
			case "extension":
				keys, group = "ex.id AS extension_id, ex.number AS extension, ex.name AS name", "ex.id, ex.number, ex.name"
			case "device":
				keys = "ex.id AS extension_id, ex.number AS extension, ex.name AS name, COALESCE(MAX(dv.name), '') AS device"
				group = "ex.id, ex.number, ex.name, cq.device_id"
			case "network":
				keys, group = q.qualityNetwork()+" AS network", "1"
			case "reason":
				keys, group = q.qualityReason()+" AS quality_reason", "1"
			}
			rows, err := q.readRows(q.qualityWith() + ` SELECT ` + keys + `, ` + q.count("1=1") + ` AS measured, ` + q.count("cq.level = 'good'") + ` AS quality_good, ` +
				q.count("cq.level = 'fair'") + ` AS quality_fair, ` + q.count("cq.level = 'poor'") + ` AS quality_poor, SUM(` + q.qualityMOS() + `) AS mos_sum` +
				q.qualityFrom() + ` GROUP BY ` + group)
			return rows, len(rows), err
		},
		fill: func(q *query, rows []Row) []Row {
			if q.p.GroupBy != "day" {
				return rows
			}
			return fillPeriods(quality, q, rows)
		},
		sort: func(a, b Row) bool {
			if x, y := str(a, "period"), str(b, "period"); x != y {
				return x < y
			}
			// The most poor calls first, so the page opens on what to look at
			if x, y := num(a, "quality_poor"), num(b, "quality_poor"); x != y && str(a, "period") == "" {
				return x > y
			}
			if x, y := str(a, "extension"), str(b, "extension"); x != y {
				return numberLess(x, y)
			}
			return str(a, "device")+str(a, "network")+str(a, "quality_reason") < str(b, "device")+str(b, "network")+str(b, "quality_reason")
		},
	}
	register(quality)

	register(&Definition{
		ID: "call_quality_worst", Group: "calls", List: true,
		Params: []Param{ParamDepartment, ParamExtension, ParamDirection, ParamTag},
		Columns: []Column{
			keyCol("call_id", TypeText), keyCol("started_at", TypeTime), keyCol("extension", TypeText), keyCol("name", TypeText),
			keyCol("device", TypeText), keyCol("network", TypeWord), keyCol("from_number", TypeNumber), keyCol("to_number", TypeNumber),
			keyCol("quality", TypeWord), keyCol("quality_reason", TypeWord), keyCol("mos", TypeScore), keyCol("talk_ms", TypeDurationMS),
		},
		rows: func(q *query) ([]Row, int, error) {
			// A row names both numbers of the call, so the reader has to reach
			// the call's department too, as in the call log
			return q.listPage(q.qualityWith(), `c.id AS call_id, c.started_at AS started_at, ex.number AS extension, ex.name AS name, COALESCE(dv.name, '') AS device,
				`+q.qualityNetwork()+` AS network, c.from_number AS from_number, `+calledNumber("c")+` AS to_number, cq.level AS quality,
				`+q.qualityReason()+` AS quality_reason, `+q.qualityMOS()+` AS mos, c.talk_ms AS talk_ms`,
				q.qualityFrom()+" AND cq.level <> 'good' AND "+q.inScope("c.department_id"), q.qualityMOS()+`, c.started_at DESC, c.id, l.position`)
		},
	})
}
