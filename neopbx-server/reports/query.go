package reports

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// query is one run of a report: the database, the parameters, the
// departments the reader reaches and the page. Its helpers write SQL for
// the database at hand.
//
// Every value a report writes into its SQL comes from the code or from a
// parameter Parse checked (ids are numbers, words come from fixed lists,
// times are formatted here) or is written in hex (free), so the queries take no arguments.
type query struct {
	ctx    context.Context
	db     *store.DB
	pg     bool
	def    *Definition
	p      Params
	scope  access.Scope
	limit  int
	offset int
	now    time.Time
}

// ts is a time as an SQL literal the time columns compare with.
func (q *query) ts(t time.Time) string {
	v := httpx.ISOTime(t.UTC())
	if q.pg {
		return "TIMESTAMPTZ '" + v + "'"
	}
	return "'" + v + "'"
}

// from and to are the period's bounds as literals.
func (q *query) from() string { return q.ts(q.p.From()) }
func (q *query) to() string   { return q.ts(q.p.To()) }

// segmentPeriod is the condition on a segment's start for the stays of
// the period (queue visits, ring group calls): they began in the period,
// their later stretches may begin up to a day after it. The stay itself is
// held to the period by its first stretch.
//
// In a report by the calls' ends the segments of the calls that ended in the
// period count, whenever they began.
func (q *query) segmentPeriod(col string) string {
	if q.p.byEnd() {
		return q.endedCalls()
	}
	return col + " >= " + q.from() + " AND " + col + " < " + q.ts(q.p.To().Add(24*time.Hour))
}

// period is a condition on a time column: inside the period.
func (q *query) period(col string) string {
	return col + " >= " + q.from() + " AND " + col + " < " + q.to()
}

// callTime is the column whose day and hour a call is listed under.
func (q *query) callTime() string {
	if q.p.byEnd() {
		return "c.ended_at"
	}
	return "c.started_at"
}

// longestCall is how long before an hourly report's hour a call in it may have
// begun. It lets the database find the calls that ended in the hour by the
// index on their start.
const longestCall = 7 * 24 * time.Hour

// callsIn is the condition that a call in alias c counts in the period. One
// whose end the server learnt of late counts when it did (calls.end_noted_at).
func (q *query) callsIn(c string) string {
	if q.p.byEnd() {
		return c + ".started_at >= " + q.ts(q.p.From().Add(-longestCall)) + " AND " + q.period("COALESCE("+c+".end_noted_at, "+c+".ended_at)")
	}
	return q.period(c + ".started_at")
}

// segmentIn is the condition on a segment in alias s for one that counts by
// itself: it began in the period, or its call ended in it.
func (q *query) segmentIn() string {
	if q.p.byEnd() {
		return q.endedCalls()
	}
	return q.period("s.started_at")
}

// endedCalls is the condition on a segment in alias s that its call ended in
// the period.
func (q *query) endedCalls() string {
	return "s.call_id IN (SELECT ec.id FROM calls ec WHERE " + q.callsIn("ec") + ")"
}

// inScope is a condition on a department column for the reader's
// departments.
func (q *query) inScope(col string) string {
	if q.scope.All {
		return "1=1"
	}
	if len(q.scope.IDs) == 0 {
		return "1=0"
	}
	ids := make([]string, len(q.scope.IDs))
	for i, id := range q.scope.IDs {
		ids[i] = strconv.FormatInt(id, 10)
	}
	return col + " IN (" + strings.Join(ids, ", ") + ")"
}

// id is a number as an SQL literal.
func id(n int64) string { return strconv.FormatInt(n, 10) }

// idText is a number as an SQL text literal, for the journal's text ids.
func idText(n int64) string { return "'" + strconv.FormatInt(n, 10) + "'" }

// word is a checked word as an SQL text literal.
func word(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// free is text a person typed as an SQL literal: written in hex, so no
// character of it is ever read as SQL.
func (q *query) free(s string) string {
	h := hex.EncodeToString([]byte(s))
	if q.pg {
		// convert_from answers in the collation C, whose LOWER knows ASCII only
		return `(convert_from(decode('` + h + `', 'hex'), 'UTF8') COLLATE "default")`
	}
	return "CAST(X'" + h + "' AS TEXT)"
}

// text casts an integer id column to text, to compare with the journal.
func (q *query) text(col string) string { return "CAST(" + col + " AS TEXT)" }

// sum is the sum of an integer expression, 0 for none.
func (q *query) sum(expr string) string {
	return "CAST(COALESCE(SUM(" + expr + "), 0) AS BIGINT)"
}

// count counts the rows a condition holds for.
func (q *query) count(cond string) string {
	return "CAST(COALESCE(SUM(CASE WHEN " + cond + " THEN 1 ELSE 0 END), 0) AS BIGINT)"
}

// max is the largest value of an integer expression, 0 for none.
func (q *query) max(expr string) string {
	return "CAST(COALESCE(MAX(" + expr + "), 0) AS BIGINT)"
}

// ms is the milliseconds from a to b, two time expressions.
func (q *query) ms(a, b string) string {
	if q.pg {
		return "CAST(ROUND(EXTRACT(EPOCH FROM (" + b + ") - (" + a + ")) * 1000) AS BIGINT)"
	}
	return "CAST(ROUND((julianday(" + b + ") - julianday(" + a + ")) * 86400000.0) AS INTEGER)"
}

// epochMS is the time in col as milliseconds since 1970, for sums with
// durations the database holds as numbers.
func (q *query) epochMS(col string) string {
	if q.pg {
		return "CAST(ROUND(EXTRACT(EPOCH FROM " + col + ") * 1000) AS BIGINT)"
	}
	return "CAST(ROUND((julianday(" + col + ") - 2440587.5) * 86400000.0) AS INTEGER)"
}

// greatest and least of two time expressions.
func (q *query) greatest(a, b string) string {
	if q.pg {
		return "GREATEST(" + a + ", " + b + ")"
	}
	return "MAX(" + a + ", " + b + ")"
}

func (q *query) least(a, b string) string {
	if q.pg {
		return "LEAST(" + a + ", " + b + ")"
	}
	return "MIN(" + a + ", " + b + ")"
}

// json is the text of a member of a JSON object in a text column.
func (q *query) json(col, key string) string {
	if q.pg {
		return "(" + col + "::jsonb ->> " + word(key) + ")"
	}
	return "json_extract(" + col + ", " + word("$."+key) + ")"
}

// quarter is the quarter hour in UTC of the time in col, as text:
// "2026-12-07T09:2" for 09:30 to 09:45. Every time zone is a whole number
// of quarter hours off UTC, so a report groups by quarter hour in the
// database and turns each into the reader's hour, day or weekday in Go
// (localQuarter), which follows summer time exactly.
func (q *query) quarter(col string) string {
	if q.pg {
		return "(to_char(" + col + " AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24') || ':' || " +
			"CAST(CAST(FLOOR(EXTRACT(MINUTE FROM " + col + " AT TIME ZONE 'UTC') / 15) AS INTEGER) AS TEXT))"
	}
	return "(substr(" + col + ", 1, 13) || ':' || (CAST(substr(" + col + ", 15, 2) AS INTEGER) / 15))"
}

// localDay is the reader's day of the time in col, as "2026-12-07": a
// CASE over the midnights of the period, which follow summer time. It
// suits reports that group by day and by something else, where quarter
// hours would make too many groups.
func (q *query) localDay(col string) string {
	if !q.p.FromDay.Before(q.p.ToDay) {
		return word(q.p.ToDay.Format("2006-01-02"))
	}
	var b strings.Builder
	b.WriteString("(CASE")
	for d := q.p.FromDay; d.Before(q.p.ToDay); d = d.AddDate(0, 0, 1) {
		fmt.Fprintf(&b, " WHEN %s < %s THEN '%s'", col, q.ts(d.AddDate(0, 0, 1)), d.Format("2006-01-02"))
	}
	fmt.Fprintf(&b, " ELSE '%s' END)", q.p.ToDay.Format("2006-01-02"))
	return b.String()
}

// HelpLine stands in a phone number column for the number of a call to a
// help line (decision P86). The journal keeps no number for such a call
// (calling.writeCall); a report says so instead of showing an empty cell.
// It reads as a word of the reader's language, "Help line".
const HelpLine = "help_line"

// calledNumber is the number the call in table alias c was made to, as a
// report may show it. Every column that holds a called number uses it.
func calledNumber(c string) string {
	return "CASE WHEN " + c + ".help_line = 1 THEN '" + HelpLine + "' ELSE " + c + ".to_number END"
}

// localQuarter is the start of a quarter hour quarter wrote, in the
// reader's time zone.
func (q *query) localQuarter(s string) time.Time {
	date, part, _ := strings.Cut(s, ":")
	t, err := time.Parse("2006-01-02T15", date)
	if err != nil {
		return time.Time{}
	}
	n, _ := strconv.Atoi(part)
	return t.Add(time.Duration(n) * 15 * time.Minute).In(q.p.Location)
}

// periodOf is the period label of a local time for group_by.
func periodOf(t time.Time, groupBy string) string {
	if groupBy == "hour" {
		return t.Format("2006-01-02 15") + ":00"
	}
	return periodLabel(t.Format("2006-01-02"), groupBy)
}

// relabel turns rows grouped by quarter hour (column "quarter") into rows
// grouped by what label makes of the local time, and the other keys.
func (q *query) relabel(def *Definition, rows []Row, label func(time.Time) Row, keys ...string) []Row {
	return foldBy(def, rows, func(r Row) (string, Row) {
		set := label(q.localQuarter(str(r, "quarter")))
		k := []string{}
		for _, name := range slices.Sorted(maps.Keys(set)) {
			k = append(k, fmt.Sprint(set[name]))
		}
		for _, key := range keys {
			k = append(k, str(r, key))
			set[key] = r[key]
		}
		return strings.Join(k, "\x00"), set
	})
}

// readRows runs a query and reads its rows, each column by its name.
func (q *query) readRows(sqlText string) ([]Row, error) {
	rows, err := q.db.Query(q.ctx, sqlText)
	if err != nil {
		return nil, fmt.Errorf("reports %s: %w", q.def.ID, err)
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	types := map[string]ColumnType{}
	for _, c := range q.def.Columns {
		types[c.Key] = c.Type
	}
	var out []Row
	for rows.Next() {
		vals := make([]any, len(names))
		ptrs := make([]any, len(names))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := Row{}
		for i, n := range names {
			r[n] = normalize(vals[i], types[n])
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// readCount runs a query that answers one number.
func (q *query) readCount(sqlText string) (int, error) {
	var n int64
	if err := q.db.QueryRow(q.ctx, sqlText).Scan(&n); err != nil {
		if err == sql.ErrNoRows {
			return 0, nil
		}
		return 0, fmt.Errorf("reports %s: %w", q.def.ID, err)
	}
	return int(n), nil
}

// listPage reads one page of a list report in one query: with, the
// columns, the FROM and WHERE part and the order. The count of all rows
// and the largest value of each column in maxOf ("wait_ms=va.wait_ms",
// the column and its expression) come from window functions over every
// row, so the WITH clause runs once.
func (q *query) listPage(with, columns, from, order string, maxOf ...string) ([]Row, int, error) {
	extra := ", COUNT(*) OVER () AS row_total"
	for _, m := range maxOf {
		key, expr, _ := strings.Cut(m, "=")
		extra += ", MAX(" + expr + ") OVER () AS max__" + key
	}
	rows, err := q.readRows(with + ` SELECT ` + columns + extra + from + ` ORDER BY ` + order + q.page())
	if err != nil {
		return nil, 0, err
	}
	if len(rows) == 0 {
		if q.offset == 0 {
			return rows, 0, nil
		}
		n, err := q.readCount(with + ` SELECT COUNT(*)` + from)
		return rows, n, err
	}
	return rows, int(num(rows[0], "row_total")), nil
}

// page is the LIMIT and OFFSET of a list report.
func (q *query) page() string { return fmt.Sprintf(" LIMIT %d OFFSET %d", q.limit, q.offset) }

// normalize turns a value the driver read into the row's form: int64,
// float64, string or nil, by the column's type.
func normalize(v any, t ColumnType) any {
	switch x := v.(type) {
	case nil:
		return nil
	case []byte:
		v = string(x)
	case time.Time:
		v = httpx.ISOTime(x.UTC())
	case int32:
		v = int64(x)
	case int:
		v = int64(x)
	case float32:
		v = float64(x)
	}
	switch t {
	case TypeCount, TypeDurationMS, TypeHour, TypeWeekday, TypeSeconds, TypeMinutes:
		return asInt(v)
	case TypePercent, TypeScore:
		return asFloat(v)
	case TypeText, TypeWord, TypeNumber, TypePeriod, TypeTime:
		switch x := v.(type) {
		case string:
			if t == TypeTime {
				return normalTime(x)
			}
			return x
		case int64:
			return strconv.FormatInt(x, 10)
		case float64:
			return strconv.FormatFloat(x, 'f', -1, 64)
		}
	}
	return v
}

// normalTime writes a time read from SQLite in the API's form.
func normalTime(s string) string {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return httpx.ISOTime(t.UTC())
	}
	return s
}

func asInt(v any) any {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(math.Round(x))
	case string:
		if n, err := strconv.ParseInt(x, 10, 64); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return int64(math.Round(f))
		}
	case bool:
		if x {
			return int64(1)
		}
		return int64(0)
	}
	return nil
}

func asFloat(v any) any {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return f
		}
	}
	return nil
}

// num reads a number of a row, 0 for none.
func num(r Row, key string) float64 {
	switch x := r[key].(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	}
	return 0
}

// str reads a text of a row.
func str(r Row, key string) string {
	if s, ok := r[key].(string); ok {
		return s
	}
	return ""
}

// percent is part of whole in percent with one decimal, nil when whole
// is 0.
func percent(part, whole float64) any {
	if whole <= 0 {
		return nil
	}
	return math.Round(part/whole*1000) / 10
}

// avg is sum divided by n, rounded to a whole number, nil when n is 0.
func avg(sum, n float64) any {
	if n <= 0 {
		return nil
	}
	return int64(math.Round(sum / n))
}

// derivePercent and deriveAvg make Derive functions from column keys.
func derivePercent(part, whole string) func(Row) any {
	return func(r Row) any { return percent(num(r, part), num(r, whole)) }
}

func deriveAvg(sum, n string) func(Row) any {
	return func(r Row) any { return avg(num(r, sum), num(r, n)) }
}
