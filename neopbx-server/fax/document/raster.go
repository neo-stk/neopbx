package document

import (
	"bytes"
	"image"
	"image/png"
	"math"
)

// Gray is an image of 8-bit gray values, 0 black and 255 white, row by
// row without padding.
type Gray struct {
	Width, Height int
	Pix           []uint8
}

// grayOf converts any image to Gray, with transparent parts on white. The
// common types take a fast path.
func grayOf(img image.Image) *Gray {
	b := img.Bounds()
	g := &Gray{Width: b.Dx(), Height: b.Dy(), Pix: make([]uint8, b.Dx()*b.Dy())}
	switch src := img.(type) {
	case *image.Gray:
		for y := 0; y < g.Height; y++ {
			copy(g.Pix[y*g.Width:(y+1)*g.Width], src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y):])
		}
		return g
	case *image.YCbCr:
		for y := 0; y < g.Height; y++ {
			copy(g.Pix[y*g.Width:(y+1)*g.Width], src.Y[src.YOffset(b.Min.X, b.Min.Y+y):])
		}
		return g
	}
	for y := 0; y < g.Height; y++ {
		for x := 0; x < g.Width; x++ {
			r, gg, bb, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			// Composite on white: the colours are premultiplied.
			white := 0xffff - a
			lum := (19595*(r+white) + 38470*(gg+white) + 7471*(bb+white) + 1<<15) >> 24
			if lum > 255 {
				lum = 255
			}
			g.Pix[y*g.Width+x] = uint8(lum)
		}
	}
	return g
}

// contribution is one source pixel's share in a target pixel.
type contribution struct {
	index  int
	weight float32
}

// contributions spreads src pixels over dst pixels by the area each covers.
func contributions(src, dst int) [][]contribution {
	out := make([][]contribution, dst)
	scale := float64(src) / float64(dst)
	for d := 0; d < dst; d++ {
		s0, s1 := float64(d)*scale, float64(d+1)*scale
		for i := int(math.Floor(s0)); i < int(math.Ceil(s1)) && i < src; i++ {
			overlap := math.Min(s1, float64(i+1)) - math.Max(s0, float64(i))
			if overlap > 0 {
				out[d] = append(out[d], contribution{index: i, weight: float32(overlap / scale)})
			}
		}
	}
	return out
}

// resample scales a gray image to tw by th pixels by area.
func resample(g *Gray, tw, th int) *Gray {
	cx := contributions(g.Width, tw)
	cy := contributions(g.Height, th)
	tmp := make([]float32, tw*g.Height)
	for y := 0; y < g.Height; y++ {
		row := g.Pix[y*g.Width : (y+1)*g.Width]
		for x, cs := range cx {
			var v float32
			for _, c := range cs {
				v += float32(row[c.index]) * c.weight
			}
			tmp[y*tw+x] = v
		}
	}
	out := &Gray{Width: tw, Height: th, Pix: make([]uint8, tw*th)}
	acc := make([]float32, tw)
	for y, cs := range cy {
		clear(acc)
		for _, c := range cs {
			row := tmp[c.index*tw : (c.index+1)*tw]
			for x := range acc {
				acc[x] += row[x] * c.weight
			}
		}
		for x, v := range acc {
			out.Pix[y*tw+x] = uint8(math.Max(0, math.Min(255, float64(v)+0.5)))
		}
	}
	return out
}

// Fit places a gray image on a fax page at the vertical resolution yres:
// scaled to fit the page's width and height (srcDPI is the image's
// resolution, maxScale how far it may grow), centred across, at the top.
// dither spreads gray as dots (photos); without it gray is cut at the
// middle (text).
func Fit(g *Gray, srcDPI, yres, maxScale float64, dither bool) *Page {
	page := NewPage(FaxWidth, A4Rows(yres), FaxXRes, yres)
	if g.Width == 0 || g.Height == 0 {
		return page
	}
	pageW := float64(FaxWidth) / FaxXRes
	pageH := float64(page.Height) / yres
	wIn, hIn := float64(g.Width)/srcDPI, float64(g.Height)/srcDPI
	s := math.Min(pageW/wIn, pageH/hIn)
	if maxScale > 0 && s > maxScale {
		s = maxScale
	}
	tw := max(1, min(FaxWidth, int(math.Round(wIn*s*FaxXRes))))
	th := max(1, min(page.Height, int(math.Round(hIn*s*yres))))
	scaled := resample(g, tw, th)
	left := (FaxWidth - tw) / 2
	if dither {
		ditherInto(page, scaled, left)
	} else {
		for y := 0; y < th; y++ {
			for x := 0; x < tw; x++ {
				if scaled.Pix[y*tw+x] < 128 {
					page.Set(left+x, y)
				}
			}
		}
	}
	return page
}

// ditherInto draws g onto page with Floyd and Steinberg's error diffusion.
func ditherInto(page *Page, g *Gray, left int) {
	cur := make([]float32, g.Width+2)
	next := make([]float32, g.Width+2)
	for y := 0; y < g.Height; y++ {
		for x := 0; x < g.Width; x++ {
			cur[x+1] += float32(g.Pix[y*g.Width+x])
		}
		for x := 0; x < g.Width; x++ {
			v := cur[x+1]
			var out float32 = 255
			if v < 128 {
				out = 0
				page.Set(left+x, y)
			}
			e := v - out
			cur[x+2] += e * 7 / 16
			next[x] += e * 3 / 16
			next[x+1] += e * 5 / 16
			next[x+2] += e * 1 / 16
		}
		cur, next = next, cur
		clear(next)
	}
}

// Picture draws a fax page width pixels wide in gray, each pixel the share
// of white in the part of the page it covers, with the page's own aspect
// (its two resolutions taken into account).
func (p *Page) Picture(width int) *Gray {
	if width < 1 {
		width = 1
	}
	height := int(float64(p.Height)*p.XRes/p.YRes*float64(width)/float64(p.Width) + 0.5)
	if height < 1 {
		height = 1
	}
	g := &Gray{Width: width, Height: height, Pix: make([]uint8, width*height)}
	for y := 0; y < height; y++ {
		y0, y1 := y*p.Height/height, (y+1)*p.Height/height
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < width; x++ {
			x0, x1 := x*p.Width/width, (x+1)*p.Width/width
			if x1 <= x0 {
				x1 = x0 + 1
			}
			black := 0
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					if p.Black(sx, sy) {
						black++
					}
				}
			}
			g.Pix[y*width+x] = uint8(255 - black*255/((y1-y0)*(x1-x0)))
		}
	}
	return g
}

// PNG encodes the picture as PNG.
func (g *Gray) PNG() ([]byte, error) {
	img := &image.Gray{Pix: g.Pix, Stride: g.Width, Rect: image.Rect(0, 0, g.Width, g.Height)}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
