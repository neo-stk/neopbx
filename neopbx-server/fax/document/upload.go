package document

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"time"

	"golang.org/x/image/bmp"
	xtiff "golang.org/x/image/tiff"
	"golang.org/x/image/webp"
)

// Kind is the type of an upload, found from its content.
type Kind string

// The kinds FromUpload takes.
const (
	KindPDF  Kind = "pdf"
	KindPNG  Kind = "png"
	KindJPEG Kind = "jpeg"
	KindGIF  Kind = "gif"
	KindWebP Kind = "webp"
	KindBMP  Kind = "bmp"
	KindTIFF Kind = "tiff"
)

// Sniff names the kind of a file by its first bytes, "" when it is none of
// them. The name and the type the browser sent are never trusted.
func Sniff(data []byte) Kind {
	head := data
	if len(head) > 1024 {
		head = head[:1024]
	}
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return KindPNG
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		return KindJPEG
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return KindGIF
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return KindWebP
	case bytes.HasPrefix(data, []byte("BM")):
		return KindBMP
	case bytes.HasPrefix(data, []byte("II*\x00")), bytes.HasPrefix(data, []byte("MM\x00*")):
		return KindTIFF
	case bytes.Contains(head, []byte("%PDF-")):
		return KindPDF
	}
	return ""
}

// UploadOptions are the limits and the form of the pages FromUpload makes.
type UploadOptions struct {
	// MaxBytes and MaxPages bound the upload.
	MaxBytes, MaxPages int
	// YRes is the vertical resolution: FineYRes or NormalYRes.
	YRes float64
	// Rasterizer draws PDFs; nil refuses them with ErrNoRasterizer.
	Rasterizer Rasterizer
}

// The limits of an image upload.
const (
	maxImageSide   = 12000
	maxImagePixels = 40_000_000
	// maxPDFInches is the largest PDF page side, a little over A3.
	maxPDFInches = 20
	// rasterDPI is the resolution PDF pages are drawn at: the fax's
	// horizontal one.
	rasterDPI = 204
	// imageMaxScale is how far a small image may grow on the page.
	imageMaxScale = 2
	// imageTime is how long decoding one image may take, as long as
	// Poppler has for one page.
	imageTime = time.Minute
)

// FromUpload turns an uploaded PDF or image into fax pages. A PDF gives one
// page per page; an image one page; a bilevel TIFF one page per page. It
// ends with ctx; the caller asks ctx whether that was the reason.
func FromUpload(ctx context.Context, data []byte, o UploadOptions) ([]*Page, error) {
	if o.MaxBytes > 0 && len(data) > o.MaxBytes {
		return nil, tooLarge("%d bytes", len(data))
	}
	if o.YRes == 0 {
		o.YRes = FineYRes
	}
	kind := Sniff(data)
	switch kind {
	case "":
		return nil, ErrUnsupported
	case KindPDF:
		if o.Rasterizer == nil {
			return nil, ErrNoRasterizer
		}
		var pages []*Page
		err := o.Rasterizer.Rasterize(ctx, data, rasterDPI, o.MaxPages, maxPDFInches, func(g *Gray) error {
			pages = append(pages, Fit(g, rasterDPI, o.YRes, 1.5, false))
			return nil
		})
		return pages, err
	case KindTIFF:
		pages, err := fromFaxTIFF(ctx, data, o)
		if err == nil {
			return pages, nil
		}
		if !isNotFax(err) {
			return nil, err
		}
	}
	img, err := decodeImage(ctx, kind, data)
	if err != nil {
		return nil, err
	}
	return []*Page{Fit(grayOf(img), 100, o.YRes, imageMaxScale, true)}, nil
}

func isNotFax(err error) bool { return errors.Is(err, ErrNotFax) }

// fromFaxTIFF reads a bilevel TIFF and fits each page.
func fromFaxTIFF(ctx context.Context, data []byte, o UploadOptions) ([]*Page, error) {
	var pages []*Page
	lim := Limits{MaxBytes: o.MaxBytes, MaxPages: o.MaxPages, MaxPagePixels: maxImagePixels}
	_, err := ReadTIFF(data, lim, func(p *Page) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Making the pixels square must not grow the page past the image
		// limit: the resolutions come from the file.
		if p.YRes > 0 && float64(p.Width)*float64(p.Height)*max(1, p.XRes/p.YRes) > maxImagePixels {
			return tooLarge("a page of %d by %d pixels at %.0f by %.0f dpi", p.Width, p.Height, p.XRes, p.YRes)
		}
		g := &Gray{Width: p.Width, Height: p.Height, Pix: make([]uint8, p.Width*p.Height)}
		for y := 0; y < p.Height; y++ {
			for x := 0; x < p.Width; x++ {
				if !p.Black(x, y) {
					g.Pix[y*p.Width+x] = 255
				}
			}
		}
		// Treat the pixels as square at the finer resolution.
		pages = append(pages, Fit(stretch(g, p.XRes, p.YRes), p.XRes, o.YRes, 1, false))
		return nil
	})
	return pages, err
}

// stretch makes the pixels of a page with two resolutions square.
func stretch(g *Gray, xres, yres float64) *Gray {
	if xres == yres || yres <= 0 {
		return g
	}
	return resample(g, g.Width, max(1, int(float64(g.Height)*xres/yres+0.5)))
}

// ctxReader reads from memory until its context ends. The decoders of
// images know no context, but each reads on while it works.
type ctxReader struct {
	ctx context.Context
	r   *bytes.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// ReadAt is what the TIFF decoder reads through.
func (c ctxReader) ReadAt(p []byte, off int64) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.ReadAt(p, off)
}

func decodeImage(ctx context.Context, kind Kind, data []byte) (image.Image, error) {
	type codec struct {
		config func(io.Reader) (image.Config, error)
		decode func(io.Reader) (image.Image, error)
	}
	codecs := map[Kind]codec{
		KindPNG:  {png.DecodeConfig, png.Decode},
		KindJPEG: {jpeg.DecodeConfig, jpeg.Decode},
		KindGIF:  {gif.DecodeConfig, gif.Decode},
		KindWebP: {webp.DecodeConfig, webp.Decode},
		KindBMP:  {bmp.DecodeConfig, bmp.Decode},
		KindTIFF: {xtiff.DecodeConfig, xtiff.Decode},
	}
	c, ok := codecs[kind]
	if !ok {
		return nil, ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, imageTime)
	defer cancel()
	cfg, err := c.config(ctxReader{ctx, bytes.NewReader(data)})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxImageSide || cfg.Height > maxImageSide || cfg.Width*cfg.Height > maxImagePixels {
		return nil, tooLarge("an image of %d by %d pixels", cfg.Width, cfg.Height)
	}
	img, err := c.decode(ctxReader{ctx, bytes.NewReader(data)})
	if ctx.Err() != nil {
		return nil, tooLarge("an image that takes longer than %s", imageTime)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	return img, nil
}
