package pdfdoc

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/pdfdoc/pdftest"
)

// TestTableRepeatsItsHeadersOnEveryPage: a table longer than a page
// carries its headers at the top of each page, and every row's cells are
// in the document once.
func TestTableRepeatsItsHeadersOnEveryPage(t *testing.T) {
	d, err := New(Options{Paper: "A4", Language: "en", Landscape: true})
	if err != nil {
		t.Fatal(err)
	}
	rows := make([][]string, 120)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("Extension %d", 200+i), strconv.Itoa(i * 3)}
	}
	d.Table([]Column{{Header: "Extension", Weight: 3}, {Header: "Calls", End: true}}, rows, 9)
	if d.Pages() < 2 {
		t.Fatalf("120 rows took %d page", d.Pages())
	}
	pdf, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := pdftest.Texts(pdf)
	if err != nil {
		t.Fatal(err)
	}
	headers := 0
	seen := map[string]int{}
	for _, s := range texts {
		if s == "Extension" {
			headers++
		}
		seen[s]++
	}
	if headers != d.Pages() {
		t.Errorf("headers on %d of %d pages", headers, d.Pages())
	}
	for i := range rows {
		if seen[rows[i][0]] != 1 {
			t.Errorf("%q is in the document %d times", rows[i][0], seen[rows[i][0]])
		}
	}
	// landscape A4: the media box is wider than high
	if !strings.Contains(string(pdf), "/MediaBox [0 0 841.89 595.28]") {
		t.Error("the page is not on its side")
	}
}

var placement = regexp.MustCompile(`/ActualText <FEFF([0-9A-F]*)> >> BDC\nBT [0-9.]+ g\n/F\d+ [0-9.]+ Tf\n1 0 0 1 ([0-9.]+) `)

// firstX is where the line with text s starts on the page.
func firstX(t *testing.T, pdf []byte, s string) float64 {
	t.Helper()
	content, err := pdftest.Content(pdf)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ToUpper(fmt.Sprintf("%x", utf16BE(s)))
	for _, m := range placement.FindAllStringSubmatch(content, -1) {
		if m[1] == want {
			x, _ := strconv.ParseFloat(m[2], 64)
			return x
		}
	}
	t.Fatalf("%q is not on the page", s)
	return 0
}

func utf16BE(s string) []byte {
	var out []byte
	for _, r := range s {
		out = append(out, byte(r>>8), byte(r))
	}
	return out
}

// TestTableSetsNumbersAtTheColumnEnd: a column marked End puts its text at
// the right edge, so a short and a long number end at the same place;
// in a right-to-left document the first column is on the right.
func TestTableSetsNumbersAtTheColumnEnd(t *testing.T) {
	d, err := New(Options{Paper: "A4", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	d.Table([]Column{{Header: "Name"}, {Header: "Calls", End: true}}, [][]string{{"Alpha", "7"}, {"Beta", "12345"}}, 10)
	pdf, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	short, long := firstX(t, pdf, "7"), firstX(t, pdf, "12345")
	if long >= short {
		t.Errorf("12345 starts at %.1f, 7 at %.1f: the numbers do not end together", long, short)
	}
	if a, b := firstX(t, pdf, "Alpha"), firstX(t, pdf, "Beta"); a != b {
		t.Errorf("names start at %.1f and %.1f", a, b)
	}

	r, err := New(Options{Paper: "A4", Language: "ar", RTL: true})
	if err != nil {
		t.Fatal(err)
	}
	r.Table([]Column{{Header: "Name"}, {Header: "Calls", End: true}}, [][]string{{"Alpha", "7"}}, 10)
	pdf, err = r.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if name, calls := firstX(t, pdf, "Alpha"), firstX(t, pdf, "7"); name <= calls {
		t.Errorf("right to left: the first column at %.1f is not right of the second at %.1f", name, calls)
	}
}
