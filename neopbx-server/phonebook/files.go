package phonebook

import (
	"bytes"
	"errors"
	"io"
	"mime/quotedprintable"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/neodeskapp/neopbx/neopbx-server/csvfile"
	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
)

// The formats of an import or an export.
const (
	FormatCSV   = "csv"
	FormatVCard = "vcard"
)

// Row is one entry read from a file, with the line it starts on, before
// it is checked.
type Row struct {
	Line  int
	Input Input
}

// csvColumns are the export's header. The import also takes the column
// names of 3CX's phonebook export and a few common spellings.
var csvColumns = []string{"first_name", "last_name", "company", "email", "work", "mobile", "home", "fax", "other"}

// csvAliases maps a header cell (lower case, without spaces, dashes and
// underscores) to a field.
var csvAliases = map[string]string{
	"firstname": "first_name", "givenname": "first_name", "vorname": "first_name",
	"lastname": "last_name", "surname": "last_name", "familyname": "last_name", "nachname": "last_name",
	"company": "company", "organization": "company", "organisation": "company", "firma": "company",
	"email": "email", "mail": "email", "emailaddress": "email",
	"work": "work", "business": "work", "business2": "work", "phone": "work", "telephone": "work", "office": "work",
	"mobile": "mobile", "mobile2": "mobile", "cell": "mobile", "mobil": "mobile", "handy": "mobile",
	"home": "home", "home2": "home", "privat": "home",
	"fax": "fax", "businessfax": "fax", "homefax": "fax",
	"other": "other", "pager": "other",
}

// ParseCSV reads a CSV file with a header row (csvfile.Read). Columns it does not know are left out; a file without a
// known column is refused.
func ParseCSV(data []byte) ([]Row, error) {
	f, err := csvfile.Read(data, MaxImportEntries)
	switch {
	case errors.Is(err, csvfile.ErrTooManyRows):
		return nil, ErrImportTooMany
	case errors.Is(err, csvfile.ErrTooLarge):
		return nil, ErrImportTooLarge
	case err != nil:
		return nil, ErrImportInvalid
	}
	fields := make([]string, len(f.Header))
	known := 0
	for i, cell := range f.Header {
		if field, ok := csvAliases[csvfile.Key(cell)]; ok {
			fields[i] = field
			known++
		}
	}
	if known == 0 {
		return nil, ErrImportInvalid
	}
	var out []Row
	for _, rec := range f.Rows {
		var in Input
		empty := true
		for i, v := range rec.Cells {
			if i >= len(fields) || fields[i] == "" {
				continue
			}
			if v == "" {
				continue
			}
			empty = false
			switch fields[i] {
			case "first_name":
				in.FirstName = v
			case "last_name":
				in.LastName = v
			case "company":
				in.Company = v
			case "email":
				in.Email = v
			default:
				in.Numbers = addNumber(in.Numbers, fields[i], v)
			}
		}
		if !empty {
			out = append(out, Row{Line: rec.Line, Input: in})
		}
	}
	return out, nil
}

// addNumber adds a number of a kind; a second one of the same kind goes
// in as other while that is free, the rest is dropped.
func addNumber(ns []Number, kind, number string) []Number {
	has := func(k string) bool {
		for _, n := range ns {
			if n.Kind == k {
				return true
			}
		}
		return false
	}
	switch {
	case !has(kind):
		return append(ns, Number{Kind: kind, Number: number})
	case !has("other"):
		return append(ns, Number{Kind: "other", Number: number})
	}
	return ns
}

// WriteCSV writes entries with the header of csvColumns, numbers in
// E.164. Cells a spreadsheet would read as a formula are written as text.
func WriteCSV(entries []Entry) ([]byte, error) {
	rows := make([][]string, 0, len(entries))
	for _, e := range entries {
		row := []string{exportfile.Text(e.FirstName), exportfile.Text(e.LastName), exportfile.Text(e.Company), exportfile.Text(e.Email)}
		for _, kind := range Kinds {
			v := ""
			for _, n := range e.Numbers {
				if n.Kind == kind {
					v = n.Number
				}
			}
			row = append(row, exportfile.Text(v))
		}
		rows = append(rows, row)
	}
	return exportfile.CSV(csvColumns, rows)
}

// ParseVCard reads vCards (versions 2.1, 3.0 and 4.0): N or FN, ORG,
// EMAIL and TEL with their types. A card without a TEL is kept, and the
// check refuses it with its line.
func ParseVCard(data []byte) ([]Row, error) {
	if !utf8.Valid(data) {
		return nil, ErrImportInvalid
	}
	text := strings.ReplaceAll(string(bytes.TrimPrefix(data, []byte(exportfile.BOM))), "\r\n", "\n")
	// Unfold: a line that starts with a space or a tab continues the one
	// before (RFC 6350 section 3.2).
	// The folds of a line are collected and joined once, so a file of many
	// tiny folds takes linear time.
	var lines []string
	var starts []int
	var folds []string
	flush := func() {
		if len(folds) > 0 {
			lines = append(lines, strings.Join(folds, ""))
			folds = folds[:0]
		}
	}
	soft := false // the line before ends in a soft line break
	for i, l := range strings.Split(text, "\n") {
		if soft {
			folds = append(folds, "\n"+l)
			soft = strings.HasSuffix(l, "=")
			continue
		}
		if (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && len(folds) > 0 {
			folds = append(folds, l[1:])
			continue
		}
		flush()
		folds = append(folds, l)
		starts = append(starts, i+1)
		if strings.HasSuffix(l, "=") {
			name, _, _ := strings.Cut(l, ":")
			soft = quotedPrintable(strings.Split(name, ";")[1:])
		}
	}
	flush()
	var out []Row
	var cur *Row
	var fn string
	cards := 0
	for i, l := range lines {
		name, value, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		params := strings.Split(name, ";")
		prop := strings.ToUpper(params[0])
		if dot := strings.LastIndexByte(prop, '.'); dot >= 0 {
			prop = prop[dot+1:] // item1.TEL
		}
		decode := func(v string) string { return v }
		if quotedPrintable(params[1:]) {
			decode = decodeQuotedPrintable
		}
		switch {
		case prop == "BEGIN" && strings.EqualFold(strings.TrimSpace(value), "VCARD"):
			cur, fn = &Row{Line: starts[i]}, ""
			cards++
			if cards > MaxImportEntries {
				return nil, ErrImportTooMany
			}
		case cur == nil:
		case prop == "END" && strings.EqualFold(strings.TrimSpace(value), "VCARD"):
			if cur.Input.FirstName == "" && cur.Input.LastName == "" && fn != "" && cur.Input.Company != fn {
				cur.Input.FirstName, cur.Input.LastName = splitFN(fn)
			}
			out = append(out, *cur)
			cur = nil
		case prop == "N":
			parts := splitEscaped(value, ';')
			if len(parts) > 0 {
				cur.Input.LastName = unescape(decode(parts[0]))
			}
			if len(parts) > 1 {
				cur.Input.FirstName = unescape(decode(parts[1]))
			}
		case prop == "FN":
			fn = unescape(decode(value))
		case prop == "ORG":
			cur.Input.Company = unescape(decode(splitEscaped(value, ';')[0]))
		case prop == "EMAIL":
			if cur.Input.Email == "" {
				cur.Input.Email = unescape(decode(value))
			}
		case prop == "TEL":
			number := strings.TrimPrefix(strings.TrimSpace(decode(value)), "tel:")
			if semi := strings.IndexByte(number, ';'); semi >= 0 {
				number = number[:semi] // tel:+49...;ext=12
			}
			cur.Input.Numbers = addNumber(cur.Input.Numbers, telKind(params[1:]), number)
		}
	}
	if cards == 0 {
		return nil, ErrImportInvalid
	}
	return out, nil
}

// quotedPrintable reports whether a property's parameters say its value is
// quoted-printable, as phones write names with umlauts in vCard 2.1:
// ENCODING=QUOTED-PRINTABLE, or the bare word.
func quotedPrintable(params []string) bool {
	return slices.ContainsFunc(params, func(p string) bool {
		k, v, ok := strings.Cut(p, "=")
		if ok && !strings.EqualFold(k, "ENCODING") {
			return false
		}
		if !ok {
			v = k
		}
		return strings.EqualFold(strings.Trim(v, `"`), "QUOTED-PRINTABLE")
	})
}

// decodeQuotedPrintable reads a quoted-printable value: UTF-8, else
// Windows-1252 as in a CSV file. A value that is none stays as it is.
func decodeQuotedPrintable(v string) string {
	b, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(v)))
	if err == nil && !utf8.Valid(b) {
		b, err = charmap.Windows1252.NewDecoder().Bytes(b)
	}
	if err != nil {
		return v
	}
	return strings.NewReplacer("\r\n", " ", "\n", " ").Replace(string(b))
}

// telKind is the kind of a TEL from its parameters: TYPE=CELL, TYPE=work,voice,
// or vCard 2.1's bare CELL.
func telKind(params []string) string {
	var types []string
	for _, p := range params {
		k, v, ok := strings.Cut(p, "=")
		if !ok {
			types = append(types, strings.ToLower(k))
			continue
		}
		if strings.EqualFold(k, "TYPE") {
			for _, t := range strings.Split(strings.Trim(v, `"`), ",") {
				types = append(types, strings.ToLower(t))
			}
		}
	}
	has := func(t string) bool {
		for _, x := range types {
			if x == t {
				return true
			}
		}
		return false
	}
	switch {
	case has("fax"):
		return "fax"
	case has("cell") || has("mobile") || has("iphone"):
		return "mobile"
	case has("home"):
		return "home"
	case has("work"):
		return "work"
	case has("pager"):
		return "other"
	}
	return "work"
}

func splitFN(fn string) (first, last string) {
	fn = strings.TrimSpace(fn)
	if i := strings.LastIndexByte(fn, ' '); i > 0 {
		return fn[:i], fn[i+1:]
	}
	return "", fn
}

// splitEscaped splits at sep where it is not escaped with a backslash.
func splitEscaped(s string, sep byte) []string {
	var out []string
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s):
			b.WriteByte(s[i])
			b.WriteByte(s[i+1])
			i++
		case s[i] == sep:
			out = append(out, b.String())
			b.Reset()
		default:
			b.WriteByte(s[i])
		}
	}
	return append(out, b.String())
}

func unescape(s string) string {
	return strings.TrimSpace(strings.NewReplacer(`\,`, ",", `\;`, ";", `\n`, " ", `\N`, " ", `\\`, `\`).Replace(s))
}

func escape(s string) string {
	return strings.NewReplacer(`\`, `\\`, ",", `\,`, ";", `\;`, "\n", `\n`).Replace(s)
}

var vcardType = map[string]string{"work": "WORK,VOICE", "mobile": "CELL,VOICE", "home": "HOME,VOICE", "fax": "WORK,FAX", "other": "VOICE"}

// WriteVCard writes entries as vCard 3.0, which phones and address books
// read.
func WriteVCard(entries []Entry) []byte {
	var b strings.Builder
	for _, e := range entries {
		b.WriteString("BEGIN:VCARD\r\nVERSION:3.0\r\n")
		b.WriteString("N:" + escape(e.LastName) + ";" + escape(e.FirstName) + ";;;\r\n")
		b.WriteString("FN:" + escape(e.Name()) + "\r\n")
		if e.Company != "" {
			b.WriteString("ORG:" + escape(e.Company) + "\r\n")
		}
		if e.Email != "" {
			b.WriteString("EMAIL;TYPE=INTERNET:" + escape(e.Email) + "\r\n")
		}
		for _, n := range e.Numbers {
			b.WriteString("TEL;TYPE=" + vcardType[n.Kind] + ":" + n.Number + "\r\n")
		}
		b.WriteString("END:VCARD\r\n")
	}
	return []byte(b.String())
}

// DetectFormat names the format of a file by its content: vCard when it
// starts with BEGIN:VCARD, CSV otherwise.
func DetectFormat(data []byte) string {
	head := strings.ToUpper(strings.TrimSpace(string(bytes.TrimPrefix(data[:min(len(data), 64)], []byte(exportfile.BOM)))))
	if strings.HasPrefix(head, "BEGIN:VCARD") {
		return FormatVCard
	}
	return FormatCSV
}
