//go:build windows

package faxprinter

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// intoAFile offers the printer that writes files too, which the tests print on.
type intoAFile struct{ localWindows }

func (w intoAFile) Printers(context.Context) ([]LocalPrinter, error) { return w.list(printerEnumLocal) }

// A fax goes through the Windows print system onto paper: here into a file,
// with the driver every Windows has.
func TestWindowsPrintsAFax(t *testing.T) {
	const printer = "Microsoft Print to PDF"
	out := filepath.Join(t.TempDir(), "paper.pdf")
	w := localWindows{output: out}
	list, err := w.list(printerEnumLocal)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list, func(p LocalPrinter) bool { return p.Name == printer }) {
		t.Skip("this Windows has no " + printer)
	}
	if offered, err := w.Printers(context.Background()); err != nil || slices.ContainsFunc(offered, func(p LocalPrinter) bool { return p.Name == printer }) {
		t.Errorf("a printer that writes files is offered: %v %v", offered, err)
	}
	var fax bytes.Buffer
	pdf := document.NewPDF(&fax)
	for range 2 {
		pg := document.NewPage(document.FaxWidth, document.A4Rows(document.FineYRes), document.FaxXRes, document.FineYRes)
		for x := 100; x < 1600; x++ {
			pg.Set(x, 300)
		}
		if err := pdf.AddPage(pg); err != nil {
			t.Fatal(err)
		}
	}
	if err := pdf.Close("Fax", time.Time{}); err != nil {
		t.Fatal(err)
	}
	l := &Local{Dir: t.TempDir(), system: intoAFile{w}, pause: 200 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var got []LocalState
	if err := l.Print(ctx, LocalJob{ID: "9-0123456789ab", Printer: printer, Copies: 1, PDF: fax.Bytes()}, func(s LocalState) { got = append(got, s) }); err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[len(got)-1].State != localPrinted {
		t.Errorf("it went %v", got)
	}
	var paper []byte
	for range 50 {
		if paper, err = os.ReadFile(out); err == nil && bytes.Contains(paper, []byte("%%EOF")) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !bytes.HasPrefix(paper, []byte("%PDF-")) {
		t.Fatalf("no paper: %d bytes, %v", len(paper), err)
	}
	if n := bytes.Count(paper, []byte("/Type/Page")) - bytes.Count(paper, []byte("/Type/Pages")) + bytes.Count(paper, []byte("/Type /Page")) - bytes.Count(paper, []byte("/Type /Pages")); n != 0 && n != 2 {
		t.Errorf("%d pages came out, want 2", n)
	}
}

func TestWhatWindowsSaysOfAJob(t *testing.T) {
	for status, want := range map[uint32]LocalState{
		0: {localPrinting, ""}, 0x10: {localPrinting, ""}, jobPaperOut | jobError: {localPrinting, "no_paper"}, jobOffline: {localPrinting, "unreachable"},
		jobPrinted: {localPrinted, ""}, jobDeleting: {localFailed, "cancelled_there"}, jobPaused: {localPrinting, "stopped"},
	} {
		if got := windowsJobState(status); got != want {
			t.Errorf("0x%x: %v, want %v", status, got, want)
		}
	}
}
