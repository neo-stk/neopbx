package reports

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/access"
	"github.com/neo-stk/neopbx/neopbx-server/console/store/storetest"
	"github.com/neo-stk/neopbx/neopbx-server/numbering"
)

func TestACallThatEndsWhenAnotherStartsDoesNotOverlapIt(t *testing.T) {
	at := func(s int) time.Time { return time.Date(2026, 12, 7, 9, 0, s, 0, time.UTC) }
	list := []span{{at(0), at(10)}, {at(10), at(20)}, {at(15), at(30)}}
	if got := peak(list); got != 2 {
		t.Errorf("peak %d, want 2: the first call ends when the second starts, the third overlaps the second", got)
	}
	if got := peak([]span{{at(0), at(10)}, {at(10), at(20)}}); got != 1 {
		t.Errorf("two calls end to end: peak %d, want 1", got)
	}
}

func TestDestinationClasses(t *testing.T) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ prefix, direction, want string }{
		{"+493023125", "outbound", "national"},
		{"+4915", "outbound", "mobile"},
		{"+4917", "outbound", "mobile"},
		{"+49900", "outbound", "special"},
		{"+44207946", "outbound", "international"},
		{"112", "emergency", "emergency"},
		{"0301", "outbound", "other"},
	} {
		if got := destinationClass(plan, c.prefix, c.direction); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.prefix, c.direction, got, c.want)
		}
	}
}

func TestParseChecksTheParameters(t *testing.T) {
	def, _ := Get("queue_sla")
	now := time.Date(2026, 12, 7, 23, 30, 0, 0, time.UTC)
	berlin, _ := time.LoadLocation("Europe/Berlin")
	parse := func(vals map[string]string) (Params, error) {
		return Parse(def, func(k string) string { return vals[k] }, now, berlin)
	}
	p, err := parse(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	// 23:30 UTC is already the 8th in Berlin: the last seven days end there.
	if got := p.ToDay.Format("2006-01-02"); got != "2026-12-08" {
		t.Errorf("default last day %s", got)
	}
	if got := p.FromDay.Format("2006-01-02"); got != "2026-12-02" {
		t.Errorf("default first day %s", got)
	}
	if !p.From().Equal(time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("the period starts at %s", p.From())
	}
	for _, c := range []struct {
		vals  map[string]string
		param Param
		code  string
	}{
		{map[string]string{"from": "2026-12-08", "to": "2026-12-01"}, ParamTo, "period_invalid"},
		{map[string]string{"from": "2025-01-01", "to": "2026-12-01"}, ParamTo, "period_too_long"},
		{map[string]string{"from": "07.12.2026"}, ParamFrom, "period_invalid"},
		{map[string]string{"time_zone": "Mars/Olympus"}, ParamTimeZone, "time_zone_invalid"},
		{map[string]string{"queue_id": "x"}, ParamQueue, "report_filter_invalid"},
		{map[string]string{"sla_seconds": "0"}, ParamSLASeconds, "report_filter_invalid"},
		{map[string]string{"short_abandon_seconds": "601"}, ParamShortAbandon, "report_filter_invalid"},
	} {
		_, err := parse(c.vals)
		var pe *ParamError
		if !errors.As(err, &pe) || pe.Param != c.param || pe.Code != c.code {
			t.Errorf("%v: %v, want %s %s", c.vals, err, c.param, c.code)
		}
	}
	// A parameter the report does not take is left alone.
	if p, err := parse(map[string]string{"direction": "sideways", "trunk_id": "7"}); err != nil || p.Trunk != 0 {
		t.Errorf("parameters the report does not take: %+v %v", p, err)
	}
	other, _ := Get("calls_by_direction")
	if _, err := Parse(other, func(k string) string { return map[string]string{"direction": "sideways"}[k] }, now, berlin); err != nil {
		t.Errorf("calls_by_direction takes no direction: %v", err)
	}
	byPeriod, _ := Get("calls_by_period")
	if _, err := Parse(byPeriod, func(k string) string { return map[string]string{"group_by": "year"}[k] }, now, berlin); err == nil {
		t.Error("group_by year was taken")
	}
}

// TestHoursFollowTheReadersTimeZone: calls an hour apart in UTC around
// the change to summer time land two hours apart in Berlin, and calls in
// one UTC hour land in two hours in a zone half an hour off.
func TestHoursFollowTheReadersTimeZone(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	for i, at := range []string{"2026-03-29T00:30:00.000Z", "2026-03-29T01:30:00.000Z", "2026-03-29T09:20:00.000Z", "2026-03-29T09:40:00.000Z"} {
		if _, err := db.Exec(ctx, `INSERT INTO calls (id, department_id, direction, started_at, ended_at, outcome) VALUES (?, 1, 'internal', ?, ?, 'answered')`,
			fmt.Sprintf("t%d", i), at, at); err != nil {
			t.Fatal(err)
		}
	}
	def, _ := Get("calls_by_hour")
	hours := func(zone string) map[int64]int64 {
		vals := map[string]string{"from": "2026-03-29", "to": "2026-03-29", "time_zone": zone}
		p, err := Parse(def, func(k string) string { return vals[k] }, time.Now(), time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		res, err := Run(ctx, db, def, p, access.Scope{All: true}, 100, 0, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]int64{}
		for _, r := range res.Rows {
			if n := r["calls"].(int64); n > 0 {
				out[r["hour"].(int64)] = n
			}
		}
		return out
	}
	if got := hours("Europe/Berlin"); fmt.Sprint(got) != "map[1:1 3:1 11:2]" {
		t.Errorf("Berlin: %v, want one call at 1, one at 3 (summer time began at 2), two at 11", got)
	}
	if got := hours("Asia/Kolkata"); fmt.Sprint(got) != "map[6:1 7:1 14:1 15:1]" {
		t.Errorf("Kolkata: %v, want 09:20 UTC at 14 and 09:40 UTC at 15", got)
	}
}

func TestPeriodLabels(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	p := Params{FromDay: time.Date(2026, 3, 29, 0, 0, 0, 0, berlin), ToDay: time.Date(2026, 3, 29, 0, 0, 0, 0, berlin), Location: berlin, GroupBy: "hour"}
	labels := periodLabels(p)
	if len(labels) != 23 {
		t.Errorf("the day summer time starts has %d hours: %v", len(labels), labels)
	}
	for _, l := range labels {
		if l == "2026-03-29 02:00" {
			t.Error("02:00 does not exist that day")
		}
	}
	p = Params{FromDay: time.Date(2026, 11, 28, 0, 0, 0, 0, berlin), ToDay: time.Date(2026, 12, 8, 0, 0, 0, 0, berlin), Location: berlin, GroupBy: "week"}
	if got := strings.Join(periodLabels(p), ","); got != "2026-W48,2026-W49,2026-W50" {
		t.Errorf("weeks: %s", got)
	}
	p.GroupBy = "month"
	if got := strings.Join(periodLabels(p), ","); got != "2026-11,2026-12" {
		t.Errorf("months: %s", got)
	}
}

func TestEveryReportHasColumnsAndAQuery(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range All() {
		if d.rows == nil || len(d.Visible()) == 0 {
			t.Errorf("%s has no query or no columns", d.ID)
		}
		if d.List && d.sort != nil {
			t.Errorf("%s is a list and sorts in Go", d.ID)
		}
		for _, c := range d.Columns {
			if c.Agg == AggDerived && c.Derive == nil {
				t.Errorf("%s.%s is derived without a function", d.ID, c.Key)
			}
		}
		if seen[d.ID] {
			t.Errorf("%s twice", d.ID)
		}
		seen[d.ID] = true
	}
	if len(seen) < 30 {
		t.Errorf("%d reports", len(seen))
	}
}
