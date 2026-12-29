package schedules

import (
	"testing"
	"time"
)

// A yearly run begins and ends on the dates it was saved with, whatever 29
// February does to the days in between.
func TestAYearlyRunKeepsItsDatesInEveryYear(t *testing.T) {
	for _, tc := range []struct {
		name, date, end string
		// the first and last day in a year, and the days before and after
		year        int
		first, last string
	}{
		{"saved in a leap year", "2028-02-20", "2028-03-02", 2027, "2027-02-20", "2027-03-02"},
		{"saved before a leap year", "2026-02-20", "2026-03-02", 2028, "2028-02-20", "2028-03-02"},
		{"over New Year into a leap year", "2026-12-20", "2027-03-05", 2027, "2027-12-20", "2028-03-05"},
		{"over New Year out of a leap year", "2027-12-20", "2028-03-05", 2028, "2028-12-20", "2029-03-05"},
		{"a whole year", "2028-01-01", "2028-12-31", 2027, "2027-01-01", "2027-12-31"},
		{"29 February alone", "2028-02-29", "", 2027, "2027-03-01", "2027-03-01"},
		{"29 February alone, a leap year", "2028-02-29", "", 2032, "2032-02-29", "2032-02-29"},
		{"up to 29 February", "2028-02-25", "2028-02-29", 2027, "2027-02-25", "2027-02-28"},
		{"up to 29 February, a leap year", "2028-02-25", "2028-02-29", 2032, "2032-02-25", "2032-02-29"},
		{"from 29 February", "2028-02-29", "2028-03-03", 2027, "2027-03-01", "2027-03-03"},
		{"over New Year up to 29 February", "2027-12-24", "2028-02-29", 2028, "2028-12-24", "2029-02-28"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, ok := runOf(tc.date, tc.end, true)
			if !ok {
				t.Fatal("the dates do not read")
			}
			got := r.in(tc.year)
			if f, l := got.start.Format(dateLayout), got.end.Format(dateLayout); f != tc.first || l != tc.last {
				t.Errorf("from %s to %s, want %s to %s", f, l, tc.first, tc.last)
			}
			h := Holiday{Name: "h", Date: tc.date, EndDate: tc.end, Yearly: true}
			first, _ := time.Parse(dateLayout, tc.first)
			last, _ := time.Parse(dateLayout, tc.last)
			if !h.onDay(first) || !h.onDay(last) {
				t.Errorf("the holiday is not on its first or last day")
			}
			if tc.name != "a whole year" && (h.onDay(first.AddDate(0, 0, -1)) || h.onDay(last.AddDate(0, 0, 1))) {
				t.Errorf("the holiday is on the day before or after it")
			}
		})
	}
}
