package faxprinter

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// GrayPage is a printed page in gray at its resolution.
type GrayPage struct {
	*document.Gray
	XDPI, YDPI float64
}

// ErrRaster is a document that does not read as its format says.
var ErrRaster = errors.New("faxprinter: the document does not read")

// ErrTooManyPages is a document with more pages than a fax may have.
var ErrTooManyPages = errors.New("faxprinter: too many pages")

// The limits of a page. Raster pages are what the printer asks for: A4 or
// Letter at 300 dpi, held to a little over US Legal (a header of a few
// bytes can claim any size, and every pixel costs time to turn into a fax
// page). A picture is a photo of up to 50 megapixels.
const (
	maxSide         = 12000
	maxPixels       = 50_000_000
	maxRasterPixels = 12_000_000
	maxRasterWidth  = 9.5  // inches
	maxRasterHeight = 15.0 // inches
	// MaxPages is the most pages a printout may have: the most a phone
	// system's settings allow in one fax.
	MaxPages = 200
)

// Sniff names a document's format by its first bytes, "" when the printer
// does not take it.
func Sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("RaS2")):
		return "image/pwg-raster"
	case bytes.HasPrefix(b, []byte("UNIRAST\x00")):
		return "image/urf"
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	}
	return ""
}

// The colour spaces of PWG raster (CUPS's cups_cspace_t).
const (
	csW     = 0
	csRGB   = 1
	csK     = 3
	csSW    = 18
	csSRGB  = 19
	csAdobe = 20
)

type rasterHeader struct {
	width, height, xdpi, ydpi                int
	bitsPerColor, bitsPerPixel, bytesPerLine int
	space                                    int
}

func (h rasterHeader) check() error {
	if h.xdpi < 50 || h.xdpi > 1200 || h.ydpi < 50 || h.ydpi > 1200 {
		return fmt.Errorf("%w: a resolution out of range", ErrRaster)
	}
	if h.width < 1 || h.height < 1 || h.width*h.height > maxRasterPixels ||
		float64(h.width)/float64(h.xdpi) > maxRasterWidth || float64(h.height)/float64(h.ydpi) > maxRasterHeight {
		return fmt.Errorf("%w: a page of %d by %d pixels at %d by %d dpi", ErrRaster, h.width, h.height, h.xdpi, h.ydpi)
	}
	gray := h.space == csW || h.space == csSW
	rgb := h.space == csRGB || h.space == csSRGB || h.space == csAdobe
	ok := (h.bitsPerColor == 1 && h.bitsPerPixel == 1 && (h.space == csK || gray)) ||
		(h.bitsPerColor == 8 && h.bitsPerPixel == 8 && (gray || h.space == csK)) ||
		(h.bitsPerColor == 8 && h.bitsPerPixel == 24 && rgb) ||
		(h.bitsPerColor == 16 && h.bitsPerPixel == 16 && gray) ||
		(h.bitsPerColor == 16 && h.bitsPerPixel == 48 && rgb)
	if !ok {
		return fmt.Errorf("%w: colour space %d with %d bits per pixel", ErrRaster, h.space, h.bitsPerPixel)
	}
	if h.bytesPerLine != (h.width*h.bitsPerPixel+7)/8 {
		return fmt.Errorf("%w: a line length that does not fit", ErrRaster)
	}
	return nil
}

// toGray turns one decoded line into gray: 0 black, 255 white.
func (h rasterHeader) toGray(line, out []uint8) {
	whiteHigh := h.space != csK
	if h.bitsPerPixel == 1 {
		for x := 0; x < h.width; x++ {
			on := line[x>>3]>>(7-uint(x&7))&1 == 1
			if on == whiteHigh {
				out[x] = 255
			} else {
				out[x] = 0
			}
		}
		return
	}
	bpp := h.bitsPerPixel / 8
	step := 1
	if h.bitsPerColor == 16 {
		step = 2
	}
	for x := 0; x < h.width; x++ {
		p := x * bpp
		var v float64
		if bpp <= 2 {
			v = float64(line[p])
		} else {
			v = (float64(line[p])*299 + float64(line[p+step])*587 + float64(line[p+2*step])*114) / 1000
		}
		if !whiteHigh {
			v = 255 - v
		}
		out[x] = uint8(v + 0.5)
	}
}

// pixels reads a page's run-coded lines (the coding PWG raster and URF
// share): a repeat count for the line, then runs of one pixel or literal
// pixels; 128 fills the rest of the line with white.
func (h rasterHeader) pixels(data []byte, pos int) (*document.Gray, int, error) {
	bpp := max(1, h.bitsPerPixel/8)
	g := &document.Gray{Width: h.width, Height: h.height, Pix: make([]uint8, h.width*h.height)}
	line := make([]uint8, h.bytesPerLine)
	blank := uint8(0xff)
	if h.space == csK {
		blank = 0
	}
	early := fmt.Errorf("%w: the page ends early", ErrRaster)
	for y := 0; y < h.height; {
		if pos >= len(data) {
			return nil, 0, early
		}
		repeat := int(data[pos]) + 1
		pos++
		for filled := 0; filled < h.bytesPerLine; {
			if pos >= len(data) {
				return nil, 0, early
			}
			n := int(data[pos])
			pos++
			switch {
			case n == 128:
				for i := filled; i < len(line); i++ {
					line[i] = blank
				}
				filled = len(line)
			case n < 128:
				count := (n + 1) * bpp
				if pos+bpp > len(data) {
					return nil, 0, early
				}
				if filled+count > len(line) {
					return nil, 0, fmt.Errorf("%w: a run past the end of the line", ErrRaster)
				}
				for i := 0; i < count; i += bpp {
					copy(line[filled+i:], data[pos:pos+bpp])
				}
				pos += bpp
				filled += count
			default:
				count := (257 - n) * bpp
				if pos+count > len(data) {
					return nil, 0, early
				}
				if filled+count > len(line) {
					return nil, 0, fmt.Errorf("%w: a run past the end of the line", ErrRaster)
				}
				copy(line[filled:], data[pos:pos+count])
				pos += count
				filled += count
			}
		}
		for r := 0; r < repeat && y < h.height; r++ {
			h.toGray(line, g.Pix[y*h.width:(y+1)*h.width])
			y++
		}
	}
	return g, pos, nil
}

const pwgHeader = 1796

// ReadPWG reads PWG raster page by page, handing each page on as soon as it is read.
func ReadPWG(data []byte, maxPages int, each func(GrayPage) error) (int, error) {
	if !bytes.HasPrefix(data, []byte("RaS2")) {
		return 0, fmt.Errorf("%w: no PWG raster", ErrRaster)
	}
	be := binary.BigEndian
	pos, pages := 4, 0
	for pos < len(data) {
		if pages >= maxPages {
			return pages, fmt.Errorf("%w: more than %d", ErrTooManyPages, maxPages)
		}
		if pos+pwgHeader > len(data) {
			return pages, fmt.Errorf("%w: a page header ends early", ErrRaster)
		}
		at := data[pos:]
		u := func(o int) int { return int(min(be.Uint32(at[o:]), math.MaxInt32)) }
		h := rasterHeader{xdpi: u(276), ydpi: u(280), width: u(372), height: u(376), bitsPerColor: u(384),
			bitsPerPixel: u(388), bytesPerLine: u(392), space: u(400)}
		if err := h.check(); err != nil {
			return pages, err
		}
		g, end, err := h.pixels(data, pos+pwgHeader)
		if err != nil {
			return pages, err
		}
		pos = end
		if err := each(GrayPage{g, float64(h.xdpi), float64(h.ydpi)}); err != nil {
			return pages, err
		}
		pages++
	}
	if pages == 0 {
		return 0, fmt.Errorf("%w: no pages", ErrRaster)
	}
	return pages, nil
}

// The colour spaces of Apple raster by their number in the page header.
var urfSpaces = []int{csSW, csSRGB, -1, csAdobe, csW, csRGB, -1}

// ReadURF reads Apple raster (URF) page by page.
func ReadURF(data []byte, maxPages int, each func(GrayPage) error) (int, error) {
	if len(data) < 12 || !bytes.HasPrefix(data, []byte("UNIRAST\x00")) {
		return 0, fmt.Errorf("%w: no Apple raster", ErrRaster)
	}
	be := binary.BigEndian
	declared := int(min(be.Uint32(data[8:]), math.MaxInt32))
	pos, pages := 12, 0
	for pos < len(data) && (declared == 0 || pages < declared) {
		if pages >= maxPages {
			return pages, fmt.Errorf("%w: more than %d", ErrTooManyPages, maxPages)
		}
		if pos+32 > len(data) {
			return pages, fmt.Errorf("%w: a page header ends early", ErrRaster)
		}
		hd := data[pos:]
		space := -1
		if int(hd[1]) < len(urfSpaces) {
			space = urfSpaces[hd[1]]
		}
		if space < 0 {
			return pages, fmt.Errorf("%w: an Apple raster colour space the fax does not take", ErrRaster)
		}
		channels := 3
		if space == csSW || space == csW {
			channels = 1
		}
		bpp := int(hd[0])
		width := int(min(be.Uint32(hd[12:]), math.MaxInt32))
		dpi := int(min(be.Uint32(hd[20:]), math.MaxInt32))
		h := rasterHeader{width: width, height: int(min(be.Uint32(hd[16:]), math.MaxInt32)), xdpi: dpi, ydpi: dpi,
			bitsPerPixel: bpp, bitsPerColor: bpp / channels, bytesPerLine: (width*bpp + 7) / 8, space: space}
		if err := h.check(); err != nil {
			return pages, err
		}
		g, end, err := h.pixels(data, pos+32)
		if err != nil {
			return pages, err
		}
		pos = end
		if err := each(GrayPage{g, float64(dpi), float64(dpi)}); err != nil {
			return pages, err
		}
		pages++
	}
	if pages == 0 {
		return 0, fmt.Errorf("%w: no pages", ErrRaster)
	}
	return pages, nil
}

// ReadJPEG reads a picture as one page that fills a page's width.
func ReadJPEG(data []byte, each func(GrayPage) error) (int, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxSide || cfg.Height > maxSide || cfg.Width*cfg.Height > maxPixels {
		return 0, fmt.Errorf("%w: the picture does not read or is too large", ErrRaster)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrRaster, err)
	}
	g := grayOfImage(img)
	// The page's width decides the scale
	dpi := math.Max(50, float64(g.Width)/8)
	return 1, each(GrayPage{g, dpi, dpi})
}

func grayOfImage(img image.Image) *document.Gray {
	b := img.Bounds()
	g := &document.Gray{Width: b.Dx(), Height: b.Dy(), Pix: make([]uint8, b.Dx()*b.Dy())}
	// The usual images read their bytes directly: the same values as At, without a call and a colour per pixel
	switch m := img.(type) {
	case *image.RGBA:
		for y := 0; y < g.Height; y++ {
			row := m.Pix[y*m.Stride:]
			for x := 0; x < g.Width; x++ {
				c := row[x*4 : x*4+4]
				g.Pix[y*g.Width+x] = grayOf(uint32(c[0])*0x101, uint32(c[1])*0x101, uint32(c[2])*0x101, uint32(c[3])*0x101)
			}
		}
		return g
	case *image.NRGBA:
		for y := 0; y < g.Height; y++ {
			row := m.Pix[y*m.Stride:]
			for x := 0; x < g.Width; x++ {
				c := row[x*4 : x*4+4]
				a := uint32(c[3])
				g.Pix[y*g.Width+x] = grayOf(uint32(c[0])*0x101*a/0xff, uint32(c[1])*0x101*a/0xff, uint32(c[2])*0x101*a/0xff, a*0x101)
			}
		}
		return g
	case *image.Gray:
		for y := 0; y < g.Height; y++ {
			copy(g.Pix[y*g.Width:(y+1)*g.Width], m.Pix[y*m.Stride:y*m.Stride+g.Width])
		}
		return g
	}
	for y := 0; y < g.Height; y++ {
		for x := 0; x < g.Width; x++ {
			r, gg, bb, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			g.Pix[y*g.Width+x] = grayOf(r, gg, bb, a)
		}
	}
	return g
}

// grayOf is a pixel's gray on white from its 16-bit premultiplied colour.
func grayOf(r, g, b, a uint32) uint8 {
	l := (float64(r)*299 + float64(g)*587 + float64(b)*114) / 1000 / 257
	al := float64(a) / 65535
	return uint8(l*al + 255*(1-al) + 0.5)
}

// ReadDocument reads a document of any format the printer takes.
func ReadDocument(format string, data []byte, maxPages int, each func(GrayPage) error) (int, error) {
	switch format {
	case "image/pwg-raster":
		return ReadPWG(data, maxPages, each)
	case "image/urf":
		return ReadURF(data, maxPages, each)
	case "image/jpeg":
		return ReadJPEG(data, each)
	}
	return 0, fmt.Errorf("%w: format %q", ErrRaster, format)
}

// ---- fax pages

// rotateLeft turns a page 90 degrees counter-clockwise: the top of a
// landscape page goes to the left edge, as a fax machine prints it.
func rotateLeft(p GrayPage) GrayPage {
	w, h := p.Height, p.Width
	out := make([]uint8, w*h)
	for y := 0; y < p.Height; y++ {
		for x := 0; x < p.Width; x++ {
			out[(p.Width-1-x)*w+y] = p.Pix[y*p.Width+x]
		}
	}
	return GrayPage{&document.Gray{Width: w, Height: h, Pix: out}, p.YDPI, p.XDPI}
}

// looksLikePhoto says a page is mostly a picture: its gray is drawn as dots, text is cut at the middle.
func looksLikePhoto(g *document.Gray) bool {
	mid := 0
	for _, v := range g.Pix {
		if v > 40 && v < 215 {
			mid++
		}
	}
	return float64(mid)/float64(max(1, len(g.Pix))) > 0.08
}

// FaxPage makes a fax page of a printed page: 1728 pixels wide at 204 dpi,
// 196 lines an inch (fine), the page's size kept where it fits the fax
// line, scaled to fit where it does not (Letter), a landscape page turned
// upright, on a page of A4's height as the server sends it.
func FaxPage(p GrayPage) *document.Page {
	if float64(p.Width)/p.XDPI > float64(p.Height)/p.YDPI {
		p = rotateLeft(p)
	}
	g := p.Gray
	dpi := p.XDPI
	if p.XDPI != p.YDPI {
		// Square pixels at the finer resolution
		dpi = math.Max(p.XDPI, p.YDPI)
		g = resampleNearest(g, int(float64(g.Width)*dpi/p.XDPI+0.5), int(float64(g.Height)*dpi/p.YDPI+0.5))
	}
	return document.Fit(g, dpi, document.FineYRes, 1, looksLikePhoto(g))
}

func resampleNearest(g *document.Gray, w, h int) *document.Gray {
	out := &document.Gray{Width: w, Height: h, Pix: make([]uint8, w*h)}
	for y := 0; y < h; y++ {
		sy := y * g.Height / h
		for x := 0; x < w; x++ {
			out.Pix[y*w+x] = g.Pix[sy*g.Width+x*g.Width/w]
		}
	}
	return out
}

// Preview draws a fax page small, in gray, with square pixels again.
func Preview(p *document.Page, width int) []byte {
	height := max(1, int(float64(p.Height)*(p.XRes/p.YRes)*float64(width)/float64(p.Width)+0.5))
	img := image.NewGray(image.Rect(0, 0, width, height))
	sx := float64(p.Width) / float64(width)
	sy := float64(p.Height) / float64(height)
	for ty := 0; ty < height; ty++ {
		y0 := int(float64(ty) * sy)
		y1 := max(y0+1, int(float64(ty+1)*sy))
		for tx := 0; tx < width; tx++ {
			x0 := int(float64(tx) * sx)
			x1 := max(x0+1, int(float64(tx+1)*sx))
			black := 0
			for y := y0; y < y1 && y < p.Height; y++ {
				for x := x0; x < x1 && x < p.Width; x++ {
					if p.Black(x, y) {
						black++
					}
				}
			}
			img.Pix[ty*img.Stride+tx] = uint8(255 - black*255/((y1-y0)*(x1-x0)))
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}
