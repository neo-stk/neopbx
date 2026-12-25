package document

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	xtiff "golang.org/x/image/tiff"
)

func TestMain(m *testing.M) {
	MaybeLimitedExec()
	os.Exit(m.Run())
}

// testPage draws a page with a frame, a filled box and random dots.
func testPage(seed uint64, yres float64) *Page {
	p := NewPage(FaxWidth, A4Rows(yres), FaxXRes, yres)
	r := rand.New(rand.NewPCG(seed, seed+1))
	for x := 100; x < FaxWidth-100; x++ {
		p.Set(x, 100)
		p.Set(x, p.Height-100)
	}
	for y := 300; y < 600; y++ {
		for x := 400; x < 900; x++ {
			p.Set(x, y)
		}
	}
	for i := 0; i < 5000; i++ {
		p.Set(r.IntN(FaxWidth), r.IntN(p.Height))
	}
	return p
}

func TestTIFFRoundTrip(t *testing.T) {
	pages := []*Page{testPage(1, FineYRes), testPage(2, NormalYRes), testPage(3, FineYRes)}
	data, err := WriteTIFF(pages)
	if err != nil {
		t.Fatal(err)
	}
	var got []*Page
	info, err := ReadTIFF(data, ReceiveLimits, func(p *Page) error { got = append(got, p); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if info.Pages != 3 || len(got) != 3 || info.BadRows != 0 || info.Truncated != 0 {
		t.Fatalf("info %+v, %d pages", info, len(got))
	}
	for i := range pages {
		if !bytes.Equal(got[i].Bits, pages[i].Bits) || got[i].YRes != pages[i].YRes || got[i].XRes != FaxXRes {
			t.Errorf("page %d did not come back", i+1)
		}
	}
}

// tiffWith writes a one-page TIFF with the given tags; values that do not
// fit four bytes are not needed by these tests.
func tiffWith(tags map[uint16]uint32, next uint32, extra []byte) []byte {
	var b bytes.Buffer
	le := binary.LittleEndian
	b.WriteString("II*\x00")
	_ = binary.Write(&b, le, uint32(8))
	_ = binary.Write(&b, le, uint16(len(tags)))
	keys := []uint16{}
	for k := range tags {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	for _, k := range keys {
		_ = binary.Write(&b, le, k)
		_ = binary.Write(&b, le, uint16(4))
		_ = binary.Write(&b, le, uint32(1))
		_ = binary.Write(&b, le, tags[k])
	}
	_ = binary.Write(&b, le, next)
	b.Write(extra)
	return b.Bytes()
}

func TestReadTIFFRefusesHostileFiles(t *testing.T) {
	base := func() map[uint16]uint32 {
		return map[uint16]uint32{tagImageWidth: 1728, tagImageLength: 100, tagCompression: 3, tagStripOffsets: 200, tagStripByteCounts: 10}
	}
	nothing := func(*Page) error { return nil }
	cases := map[string]struct {
		data []byte
		want error
	}{
		"no header":            {[]byte("hello world, not a tiff"), ErrNotFax},
		"loop":                 {tiffWith(base(), 8, nil), ErrNotFax},
		"strip outside":        {tiffWith(base(), 0, nil), ErrNotFax},
		"huge page":            {tiffWith(map[uint16]uint32{tagImageWidth: 9000, tagImageLength: 29000, tagCompression: 3, tagStripOffsets: 8, tagStripByteCounts: 1}, 0, nil), ErrTooLarge},
		"unknown compression":  {tiffWith(map[uint16]uint32{tagImageWidth: 100, tagImageLength: 10, tagCompression: 5, tagStripOffsets: 8, tagStripByteCounts: 1}, 0, nil), ErrNotFax},
		"more bits per sample": {tiffWith(map[uint16]uint32{tagImageWidth: 100, tagImageLength: 10, tagBitsPerSample: 8, tagStripOffsets: 8, tagStripByteCounts: 1}, 0, nil), ErrNotFax},
		"ifd outside":          {[]byte("II*\x00\xff\xff\x00\x00"), ErrNotFax},
	}
	for name, tc := range cases {
		if _, err := ReadTIFF(tc.data, ReceiveLimits, nothing); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	pages := []*Page{testPage(4, NormalYRes), testPage(5, NormalYRes), testPage(6, NormalYRes)}
	data, _ := WriteTIFF(pages)
	if _, err := ReadTIFF(data, Limits{MaxPages: 2}, nothing); !errors.Is(err, ErrTooLarge) {
		t.Errorf("three pages over a limit of two: %v", err)
	}
	if _, err := ReadTIFF(data, Limits{MaxBytes: len(data) - 1}, nothing); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a byte over the size limit: %v", err)
	}
}

func TestReadTIFFNeverPanicsOnDamagedFiles(t *testing.T) {
	data, _ := WriteTIFF([]*Page{testPage(7, NormalYRes)})
	r := rand.New(rand.NewPCG(8, 9))
	for i := 0; i < 3000; i++ {
		d := append([]byte(nil), data...)
		for j := 0; j < 1+r.IntN(20); j++ {
			d[r.IntN(len(d))] = byte(r.IntN(256))
		}
		d = d[:r.IntN(len(d))+1]
		_, _ = ReadTIFF(d, ReceiveLimits, func(*Page) error { return nil })
	}
}

func FuzzReadTIFF(f *testing.F) {
	data, _ := WriteTIFF([]*Page{testPage(10, NormalYRes)})
	f.Add(data)
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ReadTIFF(data, ReceiveLimits, func(*Page) error { return nil })
	})
}

// pdfOf writes pages into a PDF.
func pdfOf(t *testing.T, pages ...*Page) []byte {
	t.Helper()
	var b bytes.Buffer
	w := NewPDF(&b)
	for _, p := range pages {
		if err := w.AddPage(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close("Fax from +49 30 23125000 ü", time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPDFCrossReferencesPointAtTheirObjects(t *testing.T) {
	data := pdfOf(t, testPage(11, FineYRes), testPage(12, NormalYRes))
	m := regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`).FindSubmatch(data)
	if m == nil {
		t.Fatal("no startxref at the end")
	}
	xref, _ := strconv.Atoi(string(m[1]))
	if !bytes.HasPrefix(data[xref:], []byte("xref\n0 10\n")) {
		t.Fatalf("startxref does not point at a table of 10 entries: %q", data[xref:xref+20])
	}
	entries := regexp.MustCompile(`(\d{10}) 00000 n `).FindAllSubmatch(data[xref:], -1)
	if len(entries) != 9 {
		t.Fatalf("%d entries", len(entries))
	}
	for i, e := range entries {
		off, _ := strconv.Atoi(string(e[1]))
		want := strconv.Itoa(i+1) + " 0 obj\n"
		if !bytes.HasPrefix(data[off:], []byte(want)) {
			t.Errorf("object %d: entry points at %q", i+1, data[off:off+10])
		}
	}
	if !bytes.Contains(data, []byte("/Count 2")) {
		t.Error("the page tree does not count two pages")
	}
}

func poppler(t *testing.T) Poppler {
	t.Helper()
	p := Poppler{Self: os.Args[0], TempDir: t.TempDir()}
	if !p.Available() {
		t.Skip("pdftoppm and pdfinfo are not installed")
	}
	return p
}

// sameish reports how many pixels of two pages differ.
func differing(a, b *Page) int {
	n := 0
	for y := 0; y < min(a.Height, b.Height); y++ {
		for x := 0; x < min(a.Width, b.Width); x++ {
			if a.Black(x, y) != b.Black(x, y) {
				n++
			}
		}
	}
	return n + abs(a.Height-b.Height)*a.Width
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func TestPDFOfAPageDrawsBackAsThePage(t *testing.T) {
	p := poppler(t)
	want := testPage(13, FineYRes)
	pages, err := FromUpload(context.Background(), pdfOf(t, want), UploadOptions{MaxPages: 5, Rasterizer: p})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 {
		t.Fatalf("%d pages", len(pages))
	}
	// The page goes through a renderer at 204 dpi and back: allow a thin
	// edge of differences, not a different page.
	if d := differing(pages[0], want); d > len(want.Bits)*8/200 {
		t.Fatalf("%d pixels differ", d)
	}
	if !pages[0].Black(600, 450) || pages[0].Black(1500, 450) {
		t.Fatal("the box is not where it was")
	}
}

func TestPDFUploadsOverThePageLimitAreRefused(t *testing.T) {
	p := poppler(t)
	data := pdfOf(t, testPage(14, NormalYRes), testPage(15, NormalYRes), testPage(16, NormalYRes))
	if _, err := FromUpload(context.Background(), data, UploadOptions{MaxPages: 2, Rasterizer: p}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("three pages over a limit of two: %v", err)
	}
	if _, err := FromUpload(context.Background(), append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("garbage "), 100)...), UploadOptions{MaxPages: 2, Rasterizer: p}); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("a broken PDF: %v", err)
	}
	if _, err := FromUpload(context.Background(), data, UploadOptions{MaxPages: 5}); !errors.Is(err, ErrNoRasterizer) {
		t.Fatalf("without a renderer: %v", err)
	}
}

func TestTheRendererRunsUnderItsMemoryLimit(t *testing.T) {
	p := poppler(t)
	data := pdfOf(t, testPage(17, NormalYRes))
	p.Limit = Limit{CPUSeconds: 10, MemoryBytes: 8 << 20, FileBytes: 512 << 20}
	if _, err := FromUpload(context.Background(), data, UploadOptions{MaxPages: 5, Rasterizer: p}); err == nil {
		t.Fatal("pdftoppm ran within 8 MiB of address space")
	}
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestImageUploadFillsTheFaxPage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 850, 1100))
	for y := 0; y < 1100; y++ {
		for x := 0; x < 850; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if x < 425 && y < 550 {
				c = color.RGBA{0, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	pages, err := FromUpload(context.Background(), pngOf(t, img), UploadOptions{MaxPages: 5, YRes: NormalYRes})
	if err != nil {
		t.Fatal(err)
	}
	p := pages[0]
	if p.Width != FaxWidth || p.Height != A4Rows(NormalYRes) || p.YRes != NormalYRes {
		t.Fatalf("page %dx%d at %v", p.Width, p.Height, p.YRes)
	}
	if !p.Black(300, 100) || p.Black(1500, 100) || p.Black(300, p.Height-50) {
		t.Fatal("the black quarter is not top left")
	}
}

func TestUploadsThatAreNoDocumentAreRefused(t *testing.T) {
	ctx := context.Background()
	if _, err := FromUpload(ctx, []byte("just some text"), UploadOptions{}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("text: %v", err)
	}
	if _, err := FromUpload(ctx, []byte("\x89PNG\r\n\x1a\nbroken"), UploadOptions{}); !errors.Is(err, ErrCorrupt) {
		t.Errorf("broken PNG: %v", err)
	}
	// A PNG header that claims 60000 by 60000 pixels: refused before any
	// pixel is decoded.
	big := pngOf(t, image.NewGray(image.Rect(0, 0, 1, 1)))
	binary.BigEndian.PutUint32(big[16:], 60000)
	binary.BigEndian.PutUint32(big[20:], 60000)
	if _, err := FromUpload(ctx, big, UploadOptions{}); !errors.Is(err, ErrTooLarge) && !errors.Is(err, ErrCorrupt) {
		t.Errorf("huge PNG: %v", err)
	}
	if _, err := FromUpload(ctx, make([]byte, 101), UploadOptions{MaxBytes: 100}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over the size limit: %v", err)
	}
}

// A small bilevel TIFF whose resolutions differ wildly (1200 by 25 dpi)
// would grow 48 times taller when its pixels are made square: refused
// instead of drawn into a page of 83 million pixels.
func TestTIFFUploadsThatGrowTooLargeAreRefused(t *testing.T) {
	data, err := WriteTIFF([]*Page{NewPage(FaxWidth, 1000, 1200, 25)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FromUpload(context.Background(), data, UploadOptions{MaxPages: 5}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("a TIFF that grows to 1728 by 48000 pixels: %v", err)
	}
}

func TestCoverShowsItsText(t *testing.T) {
	a, err := Cover("Fax\n\nTo: Fernhill IT\nFrom: Jana Becker", FineYRes)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Cover("Fax\n\nTo: Someone else entirely\nFrom: Jana Becker", FineYRes)
	if err != nil {
		t.Fatal(err)
	}
	black := func(p *Page, y0, y1 int) int {
		n := 0
		for y := y0; y < y1; y++ {
			for x := 0; x < p.Width; x++ {
				if p.Black(x, y) {
					n++
				}
			}
		}
		return n
	}
	if black(a, 0, 400) < 1000 {
		t.Fatal("no text at the top of the cover")
	}
	if black(a, a.Height/2, a.Height) != 0 {
		t.Fatal("ink in the empty lower half")
	}
	if bytes.Equal(a.Bits, b.Bits) {
		t.Fatal("different text gave the same cover")
	}
}

// tiffOfStrips writes a TIFF of 8 pixels wide pages with one row per
// strip, one page for each list of strips.
func tiffOfStrips(compression uint32, pages ...[][2]uint32) func(blocks ...[]byte) []byte {
	return func(blocks ...[]byte) []byte {
		le := binary.LittleEndian
		var b bytes.Buffer
		b.WriteString("II*\x00\x00\x00\x00\x00")
		at := make([]uint32, len(blocks))
		for i, block := range blocks {
			at[i] = uint32(b.Len())
			b.Write(block)
		}
		next := 4
		for _, strips := range pages {
			offsets := uint32(b.Len())
			for _, s := range strips {
				_ = binary.Write(&b, le, at[s[0]])
			}
			counts := uint32(b.Len())
			for _, s := range strips {
				_ = binary.Write(&b, le, s[1])
			}
			n := uint32(len(strips))
			if n == 1 { // A single value stands in the tag
				offsets, counts = at[strips[0][0]], strips[0][1]
			}
			le.PutUint32(b.Bytes()[next:], uint32(b.Len()))
			tags := [][3]uint32{{tagImageWidth, 1, 8}, {tagImageLength, 1, n}, {tagCompression, 1, compression},
				{tagStripOffsets, n, offsets}, {tagRowsPerStrip, 1, 1}, {tagStripByteCounts, n, counts}}
			_ = binary.Write(&b, le, uint16(len(tags)))
			for _, tag := range tags {
				_ = binary.Write(&b, le, uint16(tag[0]))
				_ = binary.Write(&b, le, uint16(4))
				_ = binary.Write(&b, le, tag[1:])
			}
			next = b.Len()
			b.Write([]byte{0, 0, 0, 0})
		}
		return b.Bytes()
	}
}

// Every strip of a TIFF has data of its own: a scan with a strip per row
// and several pages reads, and a file whose strips add up to more than it
// holds is refused, on one page and over all pages.
func TestTheStripsOfATIFFAreNoLargerThanTheFile(t *testing.T) {
	read := func(data []byte) ([]*Page, error) {
		return FromUpload(context.Background(), data, UploadOptions{MaxPages: 50})
	}
	rows := make([][]byte, 200)
	var first, second [][2]uint32
	for i := range rows {
		rows[i] = []byte{byte(i)}
		if i < 100 {
			first = append(first, [2]uint32{uint32(i), 1})
		} else {
			second = append(second, [2]uint32{uint32(i), 1})
		}
	}
	if pages, err := read(tiffOfStrips(1, first, second)(rows...)); err != nil || len(pages) != 2 {
		t.Fatalf("two pages with a strip per row: %d pages, %v", len(pages), err)
	}
	const block = 64 << 10
	many := make([][2]uint32, 1000)
	for i := range many {
		many[i] = [2]uint32{0, block}
	}
	one := [][2]uint32{{0, block}}
	for name, pages := range map[string][][][2]uint32{"one page": {many}, "all pages": {one, one, one}} {
		for _, compression := range []uint32{1, 3} {
			if _, err := read(tiffOfStrips(compression, pages...)(make([]byte, block))); !errors.Is(err, ErrCorrupt) {
				t.Errorf("%s, compression %d: %v", name, compression, err)
			}
		}
	}
}

// A conversion ends with its context, for every kind the server decodes
// itself.
func TestAConversionEndsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fax, err := WriteTIFF([]*Page{testPage(1, NormalYRes)})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewGray(image.Rect(0, 0, 40, 40))
	var jpg, gray bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := xtiff.Encode(&gray, img, nil); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"fax TIFF": fax, "PNG": pngOf(t, img), "JPEG": jpg.Bytes(), "gray TIFF": gray.Bytes()} {
		if pages, err := FromUpload(ctx, data, UploadOptions{MaxPages: 5}); err == nil {
			t.Errorf("%s: %d pages after the end", name, len(pages))
		}
		if pages, err := FromUpload(context.Background(), data, UploadOptions{MaxPages: 5}); err != nil || len(pages) != 1 {
			t.Errorf("%s: %d pages, %v", name, len(pages), err)
		}
	}
}
