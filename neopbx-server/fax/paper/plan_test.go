package paper

import (
	"errors"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
)

// Whatever paper a printer names, a page takes a bounded number of sheets.
func TestAPageTakesFewSheetsOnAnyPaper(t *testing.T) {
	for name, tc := range map[string]struct {
		width, height, margin, page float64
		sheets                      int
	}{
		"no room":                   {5, 2, 1, 20, 0},
		"less than what repeats":    {5, 2.27, 1, 20, 1},
		"little more than repeats":  {5, 2.5, 1, 20, 1},
		"a small label":             {4, 6, 0.2, 20, 0},
		"A4":                        {8.27, 11.69, 0.2, 20, 2},
		"a page as long as a house": {8.27, 11.69, 0.2, 900, 1},
	} {
		t.Run(name, func(t *testing.T) {
			pages := document.PageList{document.NewPage(document.FaxWidth, int(tc.page*98), document.FaxXRes, 98)}
			media := ipp.Media{Name: "custom", Width: tc.width, Height: tc.height}
			info := ipp.Info{Formats: []string{ipp.FormatPDF}, Default: media, Ready: []ipp.Media{media}, MarginX: 0.2, MarginY: tc.margin, Copies: 1}
			job, err := Lay(pages, info, Options{})
			if name == "no room" {
				if !errors.Is(err, ErrFormat) {
					t.Errorf("%d sheets, %v", job.Sheets, err)
				}
				return
			}
			if err != nil || job.Sheets < 1 || job.Sheets > most || tc.sheets > 0 && job.Sheets != tc.sheets {
				t.Errorf("%d sheets, want %d: %v", job.Sheets, tc.sheets, err)
			}
		})
	}
}
