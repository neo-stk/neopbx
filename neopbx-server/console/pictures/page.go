package pictures

import (
	"bytes"
	"image"
	"image/color"

	"golang.org/x/image/draw"
)

// Page draws a whole picture anew, on white, for people to look at together
// (docs/meetings.md): upright, no larger than width by height and never larger
// than it was. It takes the limits of a profile picture, and its places in
// decoding. One more than six times as high as wide is refused with ErrSize.
func Page(data []byte, limit, width, height int) (*image.NRGBA, error) {
	kind, cfg, err := check(data, limit)
	if err != nil {
		return nil, err
	}
	canvas := image.Rect(0, 0, cfg.Width, cfg.Height)
	o := 1
	if kind == "image/jpeg" {
		o = orientation(data)
	}
	if o >= 5 { // it lies on its side
		width, height, cfg.Width, cfg.Height = height, width, cfg.Height, cfg.Width
	}
	if cfg.Height > 6*cfg.Width {
		return nil, ErrSize
	}
	small, err := decodeWithin(data, canvas, width, height)
	if err != nil {
		return nil, err
	}
	return upright(small, o), nil
}

// decodeWithin draws the whole canvas: the first frame of a GIF may be a part
// of it.
func decodeWithin(data []byte, canvas image.Rectangle, width, height int) (*image.NRGBA, error) {
	decoding <- struct{}{}
	defer func() { <-decoding }()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrBroken
	}
	w, h := canvas.Dx(), canvas.Dy()
	if w > width {
		w, h = width, max(1, h*width/w)
	}
	if h > height {
		w, h = max(1, w*height/h), height
	}
	return shrink(img, canvas, w, h), nil
}

// shrink draws the part b of img on white at w by h, which must not be larger. Each
// pixel is the mean of what it covers. The image is read a few rows at a
// time: scaling a large one takes hardly more memory than the result.
func shrink(img image.Image, b image.Rectangle, w, h int) *image.NRGBA {
	const rows = 32
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	strip := image.NewRGBA(image.Rect(0, 0, b.Dx(), min(rows, b.Dy())))
	white := image.NewUniform(color.White)
	wide, high := float32(b.Dx())/float32(w), float32(b.Dy())/float32(h)
	line, sum := make([]float32, 3*w), make([]float32, 3*w)
	y, room := 0, high
	flush := func() {
		pix := out.Pix[y*out.Stride:]
		for x := range w {
			for c := range 3 {
				pix[4*x+c] = uint8(min(255, sum[3*x+c]/high+0.5))
			}
			pix[4*x+3] = 255
		}
		clear(sum)
		y, room = y+1, high
	}
	for top := 0; top < b.Dy(); top += rows {
		n := min(rows, b.Dy()-top)
		part := image.Rect(0, 0, b.Dx(), n)
		draw.Draw(strip, part, white, image.Point{}, draw.Src)
		draw.Draw(strip, part, img, image.Pt(b.Min.X, b.Min.Y+top), draw.Over)
		for i := range n {
			across(line, strip.Pix[i*strip.Stride:][:4*b.Dx()], wide)
			// A row can belong to two rows of the result, a share to each
			for rest := float32(1); rest > 1e-3 && y < h; {
				share := min(rest, room)
				for k, v := range line {
					sum[k] += v * share
				}
				rest, room = rest-share, room-share
				if room <= 1e-3 {
					flush()
				}
			}
		}
	}
	if y < h {
		flush()
	}
	return out
}

// across takes a row of RGBA pixels together, wide of them to one of line.
func across(line []float32, pix []uint8, wide float32) {
	clear(line)
	x, room := 0, wide
	for i := 0; i < len(pix); i += 4 {
		r, g, b := float32(pix[i]), float32(pix[i+1]), float32(pix[i+2])
		for rest := float32(1); rest > 1e-3 && x < len(line); {
			share := min(rest, room)
			line[x] += r * share
			line[x+1] += g * share
			line[x+2] += b * share
			rest, room = rest-share, room-share
			if room <= 1e-3 {
				x, room = x+3, wide
			}
		}
	}
	for i := range line {
		line[i] /= wide
	}
}
