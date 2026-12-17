package faxprinter

import (
	"errors"
	"image"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// generic hides an image's type, so grayOfImage reads it through At.
type generic struct{ image.Image }

// The drawn pages' usual images give the same gray read directly as through
// At, also half transparent and on an offset rectangle.
func TestGrayOfImageReadsTheUsualImagesAsAtDoes(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	rect := image.Rect(3, 5, 3+37, 5+29)
	rgba, nrgba, gray := image.NewRGBA(rect), image.NewNRGBA(rect), image.NewGray(rect)
	for i := range nrgba.Pix {
		nrgba.Pix[i] = uint8(r.IntN(256))
	}
	for i := 0; i < len(rgba.Pix); i += 4 {
		a := uint8(r.IntN(256))
		// Premultiplied: no colour above its alpha
		rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], rgba.Pix[i+3] = uint8(r.IntN(int(a)+1)), uint8(r.IntN(int(a)+1)), uint8(r.IntN(int(a)+1)), a
	}
	for i := range gray.Pix {
		gray.Pix[i] = uint8(r.IntN(256))
	}
	for name, img := range map[string]image.Image{"RGBA": rgba, "NRGBA": nrgba, "Gray": gray} {
		fast, slow := grayOfImage(img), grayOfImage(generic{img})
		if fast.Width != slow.Width || fast.Height != slow.Height || !slices.Equal(fast.Pix, slow.Pix) {
			t.Errorf("%s: read directly %dx%d differs from At", name, fast.Width, fast.Height)
		}
	}
}

// Pages made several at a time come in their order; a page that fails or
// too many pages refuse the printout.
func TestAPrintoutsPagesMadeSeveralAtATimeKeepTheirOrder(t *testing.T) {
	made := make([]*document.Page, MaxPages+1)
	for i := range 23 {
		g := &document.Gray{Width: 8, Height: 8, Pix: make([]uint8, 64)}
		made[i] = FaxPage(GrayPage{g, SpoolDPI, SpoolDPI})
	}
	page := func(i int) (*document.Page, error) {
		// The later pages take less time: made in parallel, they end first
		time.Sleep(time.Duration(23-min(i, 23)) * time.Millisecond)
		return made[min(i, 22)], nil
	}
	p, err := printoutOfPages("letter", nil, 23, page)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Pages) != 23 || len(p.tiff) == 0 {
		t.Fatalf("%d pages, %d TIFF bytes", len(p.Pages), len(p.tiff))
	}
	for i, got := range p.Pages {
		if got != made[i] {
			t.Fatalf("page %d is not the page made %d-th", i, i)
		}
	}
	broken := errors.New("unreadable page")
	if _, err := printoutOfPages("letter", nil, 23, func(i int) (*document.Page, error) {
		if i == 17 {
			return nil, broken
		}
		return page(i)
	}); !errors.Is(err, broken) {
		t.Errorf("a failed page gave %v", err)
	}
	if _, err := printoutOfPages("letter", nil, MaxPages+1, page); !errors.Is(err, ErrTooManyPages) {
		t.Errorf("too many pages gave %v", err)
	}
}
