package reports

import (
	"fmt"
	"time"
)

// The labels of a period bucket: "2026-12-07 09:00" for an hour,
// "2026-12-07" for a day, "2026-W50" for an ISO week, "2026-12" for a
// month, all in the reader's time zone.

// periodLabel turns a bucket the database wrote ("2026-12-07 09" or
// "2026-12-07") into the label of group_by.
func periodLabel(bucket, groupBy string) string {
	switch groupBy {
	case "hour":
		if len(bucket) == 13 {
			return bucket + ":00"
		}
		return bucket
	case "week":
		t, err := time.Parse("2006-01-02", bucket)
		if err != nil {
			return bucket
		}
		y, w := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", y, w)
	case "month":
		if len(bucket) >= 7 {
			return bucket[:7]
		}
	}
	return bucket
}

// periodLabels lists every label of the period in order.
func periodLabels(p Params) []string {
	var out []string
	seen := map[string]bool{}
	for d := p.FromDay; !d.After(p.ToDay); d = d.AddDate(0, 0, 1) {
		if p.GroupBy == "hour" {
			for h := 0; h < 24; h++ {
				t := time.Date(d.Year(), d.Month(), d.Day(), h, 0, 0, 0, p.Location)
				if t.Hour() != h {
					continue // an hour the clock skips
				}
				l := t.Format("2006-01-02 15") + ":00"
				if !seen[l] && t.Before(p.To()) && t.Add(time.Hour).After(p.From()) {
					seen[l] = true
					out = append(out, l)
				}
			}
			continue
		}
		l := periodLabel(d.Format("2006-01-02"), p.GroupBy)
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

// fillPeriods adds a zero row for every label of the period a report
// lacks.
func fillPeriods(def *Definition, q *query, rows []Row) []Row {
	have := map[string]bool{}
	for _, r := range rows {
		have[str(r, "period")] = true
	}
	for _, l := range periodLabels(q.p) {
		if !have[l] {
			rows = append(rows, zeroRow(def, Row{"period": l}))
		}
	}
	return rows
}
