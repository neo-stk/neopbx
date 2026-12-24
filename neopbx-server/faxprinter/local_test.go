//go:build !windows

package faxprinter

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp/ipptest"
)

// localOn is a computer whose CUPS is a scripted printer.
func localOn(t *testing.T, dir string) (*Local, *ipptest.Printer) {
	t.Helper()
	p := ipptest.New(t, false)
	p.Handler = func(_ http.ResponseWriter, r *http.Request) bool {
		r.URL.Path = strings.Replace(r.URL.Path, "/printers/office", "/ipp/print", 1)
		return false
	}
	dial := func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", p.Address())
	}
	return &Local{Dir: dir, system: localCUPS{dial: dial, as: "clara"}, pause: 5 * time.Millisecond}, p
}

func faxPDF(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	w := document.NewPDF(&b)
	pg := document.NewPage(document.FaxWidth, 400, document.FaxXRes, document.FineYRes)
	pg.Set(20, 20)
	if err := w.AddPage(pg); err != nil {
		t.Fatal(err)
	}
	if err := w.Close("Fax", time.Time{}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func printLocal(t *testing.T, l *Local, d time.Duration) []LocalState {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	var got []LocalState
	_ = l.Print(ctx, LocalJob{ID: "7", Printer: "office", Copies: 1, PDF: faxPDF(t)}, func(s LocalState) { got = append(got, s) })
	return got
}

func TestAComputerPrintsAJobOnce(t *testing.T) {
	dir := t.TempDir()
	l, p := localOn(t, dir)
	if got := printLocal(t, l, 5*time.Second); len(got) == 0 || got[len(got)-1] != (LocalState{localPrinted, ""}) {
		t.Fatalf("%v", got)
	}
	// The server repeats it after a lost answer, also to the app started anew
	again := &Local{Dir: dir, system: l.system, pause: l.pause}
	if got := printLocal(t, again, 5*time.Second); !slices.Equal(got, []LocalState{{localPrinted, ""}}) || p.Count() != 1 {
		t.Errorf("a second time: %v, %d came out", got, p.Count())
	}
}

func TestAComputerThatStopsInTheMiddle(t *testing.T) {
	for name, tc := range map[string]struct {
		lose  []uint16
		stops time.Duration
	}{
		"after the document, without an answer": {[]uint16{ipp.OpSendDocument, ipp.OpGetJobAttributes}, 200 * time.Millisecond},
		"after the job was made":                {[]uint16{ipp.OpCreateJob}, 200 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			l, p := localOn(t, dir)
			p.Set(func(p *ipptest.Printer) {
				for _, op := range tc.lose {
					p.Lose[op] = true
				}
			})
			printLocal(t, l, tc.stops)
			p.Set(func(p *ipptest.Printer) { p.Lose = map[uint16]bool{} })
			got := printLocal(t, l, 5*time.Second)
			if len(got) == 0 || got[len(got)-1].State != localPrinted || p.Count() != 1 {
				t.Errorf("%v, %d came out", got, p.Count())
			}
		})
	}
}

func TestAComputersPrinterWithoutPaper(t *testing.T) {
	l, p := localOn(t, t.TempDir())
	p.Set(func(p *ipptest.Printer) { p.State, p.Reasons = 5, []string{"media-empty-error"} })
	if got := printLocal(t, l, 150*time.Millisecond); !slices.Equal(got, []LocalState{{localPrinting, "no_paper"}}) || len(p.Jobs) != 0 {
		t.Errorf("%v, %d jobs", got, len(p.Jobs))
	}
}

func TestAComputerKeepsItsNumberWithItsJournal(t *testing.T) {
	dir := t.TempDir()
	l, _ := localOn(t, dir)
	first, _, _, _ := l.Offer(context.Background())
	second, _, _, _ := l.Offer(context.Background())
	other, _ := localOn(t, t.TempDir())
	third, _, _, _ := other.Offer(context.Background())
	if len(first) != 32 || first != second || first == third {
		t.Errorf("%s, %s, %s", first, second, third)
	}
}

// A fax the print system refuses each time ends, so the next one gets its turn;
// a busy one is waited for.
func TestAFaxTheComputerRefusesEnds(t *testing.T) {
	l, p := localOn(t, t.TempDir())
	p.Set(func(p *ipptest.Printer) { p.Refuse[ipp.OpSendDocument] = 0x0408 })
	if got := printLocal(t, l, 5*time.Second); len(got) == 0 || got[len(got)-1] != (LocalState{localFailed, "gave_up"}) || p.Count() != 0 {
		t.Errorf("%v, %d came out", got, p.Count())
	}
	busy, p := localOn(t, t.TempDir())
	p.Set(func(p *ipptest.Printer) { p.Refuse[ipp.OpSendDocument] = 0x0507 })
	if got := printLocal(t, busy, 400*time.Millisecond); len(got) == 0 || got[len(got)-1].final() {
		t.Errorf("busy: %v", got)
	}
}
