// Package csvfile reads the CSV files people upload: extensions, numbers,
// accounts and phonebook entries. A file is untrusted input, so its size,
// rows, columns and cells are bounded, and a cell is data whatever it
// starts with: nothing here runs or evaluates one.
//
// It reads what spreadsheets write: UTF-8 with or without a byte order
// mark, UTF-16 with one (Excel's "Unicode text"), and Windows-1252 for
// anything that is no valid UTF-8 (Excel's plain "CSV"); commas,
// semicolons (Excel where the comma is the decimal separator) or tabs.
// The files the server and the console write come back unchanged: the
// single quote exportfile.Text puts in front of a formula is taken off.
package csvfile

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
)

const (
	// MaxBytes is the largest file an import reads.
	MaxBytes = 2 << 20
	// MaxRows is how many rows one import takes without the header.
	MaxRows = 1000
	// maxColumns and maxCell bound a row.
	maxColumns = 200
	maxCell    = 8 << 10
)

var (
	// ErrInvalid is a file that is no CSV with a header row.
	ErrInvalid = errors.New("csvfile: not a CSV file with a header row")
	// ErrTooManyRows is a file with more rows than the caller takes.
	ErrTooManyRows = errors.New("csvfile: too many rows")
	// ErrTooLarge is a file over MaxBytes.
	ErrTooLarge = errors.New("csvfile: too large")
)

// File is a file with its header row.
type File struct {
	Header []string
	Rows   []Row
	// fields maps a field to its column, after Bind.
	fields map[string]int
}

// Row is one row after the header.
type Row struct {
	// Line is the line of the file the row starts on, counted from 1.
	Line  int
	Cells []string
	file  *File
}

// Read reads a file of at most maxRows rows. Cells are trimmed; rows
// whose cells are all empty are left out.
func Read(data []byte, maxRows int) (*File, error) {
	if len(data) > MaxBytes {
		return nil, ErrTooLarge
	}
	text, err := decode(data)
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(bytes.NewReader(text))
	r.Comma = separator(text)
	r.FieldsPerRecord = -1
	r.ReuseRecord = true
	f := &File{}
	for {
		record, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(record) > maxColumns {
			return nil, ErrInvalid
		}
		cells := make([]string, len(record))
		empty := true
		for i, c := range record {
			if len(c) > maxCell {
				return nil, ErrInvalid
			}
			cells[i] = strings.TrimSpace(exportfile.UnText(strings.TrimSpace(c)))
			empty = empty && cells[i] == ""
		}
		if empty {
			continue
		}
		if f.Header == nil {
			f.Header = cells
			continue
		}
		if len(f.Rows) == maxRows {
			return nil, ErrTooManyRows
		}
		line, _ := r.FieldPos(0)
		f.Rows = append(f.Rows, Row{Line: line, Cells: cells, file: f})
	}
	if f.Header == nil {
		return nil, ErrInvalid
	}
	return f, nil
}

// decode turns the file into UTF-8 without a byte order mark. A file with
// a NUL character is no text.
func decode(data []byte) ([]byte, error) {
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		out, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(data)
		if err != nil {
			return nil, ErrInvalid
		}
		data = out
	}
	data = bytes.TrimPrefix(data, []byte(exportfile.BOM))
	if !utf8.Valid(data) {
		out, err := charmap.Windows1252.NewDecoder().Bytes(data)
		if err != nil {
			return nil, ErrInvalid
		}
		data = out
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, ErrInvalid
	}
	return data, nil
}

// separator is the one the header row has most of, outside quotes.
func separator(text []byte) rune {
	counts := map[byte]int{}
	quoted, started := false, false
	for _, b := range text {
		if b == '"' {
			quoted = !quoted
		}
		if quoted {
			started = true
			continue
		}
		if b == '\n' && started {
			break
		}
		if b != '\n' && b != '\r' {
			started = true
		}
		counts[b]++
	}
	sep := byte(',')
	for _, b := range []byte{';', '\t'} {
		if counts[b] > counts[sep] {
			sep = b
		}
	}
	return rune(sep)
}

// Key is a header cell as column names are compared: lower case without
// spaces, dashes and underscores.
func Key(cell string) string {
	return strings.NewReplacer(" ", "", "_", "", "-", "").Replace(strings.ToLower(strings.TrimSpace(cell)))
}

// Column is a field an import reads and the names its column may have,
// next to the field's own.
type Column struct {
	Field string
	Names []string
}

// Bind finds the column of each field. It returns the header cells no
// field reads; of two columns for one field the first counts and the
// other is among them.
func (f *File) Bind(columns []Column) (ignored []string) {
	names := map[string]string{}
	for _, c := range columns {
		names[Key(c.Field)] = c.Field
		for _, n := range c.Names {
			names[Key(n)] = c.Field
		}
	}
	f.fields = map[string]int{}
	ignored = []string{}
	for i, cell := range f.Header {
		field, ok := names[Key(cell)]
		if _, twice := f.fields[field]; !ok || twice {
			if cell != "" {
				ignored = append(ignored, cell)
			}
			continue
		}
		f.fields[field] = i
	}
	return ignored
}

// Has reports whether the file has a column of the field.
func (f *File) Has(field string) bool { _, ok := f.fields[field]; return ok }

// Name is the header cell of the field's column as the file writes it,
// the field itself when the file has no such column.
func (f *File) Name(field string) string {
	if i, ok := f.fields[field]; ok {
		return f.Header[i]
	}
	return field
}

// Get is the row's cell of a field, "" without one.
func (r Row) Get(field string) string {
	if i, ok := r.file.fields[field]; ok && i < len(r.Cells) {
		return r.Cells[i]
	}
	return ""
}

// Column is File.Name of the row's file.
func (r Row) Column(field string) string { return r.file.Name(field) }

var rounded = regexp.MustCompile(`^[+-]?[0-9]+([.,][0-9]+)?[eE]\+?[0-9]+$`)

// Rounded reports whether a spreadsheet turned a long number into a
// rounded one ("4.9E+11", "4,93023E+11"): its last digits are lost, so no
// reader can bring the number back.
func Rounded(cell string) bool { return rounded.MatchString(cell) }
