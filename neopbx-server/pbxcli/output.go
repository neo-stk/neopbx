package pbxcli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/humanize"
)

// show writes an answer: the error with its exit status, the body to a
// file for --output, JSON for --json, or a table or list for people.
func show(env *Env, cmd *Command, o *options, res *response) int {
	if !res.ok() {
		e := res.failure()
		line := "neopbx: " + visible(e.msg) + " (HTTP " + strconv.Itoa(e.status)
		if e.code != "" {
			line += ", " + visible(e.code)
		}
		line += ")"
		fmt.Fprintln(env.Stderr, line)
		if o.json && res.isJSON() {
			writeJSON(env.Stdout, res.body)
		}
		if res.status >= 200 && res.status < 300 {
			return ExitFailed
		}
		return exitFor(res.status)
	}
	if o.output != "" {
		if !res.saved {
			if err := os.WriteFile(o.output, res.body, 0o600); err != nil {
				fmt.Fprintln(env.Stderr, "neopbx:", err)
				return ExitFailed
			}
			res.size = int64(len(res.body))
		}
		fmt.Fprintf(env.Stderr, "Saved %s to %s\n", printerOf(env).r.Bytes(res.size), o.output)
		return ExitOK
	}
	if !res.isJSON() {
		if !utf8.Valid(res.body) && env.isTerminal(env.Stdout) {
			fmt.Fprintf(env.Stderr, "neopbx: the answer is a file (%s, %d bytes); save it with --output FILE\n", res.contentType, len(res.body))
			return ExitUsage
		}
		if env.isTerminal(env.Stdout) {
			io.WriteString(env.Stdout, visibleText(string(res.body)))
		} else {
			env.Stdout.Write(res.body)
		}
		if len(res.body) > 0 && res.body[len(res.body)-1] != '\n' && utf8.Valid(res.body) {
			fmt.Fprintln(env.Stdout)
		}
		return ExitOK
	}
	if o.json {
		writeJSON(env.Stdout, res.body)
		return ExitOK
	}
	var body any
	dec := json.NewDecoder(bytes.NewReader(res.body))
	dec.UseNumber()
	if err := dec.Decode(&body); err != nil {
		io.WriteString(env.Stdout, visibleText(string(res.body)))
		return ExitOK
	}
	var rows, columns = "", []string(nil)
	if cmd != nil {
		rows, columns = cmd.Rows, cmd.Columns
	}
	if len(o.values) > 0 {
		return writeValues(env, body, rows, o.values)
	}
	if cmd != nil && cmd.Route == "POST /api/me/app-enrolments" {
		return showAppEnrolment(env, body)
	}
	if cmd != nil && cmd.Route == "POST /api/users/{id}/app-invitations" {
		return showAppInvitation(env, body)
	}
	printerOf(env).render(env.Stdout, body, rows, columns)
	return ExitOK
}

// writeValues is --value: the fields named, as the server sent them,
// for scripts. A list answer gives one line per row, a record one line;
// several fields on a line are separated by a tab. A field a row lacks
// is an empty value. A field no row has is a usage error, exit 2.
func writeValues(env *Env, body any, rowsPath string, fields []string) int {
	var rows []any
	isList := false
	if rowsPath != "" {
		if v, ok := at(body, rowsPath); ok {
			rows, isList = v.([]any)
		}
	}
	if !isList {
		switch v := unwrap(body).(type) {
		case []any:
			rows, isList = v, true
		case map[string]any:
			if items, ok := v["items"].([]any); ok {
				if _, hasTotal := v["total"]; hasTotal {
					rows, isList = items, true
				}
			}
			if !isList {
				rows = []any{v}
			}
		default:
			rows = []any{v}
		}
	}
	found := make([]bool, len(fields))
	var out strings.Builder
	for _, r := range rows {
		cells := make([]string, len(fields))
		for i, f := range fields {
			v, ok := at(r, f)
			if !ok {
				continue
			}
			found[i] = true
			cells[i] = plainValue(v)
		}
		out.WriteString(strings.Join(cells, "\t"))
		out.WriteByte('\n')
	}
	for i, f := range fields {
		if !found[i] && len(rows) > 0 {
			fmt.Fprintf(env.Stderr, "neopbx: the answer has no field %q; --json shows its fields\n", f)
			return ExitUsage
		}
	}
	io.WriteString(env.Stdout, out.String())
	return ExitOK
}

// plainValue is a value as --value prints it: text as it is, numbers and
// true or false as sent, null as nothing, lists and objects as compact
// JSON. Line breaks and tabs become spaces and control characters U+FFFD,
// so a value stays one cell of one line.
func plainValue(v any) string {
	var s string
	switch x := v.(type) {
	case nil:
		s = ""
	case string:
		s = x
	case json.Number:
		s = x.String()
	case bool:
		s = strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		s = string(b)
	}
	return visible(s)
}

// writeJSON prints JSON with two spaces of indentation. JSON escapes the
// control characters below space; DEL and the C1 controls, which it may
// carry raw, are escaped here too (inside strings, the only place valid
// JSON has them), so no answer steers the terminal.
func writeJSON(w io.Writer, raw []byte) {
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		io.WriteString(w, visibleText(string(raw)))
		return
	}
	out.WriteByte('\n')
	s := out.String()
	if strings.IndexFunc(s, isC1) < 0 {
		w.Write(out.Bytes())
		return
	}
	var b strings.Builder
	for _, r := range s {
		if isC1(r) {
			fmt.Fprintf(&b, "\\u%04x", r)
			continue
		}
		b.WriteRune(r)
	}
	io.WriteString(w, b.String())
}

// isC1 reports DEL and the C1 control characters.
func isC1(r rune) bool { return r >= 0x7f && r <= 0x9f }

// visible makes server text safe for one line of a terminal: line breaks
// and tabs become spaces, other control characters (C0, DEL, C1) U+FFFD,
// so a caller's name or a device's label cannot send escape sequences.
func visible(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case r < 0x20 || isC1(r):
			return '\uFFFD'
		}
		return r
	}, s)
}

// visibleText is visible for text of several lines: it keeps line breaks
// and tabs.
func visibleText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n':
			return r
		case r < 0x20 || isC1(r):
			return '\uFFFD'
		}
		return r
	}, s)
}

// unwrap takes the data out of {"success": true, "data": ...}.
func unwrap(body any) any {
	obj, ok := body.(map[string]any)
	if !ok {
		return body
	}
	if data, has := obj["data"]; has {
		if _, isSuccess := obj["success"]; isSuccess || len(obj) == 1 {
			return data
		}
	}
	return body
}

// at follows a dotted path into a value.
func at(v any, path string) (any, bool) {
	for _, part := range strings.Split(path, ".") {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		v, ok = obj[part]
		if !ok {
			return nil, false
		}
	}
	return v, true
}

// render writes a value for people: a list of objects as a table, an
// object as name: value lines, anything else as it is.
func (p printer) render(w io.Writer, body any, rowsPath string, columns []string) {
	if obj, ok := body.(map[string]any); ok && len(obj) == 1 {
		if s, ok := obj["success"].(bool); ok && s {
			fmt.Fprintln(w, "Done.")
			return
		}
	}
	if rowsPath != "" {
		if v, ok := at(body, rowsPath); ok {
			if list, ok := v.([]any); ok {
				p.table(w, list, columns)
				return
			}
		}
	}
	v := unwrap(body)
	switch x := v.(type) {
	case []any:
		p.table(w, x, columns)
		return
	case map[string]any:
		// A page of a list: its rows, then where they are in the list
		if items, ok := x["items"].([]any); ok {
			if total, ok := x["total"].(json.Number); ok {
				p.table(w, items, columns)
				p.pageLine(w, len(items), x["offset"], total)
				return
			}
		}
		// A record (it has an id) with a list field is no list
		_, record := x["id"]
		if key, list := onlyList(x); key != "" && !record {
			for _, k := range sortedKeys(x) {
				if k != key {
					fmt.Fprintf(w, "%s: %s\n", visible(k), p.cell(k, x[k], 200))
				}
			}
			p.table(w, list, columns)
			return
		}
		p.lines(w, x, "")
		return
	case nil:
		fmt.Fprintln(w, "Done.")
		return
	}
	fmt.Fprintln(w, p.cell("", v, 0))
}

// pageLine says which rows of a list a page shows, when it is not all of
// them: "Rows 51 to 100 of 230. --offset 100 shows the next ones, --all
// every row."
func (p printer) pageLine(w io.Writer, n int, offsetValue any, totalValue json.Number) {
	total, _ := totalValue.Int64()
	offset := int64(0)
	if o, ok := offsetValue.(json.Number); ok {
		offset, _ = o.Int64()
	}
	if n == 0 || offset == 0 && int64(n) >= total {
		return
	}
	line := fmt.Sprintf("Rows %s to %s of %s.", p.r.Int(offset+1), p.r.Int(offset+int64(n)), p.r.Int(total))
	if next := offset + int64(n); next < total {
		line += fmt.Sprintf(" --offset %d shows the next ones, --all every row.", next)
	}
	fmt.Fprintln(w, line)
}

// onlyList finds the one list of objects in an object whose other values
// are plain.
func onlyList(obj map[string]any) (string, []any) {
	key := ""
	var found []any
	for k, v := range obj {
		switch x := v.(type) {
		case []any:
			if len(x) > 0 {
				if _, isObj := x[0].(map[string]any); !isObj {
					continue
				}
			}
			if key != "" {
				return "", nil
			}
			key, found = k, x
		case map[string]any:
			return "", nil
		}
	}
	return key, found
}

// lines writes an object as "name: value", nested objects with dotted
// names.
func (p printer) lines(w io.Writer, obj map[string]any, prefix string) {
	for _, k := range sortedKeys(obj) {
		v := obj[k]
		if inner, ok := v.(map[string]any); ok && len(inner) > 0 {
			p.lines(w, inner, prefix+k+".")
			continue
		}
		fmt.Fprintf(w, "%s: %s\n", visible(prefix+k), p.cell(k, v, 0))
	}
}

func sortedKeys(obj map[string]any) []string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// preferred are the fields a table shows first when the command names
// none.
var preferred = []string{"id", "name", "number", "extension", "display_name", "username", "role", "status", "state", "type", "action", "created_at", "expires_at"}

// table writes rows of objects with aligned columns.
func (p printer) table(w io.Writer, rows []any, columns []string) {
	if len(rows) == 0 {
		fmt.Fprintln(w, "No results.")
		return
	}
	if _, ok := rows[0].(map[string]any); !ok {
		for _, r := range rows {
			fmt.Fprintln(w, p.cell("", r, 0))
		}
		return
	}
	if len(columns) == 0 {
		columns = pickColumns(rows)
	}
	cells := make([][]string, 0, len(rows)+1)
	head := make([]string, len(columns))
	for i, c := range columns {
		head[i] = visible(strings.ToUpper(c))
	}
	cells = append(cells, head)
	for _, r := range rows {
		obj, _ := r.(map[string]any)
		line := make([]string, len(columns))
		for i, c := range columns {
			v, _ := at(obj, c)
			line[i] = p.cell(c, v, 48)
		}
		cells = append(cells, line)
	}
	widths := make([]int, len(columns))
	for _, line := range cells {
		for i, s := range line {
			widths[i] = max(widths[i], utf8.RuneCountInString(s))
		}
	}
	for _, line := range cells {
		var b strings.Builder
		for i, s := range line {
			b.WriteString(s)
			if i < len(line)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-utf8.RuneCountInString(s)+2))
			}
		}
		fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
	}
	if len(rows) > 1 {
		fmt.Fprintf(w, "(%s rows)\n", p.r.Int(int64(len(rows))))
	}
}

// pickColumns chooses up to six plain fields of the rows: the usual ones
// first, then the others of the first row in name order.
func pickColumns(rows []any) []string {
	plain := map[string]bool{}
	for _, r := range rows[:min(len(rows), 5)] {
		obj, _ := r.(map[string]any)
		for k, v := range obj {
			switch v.(type) {
			case map[string]any, []any:
			default:
				plain[k] = true
			}
		}
	}
	var out []string
	for _, p := range preferred {
		if plain[p] && len(out) < 6 {
			out = append(out, p)
			delete(plain, p)
		}
	}
	rest := make([]string, 0, len(plain))
	for k := range plain {
		rest = append(rest, k)
	}
	sort.Strings(rest)
	for _, k := range rest {
		if len(out) >= 6 {
			break
		}
		out = append(out, k)
	}
	return out
}

// naiveTime is a time as the server writes most of them: in UTC, without
// a zone.
var naiveTime = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(:\d{2}(\.\d+)?)?$`)

// isoTime is a time with its zone, as RFC 3339 writes it.
var isoTime = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$`)

// printer writes values for people: times, sizes, rates, durations and
// percentages the way the server's text without a reader does (en-GB,
// 24 hours), times in the zone of the machine with the zone named.
// --json writes the server's values as they are.
type printer struct{ r humanize.Reader }

func printerOf(env *Env) printer {
	zone := env.Zone
	if zone == nil {
		zone = time.UTC
	}
	return printer{humanize.System(zone)}
}

// cell is a value as text, cut to limit runes (0: no limit). key is the
// value's field name: its unit suffix (_bytes, _bps, _seconds, _ms,
// _minutes, _hours, _days, _percent) says how a number reads. A time
// reads as a date and time with the zone: one without a zone is in UTC.
func cell(v any, limit int) string { return printer{humanize.System(time.UTC)}.cell("", v, limit) }

func (p printer) cell(key string, v any, limit int) string {
	var s string
	switch x := v.(type) {
	case nil:
		s = "-"
	case string:
		s = x
		if t, ok := timeOf(x); ok {
			s = p.r.DateTimeZone(t)
		}
	case json.Number:
		s = p.number(key, x)
	case bool:
		s = strconv.FormatBool(x)
	case []any:
		parts := make([]string, 0, len(x))
		for _, item := range x {
			switch item.(type) {
			case map[string]any, []any:
				parts = nil
			default:
				parts = append(parts, p.cell("", item, 0))
				continue
			}
			break
		}
		if parts == nil && len(x) > 0 {
			s = fmt.Sprintf("(%d items, see --json)", len(x))
		} else {
			s = strings.Join(parts, ", ")
		}
	case map[string]any:
		s = fmt.Sprintf("(%d fields, see --json)", len(x))
	default:
		s = fmt.Sprint(x)
	}
	s = visible(s)
	if limit > 0 && utf8.RuneCountInString(s) > limit {
		r := []rune(s)
		s = string(r[:limit-1]) + "…"
	}
	return s
}

// timeOf reads a time the server wrote: RFC 3339, or its naive UTC text.
func timeOf(s string) (time.Time, bool) {
	switch {
	case isoTime.MatchString(s):
		t, err := time.Parse(time.RFC3339Nano, s)
		return t, err == nil
	case naiveTime.MatchString(s):
		for _, layout := range []string{"2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999", "2006-01-02 15:04", "2006-01-02T15:04"} {
			if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

// number is a number of the field key: by its unit suffix as a size, a
// rate, a duration or a percentage, any other number as the server sent
// it (IDs, counts and codes are never grouped). A camelCase key
// (heapUsedBytes) has its unit as a snake_case one has.
func (p printer) number(key string, n json.Number) string {
	key = snakeCase(key)
	f, err := n.Float64()
	if err != nil {
		return n.String()
	}
	duration := func(unit time.Duration) string {
		if f < 0 || f > float64(math.MaxInt64)/float64(unit) {
			return n.String()
		}
		if unit == time.Millisecond {
			// Under a second keeps its milliseconds: "8 ms", not "0 sec"
			return p.r.Millis(time.Duration(f * float64(unit)))
		}
		return p.r.Duration(time.Duration(f * float64(unit)))
	}
	switch {
	case strings.HasSuffix(key, "_bytes"):
		return p.r.Bytes(int64(f))
	case strings.HasSuffix(key, "_bps"):
		return p.r.BitRate(f)
	case strings.HasSuffix(key, "_percent"):
		return p.r.Percent(f, 1)
	case strings.HasSuffix(key, "_ms"):
		return duration(time.Millisecond)
	case strings.HasSuffix(key, "_seconds"):
		return duration(time.Second)
	case strings.HasSuffix(key, "_minutes"):
		return duration(time.Minute)
	case strings.HasSuffix(key, "_hours"):
		return duration(time.Hour)
	case strings.HasSuffix(key, "_days"):
		return duration(24 * time.Hour)
	}
	return n.String()
}

// snakeCase is a camelCase key in snake case: heapUsedBytes is
// heap_used_bytes.
func snakeCase(key string) string {
	var b strings.Builder
	for i, r := range key {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}
