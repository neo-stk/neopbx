// Package reports is the report engine: every built-in report of the
// console as a definition (its parameters, its queries for SQLite and
// PostgreSQL, its columns with units, its totals), run over the call
// journal and the other tables of the store. The API, the command line,
// the CSV and PDF exports and the scheduled mails all run reports through
// Run.
//
// A report reads the calls that started in its period. Calls still up
// and the journal entries of dial codes (outcome feature, pickup codes)
// are left out. docs/reports.md describes every report.
package reports

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// ColumnType is the kind of value a column holds, with its unit.
type ColumnType string

// The column types. A duration is whole milliseconds, a percent a number
// from 0 to 100 with one decimal, a time RFC 3339 UTC with milliseconds.
const (
	TypeText       ColumnType = "text"
	TypeCount      ColumnType = "count"
	TypeDurationMS ColumnType = "duration_ms"
	TypePercent    ColumnType = "percent"
	TypeTime       ColumnType = "time"
	TypeNumber     ColumnType = "phone_number"
	TypeHour       ColumnType = "hour"
	TypeWeekday    ColumnType = "weekday"
	TypePeriod     ColumnType = "period"
	TypeSeconds    ColumnType = "seconds"
	TypeMinutes    ColumnType = "minutes"
	// TypeWord is a stable word the console shows in the reader's
	// language, such as a direction or an outcome.
	TypeWord ColumnType = "word"
	// TypeScore is a call quality score (MOS) from 1 to 4.5, or a sentiment
	// score from 1 to 5.
	TypeScore ColumnType = "score"
)

// Agg says how a column's values combine when rows fold into one (weeks
// from days) and into the totals.
type Agg int

// The ways to combine.
const (
	// AggNone keeps the first value and leaves the totals empty.
	AggNone Agg = iota
	AggSum
	AggMax
	// AggDerived is computed from the other columns of the row after
	// folding (Column.Derive).
	AggDerived
)

// Row is one row of a report: column key to value. Numbers are int64 or
// float64, texts string, a missing value nil.
type Row map[string]any

// Column is one column of a report.
type Column struct {
	Key  string
	Type ColumnType
	Agg  Agg
	// Hidden columns feed derived ones and are not answered.
	Hidden bool
	// Groups shows the column only when the report groups by one of these
	// values; empty always.
	Groups []string
	// Derive computes an AggDerived value from the row.
	Derive func(Row) any
}

// Param names a parameter a report takes, as the API's query names it.
type Param string

// The parameters. from and to are days (YYYY-MM-DD) in time_zone; every
// report takes them and time_zone.
const (
	ParamFrom          Param = "from"
	ParamTo            Param = "to"
	ParamTimeZone      Param = "time_zone"
	ParamDepartment    Param = "department_id"
	ParamExtension     Param = "extension_id"
	ParamQueue         Param = "queue_id"
	ParamTrunk         Param = "trunk_id"
	ParamRingGroup     Param = "ring_group_id"
	ParamIVRMenu       Param = "ivr_menu_id"
	ParamDirection     Param = "direction"
	ParamGroupBy       Param = "group_by"
	ParamSLASeconds    Param = "sla_seconds"
	ParamShortAbandon  Param = "short_abandon_seconds"
	ParamAction        Param = "action"
	ParamOutcomeFilter Param = "outcome"
	ParamInboundRule   Param = "inbound_rule_id"
	ParamTag           Param = "tag"
)

// AllParams lists every parameter in the order the console shows them.
var AllParams = []Param{ParamFrom, ParamTo, ParamTimeZone, ParamDepartment, ParamExtension, ParamQueue, ParamTrunk,
	ParamInboundRule, ParamRingGroup, ParamIVRMenu, ParamDirection, ParamOutcomeFilter, ParamTag, ParamGroupBy, ParamSLASeconds, ParamShortAbandon, ParamAction}

// Definition is one report.
type Definition struct {
	// ID is the report's stable name ("calls_by_extension").
	ID string
	// Group sorts the reports in the console: calls, queues, agents,
	// groups, trunks, system.
	Group string
	// Params are the parameters it takes besides from, to and time_zone.
	Params []Param
	// GroupBy are the values group_by takes, the first the default.
	GroupBy []string
	// Columns in order.
	Columns []Column
	// List is set for a report of one row per record (an abandoned call,
	// an audit entry); it pages in the database. Other reports answer one
	// row per group.
	List bool
	// OneZone is set for a report whose days are the server's for every
	// reader, whatever time zone is asked for.
	OneZone bool
	// Permission is the permission whose departments the report reads;
	// "" is report.view. The route needs report.view and this one.
	Permission string
	// Rows reads the report: every row for a group report, one page and
	// the count for a list.
	rows func(q *query) ([]Row, int, error)
	// totals reads the totals of a list report over every row.
	totals func(q *query) (Row, error)
	// Sort orders the rows of a group report; nil keeps the database's
	// order.
	sort func(a, b Row) bool
	// fill adds the rows a group report shows with zeros (every hour of the
	// day, every day of the period).
	fill func(q *query, rows []Row) []Row
}

// ScopePermission is the permission whose departments the report reads.
func (d *Definition) ScopePermission() string {
	if d.Permission != "" {
		return d.Permission
	}
	return "report.view"
}

// Takes reports whether the report takes a parameter.
func (d *Definition) Takes(p Param) bool {
	switch p {
	case ParamFrom, ParamTo, ParamTimeZone:
		return true
	case ParamGroupBy:
		return len(d.GroupBy) > 0
	}
	for _, x := range d.Params {
		if x == p {
			return true
		}
	}
	return false
}

// grouped is the report as it answers when it groups by a value: without
// the columns that belong to another grouping.
func (d *Definition) grouped(by string) *Definition {
	out := *d
	out.Columns = nil
	for _, c := range d.Columns {
		if len(c.Groups) == 0 || contains(c.Groups, by) {
			out.Columns = append(out.Columns, c)
		}
	}
	return &out
}

// Visible are the columns the answer holds.
func (d *Definition) Visible() []Column {
	out := make([]Column, 0, len(d.Columns))
	for _, c := range d.Columns {
		if !c.Hidden {
			out = append(out, c)
		}
	}
	return out
}

var registry = map[string]*Definition{}
var order []string

func register(d *Definition) {
	if _, dup := registry[d.ID]; dup {
		panic("reports: " + d.ID + " is defined twice")
	}
	registry[d.ID] = d
	order = append(order, d.ID)
}

// Get returns a report by its id.
func Get(id string) (*Definition, bool) {
	d, ok := registry[id]
	return d, ok
}

// All returns every report in the console's order: by group, then as
// defined.
func All() []*Definition {
	groups := map[string]int{"calls": 0, "queues": 1, "agents": 2, "groups": 3, "trunks": 4, "system": 5}
	out := make([]*Definition, 0, len(order))
	for _, id := range order {
		out = append(out, registry[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return groups[out[i].Group] < groups[out[j].Group] })
	return out
}

// Params are the parsed parameters of one run.
type Params struct {
	// From and To are the first and the last day (inclusive) in Location.
	FromDay, ToDay time.Time
	// start and end narrow the days to a stretch within them, the hours of
	// an hourly schedule (Within); zero for whole days. A call counts in the
	// stretch it ended in, in whole days on the day it started.
	start, end  time.Time
	Location    *time.Location
	Department  int64
	Extension   int64
	Queue       int64
	Trunk       int64
	InboundRule int64
	RingGroup   int64
	IVRMenu     int64
	Direction   string
	Outcome     string
	// Tag keeps the calls a call flow gave this tag, without case.
	Tag          string
	GroupBy      string
	SLASeconds   int
	ShortAbandon int
	Action       string
}

// From is the period's first instant, To the instant after its end.
func (p Params) From() time.Time {
	if !p.start.IsZero() {
		return p.start
	}
	return p.FromDay
}

// To is the first instant after the period.
func (p Params) To() time.Time {
	if !p.end.IsZero() {
		return p.end
	}
	return p.ToDay.AddDate(0, 0, 1)
}

// Within is p for the stretch from start to end only, with the calls that
// ended in it: one that began before is in no stretch's report otherwise,
// because it was still up when that one was made (#2759).
func (p Params) Within(start, end time.Time) Params {
	p.start, p.end = start.In(p.Location), end.In(p.Location)
	p.FromDay, p.ToDay = day(p.start), day(p.end.Add(-time.Nanosecond))
	return p
}

// byEnd reports whether calls count in the period they ended in.
func (p Params) byEnd() bool { return !p.start.IsZero() }

// MaxDays is the longest period a report covers.
const MaxDays = 400

// DefaultDays is the period a report covers when it names none: the last
// seven days with today.
const DefaultDays = 7

// maxTag is the longest tag a report filters by, in bytes.
const maxTag = 400

// ParamError is a parameter that does not read. Param names it, Code is
// the answer's code.
type ParamError struct {
	Param Param
	Code  string
}

func (e *ParamError) Error() string { return fmt.Sprintf("reports: parameter %s: %s", e.Param, e.Code) }

// Directions a report filters by.
var Directions = []string{"internal", "inbound", "outbound", "emergency"}

// Outcomes a report filters by: the classes of calls.go.
var Outcomes = []string{"answered", "missed", "abandoned", "failed"}

// Parse reads the parameters of def from values (the API's query, a
// schedule's saved parameters). get returns "" for a missing value. now and
// loc fill the defaults: the time zone and the last DefaultDays days.
func Parse(def *Definition, get func(string) string, now time.Time, loc *time.Location) (Params, error) {
	p := Params{Location: loc}
	if tz := strings.TrimSpace(get(string(ParamTimeZone))); tz != "" {
		l, err := LoadLocation(tz)
		if err != nil {
			return p, &ParamError{ParamTimeZone, "time_zone_invalid"}
		}
		p.Location = l
	}
	if p.Location == nil {
		p.Location = time.UTC
	}
	if def.OneZone {
		p.Location = serverzone.Location()
	}
	today := day(now.In(p.Location))
	p.ToDay = today
	p.FromDay = today.AddDate(0, 0, -(DefaultDays - 1))
	for _, f := range []struct {
		name Param
		to   *time.Time
	}{{ParamFrom, &p.FromDay}, {ParamTo, &p.ToDay}} {
		v := strings.TrimSpace(get(string(f.name)))
		if v == "" {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02", v, p.Location)
		if err != nil {
			return p, &ParamError{f.name, "period_invalid"}
		}
		*f.to = t
	}
	if get(string(ParamFrom)) == "" && get(string(ParamTo)) != "" {
		p.FromDay = p.ToDay.AddDate(0, 0, -(DefaultDays - 1))
	}
	if p.ToDay.Before(p.FromDay) {
		return p, &ParamError{ParamTo, "period_invalid"}
	}
	if p.ToDay.Sub(p.FromDay) > (MaxDays-1)*24*time.Hour+2*time.Hour {
		return p, &ParamError{ParamTo, "period_too_long"}
	}
	ids := []struct {
		name Param
		to   *int64
	}{{ParamDepartment, &p.Department}, {ParamExtension, &p.Extension}, {ParamQueue, &p.Queue}, {ParamTrunk, &p.Trunk},
		{ParamInboundRule, &p.InboundRule}, {ParamRingGroup, &p.RingGroup}, {ParamIVRMenu, &p.IVRMenu}}
	for _, f := range ids {
		v := strings.TrimSpace(get(string(f.name)))
		if v == "" || !def.Takes(f.name) {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return p, &ParamError{f.name, "report_filter_invalid"}
		}
		*f.to = n
	}
	if v := strings.TrimSpace(get(string(ParamDirection))); v != "" && def.Takes(ParamDirection) {
		if !contains(Directions, v) {
			return p, &ParamError{ParamDirection, "report_filter_invalid"}
		}
		p.Direction = v
	}
	if v := strings.TrimSpace(get(string(ParamOutcomeFilter))); v != "" && def.Takes(ParamOutcomeFilter) {
		if !contains(Outcomes, v) {
			return p, &ParamError{ParamOutcomeFilter, "report_filter_invalid"}
		}
		p.Outcome = v
	}
	if v := strings.TrimSpace(get(string(ParamTag))); v != "" && def.Takes(ParamTag) {
		if len(v) > maxTag || !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
			return p, &ParamError{ParamTag, "report_filter_invalid"}
		}
		p.Tag = v
	}
	if len(def.GroupBy) > 0 {
		p.GroupBy = def.GroupBy[0]
		if v := strings.TrimSpace(get(string(ParamGroupBy))); v != "" {
			if !contains(def.GroupBy, v) {
				return p, &ParamError{ParamGroupBy, "report_filter_invalid"}
			}
			p.GroupBy = v
		}
	}
	ints := []struct {
		name     Param
		to       *int
		min, max int
	}{{ParamSLASeconds, &p.SLASeconds, 1, 3600}, {ParamShortAbandon, &p.ShortAbandon, 0, 600}}
	for _, f := range ints {
		v := strings.TrimSpace(get(string(f.name)))
		if v == "" || !def.Takes(f.name) {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < f.min || n > f.max {
			return p, &ParamError{f.name, "report_filter_invalid"}
		}
		*f.to = n
	}
	if v := strings.TrimSpace(get(string(ParamAction))); v != "" && def.Takes(ParamAction) {
		if len(v) > 64 || strings.Trim(v, "abcdefghijklmnopqrstuvwxyz0123456789._") != "" {
			return p, &ParamError{ParamAction, "report_filter_invalid"}
		}
		p.Action = v
	}
	return p, nil
}

// Values writes the parameters back as the API's query names them, only
// those set, for a schedule and an audit entry.
func (p Params) Values(def *Definition) map[string]string {
	out := map[string]string{}
	set := func(k Param, v string) {
		if v != "" && def.Takes(k) {
			out[string(k)] = v
		}
	}
	id := func(n int64) string {
		if n == 0 {
			return ""
		}
		return strconv.FormatInt(n, 10)
	}
	set(ParamDepartment, id(p.Department))
	set(ParamExtension, id(p.Extension))
	set(ParamQueue, id(p.Queue))
	set(ParamTrunk, id(p.Trunk))
	set(ParamInboundRule, id(p.InboundRule))
	set(ParamRingGroup, id(p.RingGroup))
	set(ParamIVRMenu, id(p.IVRMenu))
	set(ParamDirection, p.Direction)
	set(ParamOutcomeFilter, p.Outcome)
	set(ParamTag, p.Tag)
	if len(def.GroupBy) > 0 {
		set(ParamGroupBy, p.GroupBy)
	}
	if p.SLASeconds > 0 {
		set(ParamSLASeconds, strconv.Itoa(p.SLASeconds))
	}
	if p.ShortAbandon > 0 {
		set(ParamShortAbandon, strconv.Itoa(p.ShortAbandon))
	}
	set(ParamAction, p.Action)
	return out
}

// LoadLocation reads an IANA time zone name; "UTC" and "Local" are not
// accepted as names a person picked except UTC.
func LoadLocation(name string) (*time.Location, error) {
	if name == "" || name == "Local" || strings.ContainsAny(name, " \\") || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
		return nil, errors.New("reports: no time zone")
	}
	return time.LoadLocation(name)
}

func day(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
