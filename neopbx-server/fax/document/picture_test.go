package document

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"testing"
)

// A page's picture keeps the page's look and aspect: black where the page
// is black, white elsewhere, the height from both resolutions.
func TestAPagePictureLooksLikeThePage(t *testing.T) {
	for _, yres := range []float64{FineYRes, NormalYRes} {
		p := NewPage(FaxWidth, A4Rows(yres), FaxXRes, yres)
		// The left half black
		for y := 0; y < p.Height; y++ {
			for x := 0; x < FaxWidth/2; x++ {
				p.Set(x, y)
			}
		}
		g := p.Picture(160)
		if g.Width != 160 || g.Height < 218 || g.Height > 223 {
			t.Fatalf("yres %.0f: %d by %d, want 160 by about 220", yres, g.Width, g.Height)
		}
		if left, right := g.Pix[g.Width*100+10], g.Pix[g.Width*100+150]; left != 0 || right != 255 {
			t.Errorf("yres %.0f: left %d, right %d", yres, left, right)
		}
		data, err := g.PNG()
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Dx() != 160 {
			t.Fatalf("not a PNG 160 wide: %v", err)
		}
	}
}

// One page of a PDF is drawn at the asked width through the limited child
// process; a page the PDF does not have is refused.
func TestOnePageOfAPDFIsDrawnAtAWidth(t *testing.T) {
	p := poppler(t)
	data := pdfOf(t, testPage(21, FineYRes), testPage(22, FineYRes))
	g, err := p.RasterizePage(context.Background(), data, 2, 320, 40)
	if err != nil {
		t.Fatal(err)
	}
	if g.Width != 320 || g.Height < 430 || g.Height > 450 {
		t.Fatalf("page 2: %d by %d, want 320 by about 442", g.Width, g.Height)
	}
	if _, err := p.RasterizePage(context.Background(), data, 3, 320, 40); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("page 3 of 2: %v", err)
	}
	if _, err := p.RasterizePage(context.Background(), []byte("%PDF-1.4 broken"), 1, 320, 40); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("a broken PDF: %v", err)
	}
}

// A page in colour, and the count of the pages.
func TestAPageIsDrawnInColour(t *testing.T) {
	p := poppler(t)
	data := pdfOf(t, testPage(21, FineYRes), testPage(22, FineYRes))
	if n, err := p.Pages(context.Background(), data); err != nil || n != 2 {
		t.Fatalf("%d pages, %v", n, err)
	}
	b, err := p.PagePNG(context.Background(), data, 2, 320, 2000, 40)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Width != 320 {
		t.Errorf("%+v, %v", cfg, err)
	}
	// One that would be higher than it may is drawn smaller
	if b, err = p.PagePNG(context.Background(), data, 2, 320, 200, 40); err != nil {
		t.Fatal(err)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Height != 200 || cfg.Width > 160 || cfg.Width < 130 {
		t.Errorf("within 200: %+v, %v", cfg, err)
	}
	if _, err := p.Pages(context.Background(), []byte("%PDF-1.4 broken")); !errors.Is(err, ErrCorrupt) {
		t.Errorf("a broken PDF: %v", err)
	}
}
