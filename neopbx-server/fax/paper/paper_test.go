package paper_test

import (
	"bytes"
	"errors"
	"io"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/paper"
	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
)

// edge is the border every sheet keeps, in inches.
const edge = 0.17

// framed is a fax page with a line along each edge, so a cut shows, and a
// block in its upper left quarter, so a turn shows.
func framed(rows int, yres float64) *document.Page {
	p := document.NewPage(document.FaxWidth, rows, document.FaxXRes, yres)
	for x := 0; x < p.Width; x++ {
		for d := 0; d < 3; d++ {
			p.Set(x, d)
			p.Set(x, rows-1-d)
		}
	}
	for y := 0; y < rows; y++ {
		for d := 0; d < 3; d++ {
			p.Set(d, y)
			p.Set(p.Width-1-d, y)
		}
	}
	for y := rows / 8; y < rows/4; y++ {
		for x := p.Width / 8; x < p.Width/4; x++ {
			p.Set(x, y)
		}
	}
	return p
}

func written(t *testing.T, job ipp.Job) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := job.Write(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// inked is the box of black dots on a drawn sheet, in inches, and how much of
// the upper left quarter and of the lower right one is black.
func inked(p faxprinter.GrayPage) (left, top, right, bottom, first, last float64) {
	left, top = math.Inf(1), math.Inf(1)
	for y := 0; y < p.Height; y++ {
		for x := 0; x < p.Width; x++ {
			if p.Pix[y*p.Width+x] > 127 {
				continue
			}
			fx, fy := float64(x)/p.XDPI, float64(y)/p.YDPI
			left, top, right, bottom = min(left, fx), min(top, fy), max(right, fx), max(bottom, fy)
			if x < p.Width/2 && y < p.Height/2 {
				first++
			}
			if x >= p.Width/2 && y >= p.Height/2 {
				last++
			}
		}
	}
	return
}

func TestAFaxFitsThePaperWhole(t *testing.T) {
	for name, tc := range map[string]struct {
		ready []ipp.Media
		types []string
		page  *document.Page
		want  ipp.Media
	}{
		"A4 loaded":                 {[]ipp.Media{ipp.A4}, []string{"black_1"}, framed(2291, 196), ipp.A4},
		"Letter loaded":             {[]ipp.Media{ipp.Letter}, []string{"sgray_8"}, framed(2291, 196), ipp.Letter},
		"both, an A4 fax":           {[]ipp.Media{ipp.Letter, ipp.A4}, []string{"srgb_8"}, framed(2291, 196), ipp.A4},
		"both, a Letter fax":        {[]ipp.Media{ipp.A4, ipp.Letter}, []string{"black_1"}, framed(2156, 196), ipp.Letter},
		"nothing known, normal fax": {nil, nil, framed(1146, 98), ipp.A4},
	} {
		t.Run(name, func(t *testing.T) {
			info := ipp.Info{Formats: []string{ipp.FormatPWG, ipp.FormatURF}, Ready: tc.ready, PWGTypes: tc.types, Copies: 1,
				PWG: []ipp.Resolution{{X: 300, Y: 300, Units: 3}}, URF: []string{"W8", "RS300"}}
			for _, format := range []string{ipp.FormatPWG, ipp.FormatURF} {
				job, err := paper.Lay(document.PageList{tc.page}, info, paper.Options{Format: format})
				if err != nil || job.Media != tc.want.Name {
					t.Fatalf("%s: %s %v", format, job.Media, err)
				}
				n, err := faxprinter.ReadDocument(format, written(t, job), 5, func(p faxprinter.GrayPage) error {
					l, top, r, b, _, _ := inked(p)
					w, h := float64(p.Width)/p.XDPI, float64(p.Height)/p.YDPI
					if math.Abs(w-tc.want.Width) > 0.01 || math.Abs(h-tc.want.Height) > 0.01 {
						t.Errorf("%s: a sheet of %.2f by %.2f", format, w, h)
					}
					if l < edge-0.01 || top < edge-0.01 || w-r < edge-0.01 || h-b < edge-0.01 {
						t.Errorf("%s: ink from %.2f, %.2f to %.2f, %.2f", format, l, top, r, b)
					}
					// All four edges are there and in the fax's proportions
					want := float64(tc.page.Height) / tc.page.YRes / (float64(tc.page.Width) / tc.page.XRes)
					if got := (b - top) / (r - l); math.Abs(got-want) > 0.01 {
						t.Errorf("%s: proportions %.3f, want %.3f", format, got, want)
					}
					return nil
				})
				if err != nil || n != 1 {
					t.Errorf("%s: %d pages, %v", format, n, err)
				}
			}
		})
	}
}

func TestThePDFHoldsTheFaxDotForDot(t *testing.T) {
	page := framed(2291, 196)
	var kept bytes.Buffer
	w := document.NewPDF(&kept)
	if err := w.AddPage(page); err != nil {
		t.Fatal(err)
	}
	if err := w.Close("Fax", time.Time{}); err != nil {
		t.Fatal(err)
	}
	read, err := document.OpenPDF(bytes.NewReader(kept.Bytes()), int64(kept.Len()), document.ReceiveLimits)
	if err != nil || read.Len() != 1 {
		t.Fatal(err)
	}
	if p, err := read.Page(0); err != nil || !bytes.Equal(p.Bits, page.Bits) || math.Abs(p.XRes-204) > 0.1 || math.Abs(p.YRes-196) > 0.1 {
		t.Fatalf("read back another page: %v", err)
	}
	job, err := paper.Lay(read, ipp.Info{Formats: []string{ipp.FormatPDF}, Copies: 1}, paper.Options{})
	if err != nil || job.Format != ipp.FormatPDF {
		t.Fatal(job.Format, err)
	}
	if !bytes.Contains(written(t, job), []byte("/MediaBox [0 0 595.28 841.89]")) {
		t.Error("the PDF is not A4")
	}
}

func TestCopiesAndBothSides(t *testing.T) {
	pages := document.PageList{framed(400, 98), framed(400, 98), framed(400, 98)}
	info := ipp.Info{Formats: []string{ipp.FormatPWG}, Copies: 1, TwoSided: true, SheetBack: "rotated", PWG: []ipp.Resolution{{X: 150, Y: 150, Units: 3}}}
	job, err := paper.Lay(pages, info, paper.Options{TwoSided: true, Copies: 2})
	if err != nil || job.Copies != 1 || !job.TwoSided {
		t.Fatal(job.Copies, job.TwoSided, err)
	}
	// Three pages and an empty back, twice
	want := []string{"front", "back", "front", "empty", "front", "back", "front", "empty"}
	var got []string
	if _, err := faxprinter.ReadPWG(written(t, job), 20, func(p faxprinter.GrayPage) error {
		switch _, _, _, _, first, last := inked(p); {
		case first+last == 0:
			got = append(got, "empty")
		case first > last:
			got = append(got, "front")
		default:
			got = append(got, "back")
		}
		return nil
	}); err != nil || !slices.Equal(got, want) {
		t.Errorf("%v, %v", got, err)
	}
}

func TestNoFormat(t *testing.T) {
	if _, err := paper.Lay(document.PageList{framed(100, 98)}, ipp.Info{Formats: []string{"application/postscript"}}, paper.Options{}); err != paper.ErrFormat {
		t.Error(err)
	}
}

// A page much longer than the paper goes over several sheets in its own size,
// and one a little longer still fits one.
func TestALongPageGoesOverSeveralSheets(t *testing.T) {
	info := ipp.Info{Formats: []string{ipp.FormatPWG}, Ready: []ipp.Media{ipp.A4}, PWGTypes: []string{"black_1"}, Copies: 1, PWG: []ipp.Resolution{{X: 300, Y: 300, Units: 3}}}
	for name, tc := range map[string]struct {
		inches float64
		sheets int
	}{"A4": {11.69, 1}, "a tenth longer": {12.8, 1}, "a third longer": {15.6, 2}, "nearly three pages": {33, 3}} {
		t.Run(name, func(t *testing.T) {
			// A short line every half inch, each at its own place, so none is lost
			// or counted for another
			page := document.NewPage(document.FaxWidth, int(tc.inches*196), document.FaxXRes, 196)
			lines := int(tc.inches*2) - 1
			for i := range lines {
				for y := range 6 {
					for x := range 16 {
						page.Set(20+i*24+x, (i+1)*98+y)
					}
				}
			}
			job, err := paper.Lay(document.PageList{page}, info, paper.Options{})
			if err != nil {
				t.Fatal(err)
			}
			seen := make([]int, lines)
			n, err := faxprinter.ReadPWG(written(t, job), 20, func(p faxprinter.GrayPage) error {
				// As wide as any other page, unless one sheet has to do
				scale := (8.27 - 2*edge) / (float64(document.FaxWidth) / document.FaxXRes)
				if tc.sheets == 1 {
					scale = min(scale, (11.69-2*edge)/tc.inches)
				}
				left := (8.27 - float64(document.FaxWidth)/document.FaxXRes*scale) / 2
				for i := range lines {
					x := int((left + float64(20+i*24+8)/document.FaxXRes*scale) * p.XDPI)
					for y := range p.Height {
						if p.Pix[y*p.Width+x] < 128 {
							seen[i]++
							break
						}
					}
				}
				return nil
			})
			if err != nil || n != tc.sheets {
				t.Errorf("%d sheets, want %d: %v", n, tc.sheets, err)
			}
			for i, times := range seen {
				if times == 0 {
					t.Errorf("line %d of %d is on no sheet", i+1, lines)
				}
			}
		})
	}
}

func TestABrokenPageEndsTheDocument(t *testing.T) {
	var kept bytes.Buffer
	w := document.NewPDF(&kept)
	for range 2 {
		if err := w.AddPage(framed(400, 98)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close("Fax", time.Time{}); err != nil {
		t.Fatal(err)
	}
	raw := kept.Bytes()
	at := bytes.LastIndex(raw, []byte("/FlateDecode"))
	at += bytes.Index(raw[at:], []byte("stream\n")) + 7
	copy(raw[at:], make([]byte, 40))
	pages, err := document.OpenPDF(bytes.NewReader(raw), int64(len(raw)), document.ReceiveLimits)
	if err != nil || pages.Len() != 2 {
		t.Fatal(err)
	}
	for _, format := range []string{ipp.FormatPDF, ipp.FormatPWG, ipp.FormatURF} {
		job, err := paper.Lay(pages, ipp.Info{Formats: []string{format}, Copies: 1}, paper.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := job.Write(io.Discard); !errors.Is(err, document.ErrCorrupt) {
			t.Errorf("%s: %v", format, err)
		}
	}
}
