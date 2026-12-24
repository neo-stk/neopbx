package paper

import (
	"bytes"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
)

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
				job, err := Lay([]*document.Page{tc.page}, info, Options{Format: format})
				if err != nil || job.Media != tc.want.Name {
					t.Fatalf("%s: %s %v", format, job.Media, err)
				}
				n, err := faxprinter.ReadDocument(format, job.Data, 5, func(p faxprinter.GrayPage) error {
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
	var read []*document.Page
	if _, err := document.ReadPDF(kept.Bytes(), document.ReceiveLimits, func(p *document.Page) error { read = append(read, p); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(read) != 1 || !bytes.Equal(read[0].Bits, page.Bits) || math.Abs(read[0].XRes-204) > 0.1 || math.Abs(read[0].YRes-196) > 0.1 {
		t.Fatalf("read back %d pages", len(read))
	}
	job, err := Lay(read, ipp.Info{Formats: []string{ipp.FormatPDF}, Copies: 1}, Options{})
	if err != nil || job.Format != ipp.FormatPDF {
		t.Fatal(job.Format, err)
	}
	if !bytes.Contains(job.Data, []byte("/MediaBox [0 0 595.28 841.89]")) {
		t.Error("the PDF is not A4")
	}
}

func TestCopiesAndBothSides(t *testing.T) {
	pages := []*document.Page{framed(400, 98), framed(400, 98), framed(400, 98)}
	info := ipp.Info{Formats: []string{ipp.FormatPWG}, Copies: 1, TwoSided: true, SheetBack: "rotated", PWG: []ipp.Resolution{{X: 150, Y: 150, Units: 3}}}
	job, err := Lay(pages, info, Options{TwoSided: true, Copies: 2})
	if err != nil || job.Copies != 1 || !job.TwoSided {
		t.Fatal(job.Copies, job.TwoSided, err)
	}
	// Three pages and an empty back, twice
	want := []string{"front", "back", "front", "empty", "front", "back", "front", "empty"}
	var got []string
	if _, err := faxprinter.ReadPWG(job.Data, 20, func(p faxprinter.GrayPage) error {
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
	if _, err := Lay([]*document.Page{framed(100, 98)}, ipp.Info{Formats: []string{"application/postscript"}}, Options{}); err != ErrFormat {
		t.Error(err)
	}
}
