// Package exportfile writes the files people download from the server:
// CSV exports (call records, reports, the audit log) and the names
// of exported files.
//
// A CSV is data, so it follows no reader's formats: UTF-8 with a byte
// order mark, comma separated (a semicolon where an export asks for one),
// CRLF line ends, times as RFC 3339 UTC with milliseconds and Z, numbers
// with a "." and no grouping, amounts as decimal strings in the
// currency's major unit with the currency in a column next to them.
package exportfile

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/money"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// BOM is the byte order mark a CSV starts with, so spreadsheets read it
// as UTF-8.
const BOM = "\xef\xbb\xbf"

// TimeLayout is how a CSV writes an instant, in UTC: the API's form,
// "2026-12-02T14:03:05.123Z".
const TimeLayout = "2006-01-02T15:04:05.000Z"

// DateLayout is how a CSV writes a day that is no instant (a date
// field's value): "2026-12-02".
const DateLayout = time.DateOnly

// Writer writes one CSV: the byte order mark, then records with CRLF line
// ends. A cell with the separator, a double quote, a carriage return or a
// line feed is put in double quotes with its quotes doubled; the text of
// a cell is never changed otherwise, so a line break in a cell stays what
// it was.
type Writer struct {
	out     *bufio.Writer
	sep     rune
	started bool
	err     error
}

// NewWriter is a comma-separated Writer on w.
func NewWriter(w io.Writer) *Writer { return NewWriterSep(w, ',') }

// NewWriterSep is a Writer on w that separates cells with sep (',' or
// ';').
func NewWriterSep(w io.Writer, sep rune) *Writer {
	return &Writer{out: bufio.NewWriter(w), sep: sep}
}

// Write writes one record, after the byte order mark when it is the
// first.
func (w *Writer) Write(record []string) error {
	if w.err != nil {
		return w.err
	}
	w.start()
	for i, cell := range record {
		if i > 0 {
			w.out.WriteRune(w.sep)
		}
		if strings.ContainsRune(cell, w.sep) || strings.ContainsAny(cell, "\"\r\n") {
			w.out.WriteByte('"')
			w.out.WriteString(strings.ReplaceAll(cell, `"`, `""`))
			w.out.WriteByte('"')
		} else {
			w.out.WriteString(cell)
		}
	}
	_, w.err = w.out.WriteString("\r\n")
	return w.err
}

func (w *Writer) start() {
	if !w.started {
		w.started = true
		w.out.WriteString(BOM)
	}
}

// Flush writes what is buffered and returns the first error of any write.
// A CSV without records is the byte order mark alone.
func (w *Writer) Flush() error {
	if w.err != nil {
		return w.err
	}
	w.start()
	w.err = w.out.Flush()
	return w.err
}

// CSV is a whole CSV file of a header and rows, comma separated.
func CSV(header []string, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	if err := w.Flush(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Read parses a CSV the way Writer writes it, with or without the byte
// order mark, separated by sep.
func Read(data []byte, sep rune) ([][]string, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte(BOM))))
	r.Comma = sep
	r.FieldsPerRecord = -1
	return r.ReadAll()
}

// formulaStart reports whether s, after any single quotes, starts with a
// character a spreadsheet reads as the start of a formula, and how many
// single quotes come first.
func formulaStart(s string) (quotes int, ok bool) {
	for quotes < len(s) && s[quotes] == '\'' {
		quotes++
	}
	return quotes, quotes < len(s) && strings.ContainsRune("=+-@\t\r", rune(s[quotes]))
}

// Text is a text cell a spreadsheet opens as text: a text that starts
// with a character a spreadsheet reads as the start of a formula, after
// any single quotes, gets a single quote in front. UnText takes it off
// again, so every text survives the round trip.
func Text(s string) string {
	if _, ok := formulaStart(s); ok {
		return "'" + s
	}
	return s
}

// UnText is the text a Text cell holds: the single quote Text put in
// front is taken off.
func UnText(cell string) string {
	if quotes, ok := formulaStart(cell); ok && quotes > 0 {
		return cell[1:]
	}
	return cell
}

// Time is an instant as a CSV writes it ("2026-12-02T14:03:05.123Z"); the
// zero time is empty. What is left after the last whole millisecond is
// dropped.
func Time(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(TimeLayout)
}

// TimeOf is Time of *t, empty for nil.
func TimeOf(t *time.Time) string {
	if t == nil {
		return ""
	}
	return Time(*t)
}

// ParseTime reads a Time cell; empty is the zero time.
func ParseTime(cell string) (time.Time, error) {
	if cell == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, cell)
}

// Int is a whole number with no grouping: "12345".
func Int(n int64) string { return strconv.FormatInt(n, 10) }

// Amount is an amount in minor units of currency as a decimal string in
// the major unit: 123450 EUR is "1234.50", 1235 JPY is "1235". The
// currency goes in the column next to it.
func Amount(minor int64, currency string) string { return money.Format(minor, currency) }

// Name is the file name of an export made at now: what, the day of now
// in the server's time zone, and the extension ("call-records",
// "csv" is "call-records-2026-12-02.csv").
func Name(what, ext string, now time.Time) string {
	return what + "-" + Day(now) + "." + ext
}

// PeriodName is the file name of an export that covers the days from
// first to last in loc: "calls-report-2026-11-30.csv" for one day,
// "calls-report-2026-11-01--2026-11-30.csv" for more.
func PeriodName(what, ext string, first, last time.Time, loc *time.Location) string {
	from, to := first.In(loc).Format(DateLayout), last.In(loc).Format(DateLayout)
	if from == to {
		return what + "-" + from + "." + ext
	}
	return what + "-" + from + "--" + to + "." + ext
}

// HourName is the file name of an export that covers the hour from start,
// by the clock of start's time zone: "calls-report-2026-12-07-1000.csv".
func HourName(what, ext string, start time.Time) string {
	return what + "-" + start.Format(DateLayout+"-1504") + "." + ext
}

// Day is the day of now in the server's time zone, as a file name or a
// CSV writes it: "2026-12-02".
func Day(now time.Time) string {
	return now.In(serverzone.Location()).Format(DateLayout)
}
