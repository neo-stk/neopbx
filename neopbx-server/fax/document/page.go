// Package document turns fax pages into PDF and documents into fax pages:
//
//   - ReadTIFF reads the TIFF Asterisk writes for a received fax, and PDF
//     writes it as a PDF for the mail and the console;
//   - FromUpload turns an uploaded PDF or image into pages of fax size, and
//     WriteTIFF writes them as the TIFF Asterisk sends;
//   - Cover renders a cover page.
//
// Received faxes come from strangers. Everything that reads them is pure
// Go with limits on size, pages and pixels (package ccitt decodes the
// rows). Uploads come from signed-in people; images are pure Go too, and a
// PDF is drawn by poppler's pdftoppm under resource limits (Poppler).
package document

import (
	"errors"
	"fmt"
)

// The fax page: 1728 pixels wide at 204 pixels per inch (215 mm), and an
// A4 page's height at the vertical resolution.
const (
	FaxWidth = 1728
	FaxXRes  = 204.0
	// FineYRes and NormalYRes are the two vertical resolutions of fax.
	FineYRes   = 196.0
	NormalYRes = 98.0
	// a4Inches is the height of an A4 page.
	a4Inches = 11.69
)

// Page is one page: Height rows of Stride bytes, the leftmost pixel in the
// highest bit, 1 is black. XRes and YRes are pixels per inch.
type Page struct {
	Width, Height int
	Stride        int
	XRes, YRes    float64
	Bits          []byte
	// Truncated is set when the page's data ended before its last row.
	Truncated bool
}

// NewPage makes a white page.
func NewPage(width, height int, xres, yres float64) *Page {
	stride := (width + 7) / 8
	return &Page{Width: width, Height: height, Stride: stride, XRes: xres, YRes: yres, Bits: make([]byte, stride*height)}
}

// Black reports whether a pixel is black.
func (p *Page) Black(x, y int) bool {
	return p.Bits[y*p.Stride+x>>3]&(0x80>>uint(x&7)) != 0
}

// Set makes a pixel black.
func (p *Page) Set(x, y int) {
	p.Bits[y*p.Stride+x>>3] |= 0x80 >> uint(x&7)
}

// Row returns a row's bytes.
func (p *Page) Row(y int) []byte { return p.Bits[y*p.Stride : (y+1)*p.Stride] }

// A4Rows is the height of an A4 page at a vertical resolution.
func A4Rows(yres float64) int { return int(a4Inches*yres + 0.5) }

// Errors the package returns. Callers map them to answers for people.
var (
	// ErrNotFax is a file that is no fax TIFF this package can read.
	ErrNotFax = errors.New("document: not a fax image")
	// ErrTooLarge is a file over a size, page or pixel limit.
	ErrTooLarge = errors.New("document: over the limit")
	// ErrUnsupported is an upload of a type this package does not take.
	ErrUnsupported = errors.New("document: type not supported")
	// ErrCorrupt is an upload that does not read as its type.
	ErrCorrupt = errors.New("document: the file does not read")
	// ErrNoRasterizer is a PDF upload on a server without pdftoppm.
	ErrNoRasterizer = errors.New("document: no PDF renderer")
)

func tooLarge(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrTooLarge, fmt.Sprintf(format, args...))
}
