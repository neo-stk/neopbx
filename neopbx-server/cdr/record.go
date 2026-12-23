package cdr

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
)

// HelpLine is what a record holds in place of the number of a help line
// (decision P86), the same in every language, so a program can tell it.
const HelpLine = "Help line"

// names turns the journal's ids into what people call them.
type names struct {
	departments, extensions, trunks map[string]string
}

// field is one field of a record. value answers a string, an int64, a
// bool or nil for nothing.
type field struct {
	name  string
	value func(c calling.Call, n names) any
}

func optionalTime(t *httpx.Time) any {
	if t == nil {
		return nil
	}
	return httpx.ISOTime(t.Time)
}

// fields are those a record may hold, in the order the console offers
// them: the call log's CSV export with names beside the ids. The number a
// caller hid is not among them, as in the call log.
var fields = []field{
	{"id", func(c calling.Call, _ names) any { return c.ID }},
	{"started_at", func(c calling.Call, _ names) any { return httpx.ISOTime(c.StartedAt.Time) }},
	{"answered_at", func(c calling.Call, _ names) any { return optionalTime(c.AnsweredAt) }},
	{"ended_at", func(c calling.Call, _ names) any { return optionalTime(c.EndedAt) }},
	{"direction", func(c calling.Call, _ names) any { return c.Direction }},
	{"from_number", func(c calling.Call, _ names) any { return c.FromNumber }},
	{"from_name", func(c calling.Call, _ names) any { return c.FromName }},
	{"to_number", func(c calling.Call, _ names) any { return c.CalledNumber(HelpLine) }},
	{"to_name", func(c calling.Call, _ names) any { return c.ToName }},
	{"answered_extension", func(c calling.Call, n names) any { return n.extensions[c.AnsweredExtensionID] }},
	{"department", func(c calling.Call, n names) any { return n.departments[c.DepartmentID] }},
	{"trunk", func(c calling.Call, n names) any { return n.trunks[c.TrunkID] }},
	{"did", func(c calling.Call, _ names) any { return c.DID }},
	{"caller_id_presented", func(c calling.Call, _ names) any { return c.CallerIDPresented }},
	{"ring_ms", func(c calling.Call, _ names) any { return c.RingMS }},
	{"talk_ms", func(c calling.Call, _ names) any { return c.TalkMS }},
	{"outcome", func(c calling.Call, _ names) any { return c.Outcome }},
	{"ended_by", func(c calling.Call, _ names) any { return c.EndedBy }},
	{"cause", func(c calling.Call, _ names) any { return int64(c.Cause) }},
	{"kind", func(c calling.Call, _ names) any { return c.Kind }},
	{"anonymous", func(c calling.Call, _ names) any { return c.Anonymous }},
	{"emergency", func(c calling.Call, _ names) any { return c.Emergency }},
	{"help_line", func(c calling.Call, _ names) any { return c.HelpLine }},
	{"department_id", func(c calling.Call, _ names) any { return c.DepartmentID }},
	{"from_extension_id", func(c calling.Call, _ names) any { return c.FromExtensionID }},
	{"to_extension_id", func(c calling.Call, _ names) any { return c.ToExtensionID }},
	{"answered_extension_id", func(c calling.Call, _ names) any { return c.AnsweredExtensionID }},
	{"trunk_id", func(c calling.Call, _ names) any { return c.TrunkID }},
	{"inbound_rule_id", func(c calling.Call, _ names) any { return c.InboundRuleID }},
	{"outbound_rule_id", func(c calling.Call, _ names) any { return c.OutboundRuleID }},
}

// DefaultFields are those of a new output: what a bill needs.
var DefaultFields = []string{"id", "started_at", "answered_at", "ended_at", "direction", "from_number", "to_number", "answered_extension",
	"department", "trunk", "did", "talk_ms", "outcome"}

var fieldByName = map[string]*field{}

func init() {
	for i := range fields {
		fieldByName[fields[i].name] = &fields[i]
	}
}

// FieldNames lists every field a record may hold.
func FieldNames() []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.name
	}
	return out
}

// header is the line of field names at the top of a CSV file; JSON has
// none.
func header(s Settings) []byte {
	if s.Format != FormatCSV {
		return nil
	}
	return csvLine(s.Fields)
}

// record writes a call as one line in the settings' format.
func record(s Settings, c calling.Call, n names) ([]byte, error) {
	if s.Format == FormatCSV {
		cells := make([]string, len(s.Fields))
		for i, name := range s.Fields {
			cells[i] = cell(fieldByName[name].value(c, n))
		}
		return csvLine(cells), nil
	}
	// An object in the order of the fields, which a map would lose
	var b bytes.Buffer
	b.WriteByte('{')
	for i, name := range s.Fields {
		if i > 0 {
			b.WriteByte(',')
		}
		v, err := json.Marshal(fieldByName[name].value(c, n))
		if err != nil {
			return nil, err
		}
		b.WriteString(strconv.Quote(name))
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteString("}\n")
	return b.Bytes(), nil
}

func csvLine(cells []string) []byte {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write(cells) // a buffer takes every write
	w.Flush()
	return b.Bytes()
}

// rePhone is a cell that is a phone number and nothing else. It stays as
// it is for the programs that read it; a spreadsheet makes a number of it.
var rePhone = regexp.MustCompile(`^\+?[0-9*#]+$`)

// oneLine keeps a record on one line, whatever a name holds.
var oneLine = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

// cell is a value as CSV: text on one line and guarded against spreadsheet
// formulas as in every export.
func cell(v any) string {
	switch x := v.(type) {
	case string:
		if rePhone.MatchString(x) {
			return x
		}
		return exportfile.Text(oneLine.Replace(x))
	case int64:
		return strconv.FormatInt(x, 10)
	case bool:
		return strconv.FormatBool(x)
	}
	return ""
}

// stampLayout is a call's start in a file name.
const stampLayout = "20060102-150405"

func fileStamp(t time.Time) string { return t.UTC().Format(stampLayout) }
