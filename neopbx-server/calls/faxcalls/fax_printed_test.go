//go:build calls

package faxcalls_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

// A fax printed with the desktop app's printer (docs/desktop-fax.md, #1083)
// on to the carrier: two documents printed in a row and joined into one
// fax, as **Add its pages to this fax** does, one an A4 letter and one a
// Letter page on its side, become the TIFF the app sends with
// POST /api/faxes. That TIFF goes out through Asterisk to the simulator's
// fax peer, over T.38 and as audio, and every page arrives as the printer
// made it. From the print dialog to that TIFF and from the window to the
// server, e2e/fax-printer.spec.ts and e2e/fax-installed.spec.ts cover it.

// printedPage is a page as a program prints it at 300 dpi: a frame at the
// printable area's edge, a heading, lines of "text" and a grey box.
func printedPage(w, h int) []byte {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	fill := func(x0, y0, x1, y1 int, c uint8) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetGray(x, y, color.Gray{Y: c})
			}
		}
	}
	m := 50 // 1/6 inch
	fill(m, m, w-m, m+6, 0)
	fill(m, h-m-6, w-m, h-m, 0)
	fill(m, m, m+6, h-m, 0)
	fill(w-m-6, m, w-m, h-m, 0)
	fill(200, 200, w/2, 260, 0)
	for line := 0; line < 40; line++ {
		y := 400 + line*60
		if y+30 > h-300 {
			break
		}
		for x := 200; x < w-200; x += 36 {
			if (x/36+line)%7 != 0 {
				fill(x, y, x+24, y+30, 0)
			}
		}
	}
	fill(w-700, h-600, w-250, h-300, 0x80)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// printedFax is what the app sends for the two printouts joined.
func printedFax(t *testing.T) ([]*document.Page, []byte) {
	t.Helper()
	jobs := faxprinter.NewJobs()
	jobs.Add(faxprinter.Document{Name: "Offer", Format: "image/jpeg", Data: printedPage(2480, 3508), Media: faxprinter.MediaA4})
	jobs.Add(faxprinter.Document{Name: "Price list", Format: "image/jpeg", Data: printedPage(3300, 2550), Media: faxprinter.MediaLetter})
	deadline := time.Now().Add(time.Minute)
	for len(jobs.List()) < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("%d printouts", len(jobs.List()))
		}
		time.Sleep(50 * time.Millisecond)
	}
	first := jobs.List()[0]
	must(t, jobs.JoinNext(first.ID, 50))
	p := jobs.Get(first.ID)
	if p == nil || len(p.Pages) != 2 {
		t.Fatalf("the joined printout: %+v", p)
	}
	return p.Pages, p.TIFF()
}

func sendPrinted(t *testing.T, t38 bool) {
	t.Parallel()
	pages, tiff := printedFax(t)
	results := make(chan engine.FaxResult, 1)
	pbx := calls.Start(t, faxSetup(t38, results, nil))
	ctx := faxContext(t)
	must(t, pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: map[string][]byte{"neopbx-fax/out.tif": tiff}}))
	to := carriersim.FaxNumber(1)
	if !t38 {
		to = carriersim.AudioFaxNumber(1)
	}
	id, err := pbx.Engine().SendFax(ctx, engine.FaxSendRequest{
		ExtensionID: "alice", Number: carriersim.National(to), File: "/var/lib/neopbx-fax/out.tif",
		Settings: engine.FaxSettings{ECM: true, StationID: "+49 30 23125101", Header: "NeoPBX call test", MaxDuration: 5 * time.Minute},
		Done:     func(r engine.FaxResult) { results <- r },
	})
	must(t, err)
	r := waitResult(t, ctx, results)
	if !r.Success || r.Pages != len(pages) || r.T38 != t38 {
		t.Fatalf("result %+v", r)
	}
	got, err := pbx.Carrier.WaitRecord(faxContext(t), func(rec carriersim.Record) bool { return rec.Number == carriersim.National(to) && rec.Fax != nil })
	must(t, err)
	if got.Fax.Status != "SUCCESS" || got.Fax.Pages != len(pages) {
		t.Fatalf("the simulator received %+v", got)
	}
	data, err := pbx.Carrier.ReadFile(ctx, got.Fax.File)
	must(t, err)
	samePages(t, pages, data)
	if _, err := pbx.WaitEnded(ctx, id); err != nil {
		t.Fatal(err)
	}
	pbx.AssertIdle(ctx)
}

func TestAPrintedFaxArrivesIntactAtTheCarrierOverT38(t *testing.T) { sendPrinted(t, true) }
func TestAPrintedFaxArrivesIntactAtTheCarrierAsAudio(t *testing.T) { sendPrinted(t, false) }
