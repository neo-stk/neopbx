package csvfile

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/exportfile"
)

var columns = []Column{{Field: "number", Names: []string{"DID"}}, {Field: "name"}}

func TestReadsWhatSpreadsheetsWrite(t *testing.T) {
	utf16 := []byte{0xff, 0xfe}
	for _, c := range "DID\tName\r\n1\tJörg\r\n" {
		utf16 = append(utf16, byte(c), byte(c>>8))
	}
	for name, data := range map[string][]byte{
		"UTF-8":                    []byte("DID,Name\n1,Jörg\n"),
		"UTF-8 with a mark":        []byte("\xef\xbb\xbfDID,Name\r\n1,Jörg\r\n"),
		"Windows-1252, semicolons": []byte("DID;Name\r\n1;J\xf6rg\r\n"),
		"UTF-16 with tabs":         utf16,
		"a separator in quotes":    []byte("\"DID\";\"Name\";\"a,b,c,d\"\n1;Jörg;x\n"),
	} {
		f, err := Read(data, 10)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		f.Bind(columns)
		if len(f.Rows) != 1 || f.Rows[0].Get("number") != "1" || f.Rows[0].Get("name") != "Jörg" {
			t.Errorf("%s: %+v", name, f.Rows)
		}
	}
}

func TestRowsKeepTheirLineAndTheirOwnColumnNames(t *testing.T) {
	f, err := Read([]byte("DID,Name,Colour\n\n1,\"two\nlines\"\n,,\n2,b,red\n"), 10)
	if err != nil {
		t.Fatal(err)
	}
	if ignored := f.Bind(columns); !reflect.DeepEqual(ignored, []string{"Colour"}) {
		t.Errorf("ignored: %v", ignored)
	}
	if len(f.Rows) != 2 || f.Rows[0].Line != 3 || f.Rows[1].Line != 6 || f.Rows[1].Column("number") != "DID" {
		t.Errorf("rows: %+v", f.Rows)
	}
}

func TestRefusesWhatIsTooMuchOrNoCSV(t *testing.T) {
	for name, c := range map[string]struct {
		data string
		want error
	}{
		"empty":          {"", ErrInvalid},
		"a program":      {"MZ\x00\x01", ErrInvalid},
		"an open quote":  {"a,b\n\"1,2\n", ErrInvalid},
		"a huge cell":    {"a\n" + strings.Repeat("x", maxCell+1), ErrInvalid},
		"many columns":   {strings.Repeat(",", maxColumns), ErrInvalid},
		"too many rows":  {"a\n1\n2\n3\n", ErrTooManyRows},
		"too many bytes": {strings.Repeat("a", MaxBytes+1), ErrTooLarge},
	} {
		if _, err := Read([]byte(c.data), 2); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A cell that looks like a formula is text, and what an export guarded
// comes back as it was.
func TestAFormulaIsText(t *testing.T) {
	for _, s := range []string{"=1+1", "@SUM(A1)", "-2", "'=x", "+4930"} {
		data, err := exportfile.CSV([]string{"name"}, [][]string{{exportfile.Text(s)}})
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range [][]byte{data, []byte("name\n" + s + "\n")} {
			f, err := Read(in, 1)
			if err != nil {
				t.Fatal(err)
			}
			f.Bind(columns)
			want := s
			if string(in[:3]) != exportfile.BOM {
				want = exportfile.UnText(s)
			}
			if got := f.Rows[0].Get("name"); got != want {
				t.Errorf("%q read as %q", s, got)
			}
		}
	}
}

func TestRoundedNumbers(t *testing.T) {
	for cell, want := range map[string]bool{"4.9E+11": true, "4,93023E+11": true, "4.9e11": true, "493023125001": false, "+493023125001": false, "": false, "E11": false} {
		if Rounded(cell) != want {
			t.Errorf("%q: %v", cell, !want)
		}
	}
}
