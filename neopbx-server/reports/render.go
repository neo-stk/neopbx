package reports

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
	"github.com/neodeskapp/neopbx/neopbx-server/pdfdoc"
)

// Texts writes a report for people in one language: the report's name,
// its columns, its words. T is a text of the language files
// (server.reports.*) in that language, H formats numbers, dates and
// durations for the reader.
type Texts struct {
	T    func(key string, vars i18n.Vars) string
	H    humanize.Reader
	Lang string
	RTL  bool
}

// Name is the report's name.
func (x Texts) Name(def *Definition) string { return x.T("server.reports.def."+def.ID, nil) }

// Group is the name of a group of reports.
func (x Texts) Group(group string) string { return x.T("server.reports.group."+group, nil) }

// Column is a column's name.
func (x Texts) Column(c Column) string { return x.T("server.reports.col."+c.Key, nil) }

// Param is a parameter's name.
func (x Texts) Param(p Param) string { return x.T("server.reports.param."+string(p), nil) }

// Word is a stable word of the reports in the language, the word itself
// when the files have none.
func (x Texts) Word(w string) string {
	if w == "" {
		return ""
	}
	key := "server.reports.word." + w
	if t := x.T(key, nil); t != key {
		return t
	}
	return w
}

// PeopleColumns are the columns a person reads: every visible column but
// the ids, which only programs use.
func PeopleColumns(def *Definition) []Column {
	var out []Column
	for _, c := range def.Visible() {
		if c.Key == "call_id" || strings.HasSuffix(c.Key, "_id") {
			continue
		}
		out = append(out, c)
	}
	return out
}

// Value writes a value of a column for a person.
func (x Texts) Value(c Column, v any) string {
	if v == nil {
		return ""
	}
	switch c.Type {
	case TypeCount, TypeSeconds, TypeMinutes:
		return x.H.Int(int64(toFloat(v)))
	case TypeDurationMS:
		// To the nearest second, as the console and CSV round it
		return x.H.Clock(time.Duration(math.Round(toFloat(v)/1000)) * time.Second)
	case TypePercent:
		return x.H.Percent(toFloat(v), 1)
	case TypeHour:
		h := int(toFloat(v))
		return x.H.Time(time.Date(2000, 1, 1, h, 0, 0, 0, x.H.Zone()))
	case TypeWeekday:
		return x.T("server.reports.weekday_"+strconv.Itoa(int(toFloat(v))), nil)
	case TypeTime:
		t, err := time.Parse(time.RFC3339Nano, fmt.Sprint(v))
		if err != nil {
			return fmt.Sprint(v)
		}
		return x.H.DateTime(t)
	case TypeScore:
		return x.H.Number(toFloat(v), 1)
	case TypeWord:
		return x.Word(fmt.Sprint(v))
	case TypeNumber:
		if v == HelpLine {
			return x.Word(HelpLine)
		}
	}
	return fmt.Sprint(v)
}

// csvValue writes a value for a spreadsheet: plain numbers, durations in
// seconds, percents with one decimal, times in RFC 3339 with the reader's
// offset.
func (x Texts) csvValue(c Column, v any) string {
	if v == nil {
		return ""
	}
	switch c.Type {
	case TypeCount, TypeSeconds, TypeMinutes, TypeHour, TypeWeekday:
		return strconv.FormatInt(int64(toFloat(v)), 10)
	case TypeDurationMS:
		return strconv.FormatInt(int64(math.Round(toFloat(v)/1000)), 10)
	case TypePercent, TypeScore:
		return strconv.FormatFloat(toFloat(v), 'f', 1, 64)
	case TypeTime:
		t, err := time.Parse(time.RFC3339Nano, fmt.Sprint(v))
		if err != nil {
			return exportfile.Text(fmt.Sprint(v))
		}
		return t.In(x.H.Zone()).Format("2006-01-02T15:04:05-07:00")
	case TypeWord:
		return exportfile.Text(x.Word(fmt.Sprint(v)))
	case TypeNumber:
		if v == HelpLine {
			return exportfile.Text(x.Word(HelpLine))
		}
	}
	return exportfile.Text(fmt.Sprint(v))
}

// csvHeader names a column in a CSV file, with the unit of a duration.
func (x Texts) csvHeader(c Column) string {
	name := x.Column(c)
	if c.Type == TypeDurationMS {
		return x.T("server.reports.in_seconds", i18n.Vars{"name": name})
	}
	return name
}

// CSV writes a report as a CSV file: a header of column names, the rows
// and, when the report has totals, a last row of them.
func (x Texts) CSV(res *Result) ([]byte, error) {
	cols := PeopleColumns(res.Def)
	header := make([]string, len(cols))
	for i, c := range cols {
		header[i] = x.csvHeader(c)
	}
	rows := make([][]string, 0, len(res.Rows)+1)
	for _, r := range res.Rows {
		line := make([]string, len(cols))
		for i, c := range cols {
			line[i] = x.csvValue(c, r[c.Key])
		}
		rows = append(rows, line)
	}
	if res.Totals != nil {
		line := make([]string, len(cols))
		for i, c := range cols {
			line[i] = x.csvValue(c, res.Totals[c.Key])
		}
		if len(line) > 0 && line[0] == "" {
			line[0] = exportfile.Text(x.T("server.reports.total", nil))
		}
		rows = append(rows, line)
	}
	return exportfile.CSV(header, rows)
}

// Period is the report's period in words.
func (x Texts) Period(p Params) string {
	from, to := x.H.Date(p.FromDay), x.H.Date(p.ToDay)
	if !p.start.IsZero() {
		from = x.H.DateTime(p.start)
		if to = x.H.Time(p.end); !p.FromDay.Equal(day(p.end)) {
			to = x.H.DateTime(p.end)
		}
		return x.T("server.reports.period_range", i18n.Vars{"from": from, "to": to})
	}
	if from == to {
		return from
	}
	return x.T("server.reports.period_range", i18n.Vars{"from": from, "to": to})
}

// Filters are the report's parameters besides the period, in words, with
// names for ids from names (kind and id to a name).
func (x Texts) Filters(def *Definition, p Params, names func(kind string, id int64) string) []string {
	var out []string
	add := func(param Param, value string) {
		if value != "" {
			out = append(out, x.Param(param)+": "+value)
		}
	}
	named := func(kind string, id int64) string {
		if id == 0 {
			return ""
		}
		if names != nil {
			if n := names(kind, id); n != "" {
				return n
			}
		}
		return strconv.FormatInt(id, 10)
	}
	add(ParamDepartment, named("department", p.Department))
	add(ParamExtension, named("extension", p.Extension))
	add(ParamQueue, named("queue", p.Queue))
	add(ParamTrunk, named("trunk", p.Trunk))
	add(ParamInboundRule, named("inbound_rule", p.InboundRule))
	add(ParamRingGroup, named("ring_group", p.RingGroup))
	add(ParamIVRMenu, named("ivr_menu", p.IVRMenu))
	add(ParamDirection, x.Word(p.Direction))
	add(ParamOutcomeFilter, x.Word(p.Outcome))
	add(ParamTag, p.Tag)
	if len(def.GroupBy) > 1 {
		add(ParamGroupBy, x.Word("group_"+p.GroupBy))
	}
	if p.SLASeconds > 0 {
		add(ParamSLASeconds, x.H.Int(int64(p.SLASeconds)))
	}
	if p.ShortAbandon > 0 {
		add(ParamShortAbandon, x.H.Int(int64(p.ShortAbandon)))
	}
	add(ParamAction, p.Action)
	return out
}

// PDF writes a report as a PDF document for a person: its name, the
// period, the filters, when it was made, the table with the totals, and
// how many rows it holds. Wide reports go on paper on its side.
func (x Texts) PDF(res *Result, filters []string, made time.Time) ([]byte, error) {
	cols := PeopleColumns(res.Def)
	name := x.Name(res.Def)
	doc, err := pdfdoc.New(pdfdoc.Options{Paper: x.H.PaperSize(), Language: x.Lang, RTL: x.RTL, Title: name, Landscape: len(cols) > 6})
	if err != nil {
		return nil, err
	}
	doc.Paragraph(name, 16, pdfdoc.Black, 4)
	doc.Paragraph(x.Period(res.Params)+" ("+x.H.ZoneLabel(res.Params.From())+")", 10, pdfdoc.Gray, 2)
	for _, f := range filters {
		doc.Paragraph(f, 9, pdfdoc.Gray, 0)
	}
	doc.Paragraph(x.T("server.reports.made_at", i18n.Vars{"time": x.H.DateTimeZone(made)}), 9, pdfdoc.Gray, 10)
	if res.Def.ID == "call_minutes_by_destination" {
		doc.Paragraph(x.T("server.reports.no_prices", nil), 9, pdfdoc.Gray, 8)
	}
	pcols := make([]pdfdoc.Column, len(cols))
	for i, c := range cols {
		weight := 1.0
		switch c.Type {
		case TypeText, TypeNumber, TypeTime, TypeWord, TypePeriod:
			weight = 1.6
		}
		pcols[i] = pdfdoc.Column{Header: x.Column(c), Weight: weight, End: numeric(c.Type)}
	}
	rows := make([][]string, 0, len(res.Rows)+1)
	for _, r := range res.Rows {
		line := make([]string, len(cols))
		for i, c := range cols {
			line[i] = x.Value(c, r[c.Key])
		}
		rows = append(rows, line)
	}
	if res.Totals != nil && len(res.Rows) > 0 {
		line := make([]string, len(cols))
		for i, c := range cols {
			line[i] = x.Value(c, res.Totals[c.Key])
		}
		if len(line) > 0 && line[0] == "" {
			line[0] = x.T("server.reports.total", nil)
		}
		rows = append(rows, line)
	}
	size := 9.0
	if len(cols) > 9 {
		size = 7.5
	}
	if len(res.Rows) == 0 {
		doc.Paragraph(x.T("server.reports.no_rows", nil), 10, pdfdoc.Black, 0)
	} else {
		doc.Table(pcols, rows, size)
	}
	doc.Space(8)
	shown := len(res.Rows)
	doc.Paragraph(x.T("server.reports.rows_shown", i18n.Vars{"shown": x.H.Int(int64(shown)), "total": x.H.Int(int64(res.Total))}), 9, pdfdoc.Gray, 0)
	return doc.Bytes()
}

func numeric(t ColumnType) bool {
	switch t {
	case TypeCount, TypeDurationMS, TypePercent, TypeSeconds, TypeMinutes, TypeScore:
		return true
	}
	return false
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	case int:
		return float64(x)
	}
	return 0
}
