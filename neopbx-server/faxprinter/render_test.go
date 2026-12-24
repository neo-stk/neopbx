package faxprinter

import (
	"errors"
	"strings"
	"testing"
)

type fakeDrawer struct {
	pages     int
	err       error
	pdf, into string
}

func (f *fakeDrawer) warmUp() error { return nil }

func (f *fakeDrawer) render(pdf, out string, _ int) (int, error) {
	f.pdf, f.into = pdf, out
	return f.pages, f.err
}

// What the render command prints is what the printer reads: the pages, or why there are none.
func TestTheRenderCommandAnswersWhatItDrew(t *testing.T) {
	const request = "C:\\spool dir\\printout.pdf\tC:\\out dir\n"
	for name, c := range map[string]struct {
		drawer *fakeDrawer
		load   error
		input  string
		want   string
	}{
		"pages":      {&fakeDrawer{pages: 2}, nil, request, "READY\nPAGES 2\n"},
		"too many":   {&fakeDrawer{err: ErrSpoolTooManyPages}, nil, request, "READY\nTOOMANY\n"},
		"broken PDF": {&fakeDrawer{err: errors.New("not\na PDF")}, nil, request, "READY\nFAILED not a PDF\n"},
		"no Windows": {nil, errors.New("no renderer"), request, "FAILED no renderer\n"},
		"no request": {&fakeDrawer{}, nil, "", "READY\n"},
		"half of it": {&fakeDrawer{}, nil, "C:\\a.pdf\n", "READY\nFAILED no printout named\n"},
	} {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			serveRender(strings.NewReader(c.input), &out, func() (pdfDrawer, error) {
				if c.load != nil {
					return nil, c.load
				}
				return c.drawer, nil
			})
			if out.String() != c.want {
				t.Fatalf("said %q, want %q", out.String(), c.want)
			}
			if name == "pages" && (c.drawer.pdf != `C:\spool dir\printout.pdf` || c.drawer.into != `C:\out dir`) {
				t.Fatalf("drew %q into %q", c.drawer.pdf, c.drawer.into)
			}
		})
	}
}
