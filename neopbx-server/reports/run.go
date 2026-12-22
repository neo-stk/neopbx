package reports

import (
	"context"
	"sort"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Result is a report's answer: one page of rows, how many rows there are
// and the totals over all of them.
type Result struct {
	Def    *Definition
	Params Params
	Rows   []Row
	Total  int
	// Totals holds a value for each summed, largest and derived column,
	// nil for the others; nil for a report without totals.
	Totals Row
}

// MaxGroups bounds the rows of a group report.
const MaxGroups = 20000

// ExportMax is the most rows a CSV export or mail holds.
const ExportMax = 100_000

// PDFMax is the most rows a PDF holds: a PDF of 100,000 rows takes more
// than a minute and gigabytes of memory to write. The PDF says how many
// rows it shows of how many. A variable so tests can lower it.
var PDFMax = 5_000

// MaxRows is the most rows an export or a mail holds in a format.
func MaxRows(format string) int {
	if format == FormatPDF {
		return PDFMax
	}
	return ExportMax
}

// Run runs a report for the departments scope reaches and answers the
// rows from offset, at most limit of them.
func Run(ctx context.Context, db *store.DB, def *Definition, p Params, scope access.Scope, limit, offset int, now time.Time) (*Result, error) {
	def = def.grouped(p.GroupBy)
	q := &query{ctx: ctx, db: db, pg: db.IsPostgres(), def: def, p: p, scope: scope, limit: limit, offset: offset, now: now}
	res := &Result{Def: def, Params: p}
	if def.List {
		rows, total, err := def.rows(q)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			derive(def, r)
		}
		res.Rows, res.Total = visible(def, rows), total
		if t := listTotals(def, rows); t != nil {
			res.Totals = t
		} else if def.totals != nil {
			t, err := def.totals(q)
			if err != nil {
				return nil, err
			}
			if t != nil {
				derive(def, t)
				res.Totals = totalsOnly(def, t)
			}
		}
		return res, nil
	}
	rows, _, err := def.rows(q)
	if err != nil {
		return nil, err
	}
	if def.fill != nil {
		rows = def.fill(q, rows)
	}
	if len(rows) > MaxGroups {
		rows = rows[:MaxGroups]
	}
	for _, r := range rows {
		derive(def, r)
	}
	if def.sort != nil {
		sort.SliceStable(rows, func(i, j int) bool { return def.sort(rows[i], rows[j]) })
	}
	res.Total = len(rows)
	if hasTotals(def) {
		t := foldRows(def, rows)
		derive(def, t)
		res.Totals = totalsOnly(def, t)
	}
	if offset > len(rows) {
		offset = len(rows)
	}
	end := len(rows)
	if limit >= 0 && offset+limit < end {
		end = offset + limit
	}
	res.Rows = visible(def, rows[offset:end])
	return res, nil
}

// listTotals reads the totals listPage put on the rows of a list: the
// largest value of each AggMax column. nil when it put none.
func listTotals(def *Definition, rows []Row) Row {
	if len(rows) == 0 {
		return nil
	}
	out := Row{}
	found := false
	for _, c := range def.Columns {
		if c.Hidden {
			continue
		}
		out[c.Key] = nil
		if v, ok := rows[0]["max__"+c.Key]; ok && c.Agg == AggMax {
			out[c.Key] = asInt(normalize(v, c.Type))
			found = true
		}
	}
	if !found {
		return nil
	}
	return out
}

// empty reports whether nothing happened in the period: no rows, or every
// number of the report 0.
func (r *Result) empty() bool {
	if r.Total == 0 {
		return true
	}
	if r.Def.List || r.Totals == nil {
		return false
	}
	for _, c := range r.Def.Visible() {
		if (c.Agg == AggSum || c.Agg == AggMax) && num(r.Totals, c.Key) != 0 {
			return false
		}
	}
	return true
}

func hasTotals(def *Definition) bool {
	for _, c := range def.Columns {
		if c.Agg != AggNone && !c.Hidden {
			return true
		}
	}
	return false
}

// derive computes the derived columns of a row.
func derive(def *Definition, r Row) {
	for _, c := range def.Columns {
		if c.Agg == AggDerived && c.Derive != nil {
			r[c.Key] = c.Derive(r)
		}
	}
}

// visible keeps the columns the answer holds, each column present.
func visible(def *Definition, rows []Row) []Row {
	out := make([]Row, len(rows))
	for i, r := range rows {
		v := Row{}
		for _, c := range def.Columns {
			if !c.Hidden {
				v[c.Key] = r[c.Key]
			}
		}
		out[i] = v
	}
	return out
}

// totalsOnly keeps the totals of the visible columns that have one.
func totalsOnly(def *Definition, t Row) Row {
	out := Row{}
	for _, c := range def.Columns {
		if c.Hidden {
			continue
		}
		if c.Agg == AggNone {
			out[c.Key] = nil
			continue
		}
		out[c.Key] = t[c.Key]
	}
	return out
}

// foldRows combines rows into one by each column's Agg; text columns take
// the first row's value.
func foldRows(def *Definition, rows []Row) Row {
	out := Row{}
	for _, c := range def.Columns {
		switch c.Agg {
		case AggSum:
			var s float64
			isFloat := false
			for _, r := range rows {
				if _, ok := r[c.Key].(float64); ok {
					isFloat = true
				}
				s += num(r, c.Key)
			}
			if isFloat || c.Type == TypePercent {
				out[c.Key] = s
			} else {
				out[c.Key] = int64(s)
			}
		case AggMax:
			var m int64
			for _, r := range rows {
				if v := int64(num(r, c.Key)); v > m {
					m = v
				}
			}
			out[c.Key] = m
		case AggNone:
			if len(rows) > 0 {
				out[c.Key] = rows[0][c.Key]
			}
		}
	}
	return out
}

// foldBy folds rows that share a key into one, keeping the order in
// which each key first appears. key returns the new values of the key
// columns, which it sets on the folded row.
func foldBy(def *Definition, rows []Row, key func(Row) (string, Row)) []Row {
	groups := map[string][]Row{}
	keys := map[string]Row{}
	var order []string
	for _, r := range rows {
		k, set := key(r)
		if _, ok := groups[k]; !ok {
			order = append(order, k)
			keys[k] = set
		}
		groups[k] = append(groups[k], r)
	}
	out := make([]Row, 0, len(order))
	for _, k := range order {
		f := foldRows(def, groups[k])
		for kk, v := range keys[k] {
			f[kk] = v
		}
		out = append(out, f)
	}
	return out
}

// zeroRow is a row with zero in every summed and largest column and the
// given key values.
func zeroRow(def *Definition, keys Row) Row {
	r := Row{}
	for _, c := range def.Columns {
		if c.Agg == AggSum || c.Agg == AggMax {
			if c.Type == TypePercent {
				r[c.Key] = 0.0
			} else {
				r[c.Key] = int64(0)
			}
		}
	}
	for k, v := range keys {
		r[k] = v
	}
	return r
}
