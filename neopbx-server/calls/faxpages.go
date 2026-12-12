//go:build calls

package calls

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// The fax pages of the call tests, which packages calls and faxcalls share
// (docs/call-tests.md).

// FaxTestPage is the page the tests send: a frame, boxes of every size and
// lines of "text", at the fine resolution.
func FaxTestPage(t testing.TB) (*document.Page, []byte) {
	t.Helper()
	p := document.NewPage(document.FaxWidth, document.A4Rows(document.FineYRes), document.FaxXRes, document.FineYRes)
	for x := 150; x < document.FaxWidth-150; x++ {
		for _, y := range []int{150, 151, p.Height - 150} {
			p.Set(x, y)
		}
	}
	for i := 0; i < 12; i++ {
		size := 10 + i*12
		for y := 300 + i*40; y < 300+i*40+size/4; y++ {
			for x := 200 + i*90; x < 200+i*90+size; x++ {
				p.Set(x, y)
			}
		}
	}
	for line := 0; line < 30; line++ {
		y := 900 + line*30
		for x := 200; x < 1500; x++ {
			if (x/7+line)%5 != 0 && (x/40)%6 != 0 {
				for dy := 0; dy < 12; dy++ {
					if (x+dy)%3 != 0 {
						p.Set(x, y+dy)
					}
				}
			}
		}
	}
	data, err := document.WriteTIFF([]*document.Page{p})
	if err != nil {
		t.Fatal(err)
	}
	return p, data
}

// SameFaxPage fails the test unless the received TIFF holds the page under
// the header line the sending fax machine prints (TSI and page number).
// Every row of the page must arrive as it was sent; below it the page may
// only be white, because a receiver may cut or pad the white end.
func SameFaxPage(t testing.TB, want *document.Page, got []byte) {
	t.Helper()
	SameFaxPages(t, []*document.Page{want}, got)
}

// SameFaxPages is SameFaxPage for every page of a fax, in order.
func SameFaxPages(t testing.TB, want []*document.Page, got []byte) {
	t.Helper()
	var pages []*document.Page
	info, err := document.ReadTIFF(got, document.ReceiveLimits, func(p *document.Page) error { pages = append(pages, p); return nil })
	if err != nil {
		t.Fatalf("the received TIFF does not read: %v", err)
	}
	if len(pages) != len(want) || info.BadRows != 0 {
		t.Fatalf("%d pages, want %d; %d bad rows", len(pages), len(want), info.BadRows)
	}
	for i := range want {
		if msg := FaxPageDiffers(want[i], pages[i]); msg != "" {
			t.Fatalf("page %d: %s", i+1, msg)
		}
	}
}

// FaxPageDiffers says how a received page differs from the one sent, "" when it does not.
func FaxPageDiffers(want, p *document.Page) string {
	if p.Width != want.Width {
		return fmt.Sprintf("width %d, want %d", p.Width, want.Width)
	}
	white := func(row []byte) bool {
		for _, b := range row {
			if b != 0 {
				return false
			}
		}
		return true
	}
	// The header is a band of rows at the top; the page follows it.
	best, bestDiff := -1, -1
	for offset := 0; offset <= 80 && offset < p.Height; offset++ {
		diff := 0
		for y := 0; y < want.Height; y++ {
			if offset+y >= p.Height {
				if !white(want.Row(y)) {
					diff++
				}
				continue
			}
			if string(p.Row(offset+y)) != string(want.Row(y)) {
				diff++
			}
		}
		for y := offset + want.Height; y < p.Height; y++ {
			if !white(p.Row(y)) {
				diff++
			}
		}
		if bestDiff < 0 || diff < bestDiff {
			best, bestDiff = offset, diff
		}
	}
	if bestDiff != 0 {
		return fmt.Sprintf("%d rows of the page differ at best (header of %d rows, height %d, sent %d)", bestDiff, best, p.Height, want.Height)
	}
	header := false
	for y := 0; y < best; y++ {
		header = header || !white(p.Row(y))
	}
	if !header {
		return fmt.Sprintf("no header line above the page (offset %d)", best)
	}
	return ""
}

// FaxContext is long enough for a page at the slowest speed on a busy
// machine.
func FaxContext(t testing.TB) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

func WaitFaxResult(t testing.TB, ctx context.Context, results chan engine.FaxResult) engine.FaxResult {
	t.Helper()
	select {
	case r := <-results:
		return r
	case <-ctx.Done():
		t.Fatal("no fax result")
	}
	return engine.FaxResult{}
}
