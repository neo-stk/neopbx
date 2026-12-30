package pictures

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"runtime"
	"testing"
)

func TestAPageKeepsItsShapeAndIsNeverLarger(t *testing.T) {
	for _, c := range []struct{ w, h, wantW, wantH int }{
		{400, 200, 100, 50}, {200, 400, 50, 100}, {80, 40, 80, 40}, {101, 7, 100, 6}, {1, 6, 1, 6}, {150, 99, 100, 66}} {
		img, err := Page(pngOf(t, image.NewNRGBA(image.Rect(0, 0, c.w, c.h))), 1<<20, 100, 100)
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != c.wantW || b.Dy() != c.wantH {
			t.Errorf("%d by %d became %v", c.w, c.h, b)
		}
		for _, at := range []image.Point{{}, {X: c.wantW - 1, Y: c.wantH - 1}} {
			if got := img.NRGBAAt(at.X, at.Y); got != (color.NRGBA{R: 255, G: 255, B: 255, A: 255}) {
				t.Errorf("%d by %d: nothing on white is %v at %v", c.w, c.h, got, at)
			}
		}
	}
	// Each pixel is the mean of what it covers: stripes become gray, halves stay
	stripes := image.NewGray(image.Rect(0, 0, 300, 90))
	for x := range 300 {
		for y := range 90 {
			if x < 150 && x%2 == 0 || x >= 150 && y >= 45 {
				stripes.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	img, err := Page(pngOf(t, stripes), 1<<20, 100, 100)
	if err != nil {
		t.Fatal(err)
	}
	for at, want := range map[image.Point]int{{X: 10, Y: 5}: 128, {X: 80, Y: 5}: 0, {X: 80, Y: 25}: 255} {
		if got := int(img.NRGBAAt(at.X, at.Y).R); got < want-45 || got > want+45 {
			t.Errorf("at %v is %d, want about %d", at, got, want)
		}
	}
}

// What a page costs is known from the file's first bytes, and drawing the
// largest one takes hardly more memory than reading it.
func TestAPageIsCheapToDraw(t *testing.T) {
	for _, c := range [][2]int{{2900, 17000}, {7000, 7000}, {10001, 2000}, {2000, 10001}, {100, 601}} {
		if _, err := Page(pngHeader(c[0], c[1]), 1<<20, 1920, 2720); !errors.Is(err, ErrSize) {
			t.Errorf("%d by %d: %v", c[0], c[1], err)
		}
	}
	if _, err := Page(pngHeader(100, 600), 1<<20, 1920, 2720); !errors.Is(err, ErrBroken) {
		t.Errorf("one that fits is read: %v", err)
	}
	data := pngOf(t, image.NewGray(image.Rect(0, 0, 4000, 6000)))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := Page(data, 1<<20, 1920, 2720); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 80 {
		t.Errorf("a picture of 24 million pixels took %d MB", used)
	}
}

// A phone's photo lies on its side in the file and stands as it was taken.
func TestAPageStandsUpright(t *testing.T) {
	img, err := Page(jpegWithExif(t, field(200, 100, red, blue), 6), 1<<20, 60, 80)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 40 || b.Dy() != 80 {
		t.Fatalf("a photo of 100 by 200 became %v", b)
	}
	if !reddish(img.At(20, 5)) || reddish(img.At(20, 75)) {
		t.Errorf("above is %v, below %v", img.At(20, 5), img.At(20, 75))
	}
}

// A GIF is as large as its canvas, also when its first frame is a part of it.
func TestAPageShowsTheWholeCanvasOfAGIF(t *testing.T) {
	frame := image.NewPaletted(image.Rect(40, 20, 60, 40), color.Palette{red})
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{frame}, Delay: []int{0}, Config: image.Config{ColorModel: frame.Palette, Width: 100, Height: 60}}); err != nil {
		t.Fatal(err)
	}
	img, err := Page(buf.Bytes(), 1<<20, 50, 50)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 50 || b.Dy() != 30 {
		t.Fatalf("a canvas of 100 by 60 became %v", b)
	}
	if !reddish(img.At(25, 15)) || reddish(img.At(5, 5)) || reddish(img.At(45, 25)) {
		t.Errorf("in the frame %v, beside it %v and %v", img.At(25, 15), img.At(5, 5), img.At(45, 25))
	}
}
