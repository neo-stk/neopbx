package faxprinter

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/fax/document"
)

var updateGolden = flag.Bool("update", false, "write testdata/golden-pages.json anew")

func pagesOf(t *testing.T, format string, doc []byte) []GrayPage {
	t.Helper()
	var out []GrayPage
	if _, err := ReadDocument(format, doc, MaxPages, func(g GrayPage) error { out = append(out, g); return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPWGRasterAndURFReadToThePixelsThatWerePrinted(t *testing.T) {
	page := framedPage(2, 3, 100, 0)
	for _, kind := range []string{"sgray_8", "black_1", "srgb_8"} {
		g := pagesOf(t, "image/pwg-raster", pwgRaster([]testPage{page}, kind))[0]
		if g.Width != 200 || g.Height != 300 || g.XDPI != 100 {
			t.Fatalf("%s: %dx%d at %v", kind, g.Width, g.Height, g.XDPI)
		}
		for _, xy := range [][2]int{{17, 17}, {100, 17}, {40, 40}, {100, 150}, {5, 5}} {
			if got, want := g.Pix[xy[1]*g.Width+xy[0]], page.at(xy[0], xy[1]); got != want {
				t.Errorf("%s at %v: %d, want %d", kind, xy, got, want)
			}
		}
	}
	gs := pagesOf(t, "image/urf", urf([]testPage{page, page}))
	if len(gs) != 2 || gs[0].Pix[40*200+40] != 0 || gs[0].Pix[150*200+100] != 255 {
		t.Fatalf("URF: %d pages", len(gs))
	}
}

func TestHostileRasterIsRefused(t *testing.T) {
	good := pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8")
	each := func(GrayPage) error { return nil }
	big := append([]byte(nil), good...)
	big[4+372], big[4+373] = 0x7f, 0xff
	if _, err := ReadPWG(big, MaxPages, each); !errors.Is(err, ErrRaster) {
		t.Errorf("a page too large: %v", err)
	}
	if _, err := ReadPWG(good[:len(good)-10], MaxPages, each); !errors.Is(err, ErrRaster) {
		t.Errorf("data that ends early: %v", err)
	}
	run := append([]byte(nil), good...)
	run[4+pwgHeader+1] = 127 // a run of 128 pixels on a line of 100
	if _, err := ReadPWG(run, MaxPages, each); !errors.Is(err, ErrRaster) {
		t.Errorf("a run past the line: %v", err)
	}
	three := pwgRaster([]testPage{framedPage(1, 1, 100, 0), framedPage(1, 1, 100, 0), framedPage(1, 1, 100, 0)}, "sgray_8")
	if _, err := ReadPWG(three, 2, each); !errors.Is(err, ErrTooManyPages) {
		t.Errorf("more pages than allowed: %v", err)
	}
	if Sniff([]byte("%PDF-1.7")) != "" || Sniff(good) != "image/pwg-raster" || Sniff([]byte{0xff, 0xd8, 0xff, 0xe0}) != "image/jpeg" {
		t.Error("sniffing")
	}
}

// inked is the bounding box of a page's black pixels.
func inked(p *document.Page) (left, right, top, bottom int) {
	left, top = p.Width, p.Height
	right, bottom = -1, -1
	for y := 0; y < p.Height; y++ {
		for x := 0; x < p.Width; x++ {
			if p.Black(x, y) {
				left, right, top, bottom = min(left, x), max(right, x), min(top, y), max(bottom, y)
			}
		}
	}
	return
}

func TestAnA4PageKeepsItsSizeAndItsMarginsOnTheFaxLine(t *testing.T) {
	g := pagesOf(t, "image/pwg-raster", pwgRaster([]testPage{framedPage(8.27, 11.69, 300, 0)}, "sgray_8"))[0]
	p := FaxPage(g)
	if p.Width != document.FaxWidth || p.Height != document.A4Rows(document.FineYRes) || p.YRes != document.FineYRes {
		t.Fatalf("%dx%d at %v", p.Width, p.Height, p.YRes)
	}
	left, right, top, bottom := inked(p)
	a4 := 8.27 * 204
	centre := (document.FaxWidth - int(a4+0.5)) / 2
	// The frame 1/6 inch in: about 34 pixels across, 33 rows down
	if left < centre+30 || left > centre+38 || document.FaxWidth-1-right < centre+30 || top < 28 || p.Height-1-bottom < 28 {
		t.Fatalf("the frame at %d..%d, %d..%d", left, right, top, bottom)
	}
}

func TestALetterPageIsScaledToFitTheFaxLineWhole(t *testing.T) {
	g := pagesOf(t, "image/pwg-raster", pwgRaster([]testPage{framedPage(8.5, 11, 300, 0)}, "sgray_8"))[0]
	p := FaxPage(g)
	left, right, _, bottom := inked(p)
	if left < 25 || document.FaxWidth-1-right < 25 {
		t.Fatalf("the frame at %d..%d is cut", left, right)
	}
	if h := float64(bottom) / document.FineYRes; h < 10.6 || h > 11 {
		t.Fatalf("the frame ends at %.2f inches", h)
	}
}

func TestALandscapePageStandsUpright(t *testing.T) {
	portrait := framedPage(8.27, 11.69, 150, 0)
	land := &document.Gray{Width: portrait.height, Height: portrait.width, Pix: make([]uint8, portrait.width*portrait.height)}
	for y := 0; y < land.Height; y++ {
		for x := 0; x < land.Width; x++ {
			land.Pix[y*land.Width+x] = portrait.at(land.Height-1-y, x)
		}
	}
	up := &document.Gray{Width: portrait.width, Height: portrait.height, Pix: make([]uint8, portrait.width*portrait.height)}
	for i := range up.Pix {
		up.Pix[i] = portrait.at(i%portrait.width, i/portrait.width)
	}
	a := FaxPage(GrayPage{land, 150, 150})
	b := FaxPage(GrayPage{up, 150, 150})
	al, _, at, ab := inked(a)
	bl, _, bt, bb := inked(b)
	if abs(al-bl) > 3 || abs(at-bt) > 3 || abs(ab-bb) > 3 {
		t.Fatalf("turned: %d,%d..%d; upright: %d,%d..%d", al, at, ab, bl, bt, bb)
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func TestThePrintoutGoesToTheServerAsATIFFItReadsPageByPage(t *testing.T) {
	doc := pwgRaster([]testPage{framedPage(8.27, 11.69, 150, 0), framedPage(8.27, 11.69, 150, 1), framedPage(8.5, 11, 150, 2)}, "sgray_8")
	p, err := Convert(Document{Name: "Offer", Format: "image/pwg-raster", Data: doc})
	if err != nil {
		t.Fatal(err)
	}
	var got []*document.Page
	if _, err := document.ReadTIFF(p.TIFF(), document.ReceiveLimits, func(pg *document.Page) error { got = append(got, pg); return nil }); err != nil {
		t.Fatalf("the server's reader: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("%d pages", len(got))
	}
	// The bar on page i is i+1 sixths of an inch: the pages are there and in order
	for i, pg := range got {
		y := int(4.5 / 6 * document.FineYRes)
		run, best := 0, 0
		for x := 0; x < pg.Width; x++ {
			if pg.Black(x, y) {
				run++
				best = max(best, run)
			} else {
				run = 0
			}
		}
		if n := (best + 17) / 34; n != i+1 {
			t.Errorf("page %d: a bar of %d pixels", i+1, best)
		}
	}
	// The window gets each page at the fax's own resolution, readable
	j := NewJobs()
	for n := 1; n <= 3; n++ {
		img, err := png.Decode(bytes.NewReader(j.PagePNG(p, n)))
		if err != nil || img.Bounds().Dx() != document.FaxWidth || img.Bounds().Dy() < 2200 {
			t.Fatalf("page %d drawn %v: %v", n, img, err)
		}
	}
	if j.PagePNG(p, 0) != nil || j.PagePNG(p, 4) != nil {
		t.Error("a page that is not there")
	}
}

func TestAPhotoIsDrawnAsDots(t *testing.T) {
	g := &document.Gray{Width: 400, Height: 400, Pix: make([]uint8, 400*400)}
	for i := range g.Pix {
		g.Pix[i] = 128
	}
	p := FaxPage(GrayPage{g, 100, 100})
	l, r, tp, b := inked(p)
	black, total := 0, 0
	for y := tp; y <= b; y++ {
		for x := l; x <= r; x++ {
			total++
			if p.Black(x, y) {
				black++
			}
		}
	}
	if f := float64(black) / float64(total); f < 0.35 || f > 0.65 {
		t.Fatalf("%.2f of the dots black", f)
	}
}

func TestTheFaxPagesAreTheReviewedGoldens(t *testing.T) {
	docs := map[string][]byte{
		"a4-portrait-300dpi-sgray":     pwgRaster([]testPage{framedPage(8.27, 11.69, 300, 0)}, "sgray_8"),
		"letter-portrait-300dpi-black": pwgRaster([]testPage{framedPage(8.5, 11, 300, 1)}, "black_1"),
		"a4-two-pages-urf":             urf([]testPage{framedPage(8.27, 11.69, 300, 0), framedPage(8.27, 11.69, 300, 1)}),
	}
	got := map[string][]string{}
	for name, doc := range docs {
		p, err := Convert(Document{Format: Sniff(doc), Data: doc})
		if err != nil {
			t.Fatal(name, err)
		}
		for _, pg := range p.Pages {
			sum := sha256.Sum256(pg.Bits)
			got[name] = append(got[name], fmt.Sprintf("%dx%d %s", pg.Width, pg.Height, hex.EncodeToString(sum[:8])))
		}
	}
	file := filepath.Join("testdata", "golden-pages.json")
	if *updateGolden {
		b, _ := json.MarshalIndent(got, "", "\t")
		if err := os.WriteFile(file, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var want map[string][]string
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the pages changed:\n got %v\nwant %v\n(go test -run Golden -update after reviewing them)", got, want)
	}
}

// blankRaster is a white page of any size in a few bytes: each line record
// stands for 256 lines and each run for 128 pixels (PWG raster and URF code
// lines the same way).
func blankRaster(format string, w, h, dpi int) []byte {
	var out, head []byte
	be := binary.BigEndian
	if format == "image/urf" {
		out = []byte("UNIRAST\x00\x00\x00\x00\x01")
		head = make([]byte, 32)
		head[0] = 8
		be.PutUint32(head[12:], uint32(w))
		be.PutUint32(head[16:], uint32(h))
		be.PutUint32(head[20:], uint32(dpi))
	} else {
		out = []byte("RaS2")
		head = make([]byte, pwgHeader)
		copy(head, "PwgRaster")
		for off, v := range map[int]int{276: dpi, 280: dpi, 372: w, 376: h, 384: 8, 388: 8, 392: w, 400: csSW} {
			be.PutUint32(head[off:], uint32(v))
		}
	}
	out = append(out, head...)
	var line []byte
	for x := 0; x < w; x += 128 {
		line = append(line, byte(min(128, w-x)-1), 0xff)
	}
	for y := 0; y < h; y += 256 {
		out = append(out, byte(min(256, h-y)-1))
		out = append(out, line...)
	}
	return out
}

func TestARasterPageMayNotClaimMorePixelsThanThePrintersPaper(t *testing.T) {
	each := func(GrayPage) error { return nil }
	for _, format := range []string{"image/pwg-raster", "image/urf"} {
		read := ReadPWG
		if format == "image/urf" {
			read = ReadURF
		}
		// A4 and US Legal at 300 dpi, the largest pages a system sends
		for _, size := range [][2]int{{2480, 3508}, {2550, 4200}} {
			if n, err := read(blankRaster(format, size[0], size[1], 300), MaxPages, each); err != nil || n != 1 {
				t.Errorf("%s %v: %d pages, %v", format, size, n, err)
			}
		}
		// 120 megapixels at 1200 dpi in a few kilobytes, and a page wider than the paper
		for _, page := range [][3]int{{10954, 10954, 1200}, {4000, 3000, 300}} {
			doc := blankRaster(format, page[0], page[1], page[2])
			if _, err := read(doc, MaxPages, each); !errors.Is(err, ErrRaster) {
				t.Errorf("%s %v in %d bytes: %v", format, page, len(doc), err)
			}
		}
	}
}
