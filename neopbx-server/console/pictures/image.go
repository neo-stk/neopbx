// Package pictures keeps people's profile pictures. A picture comes from
// the person's own upload, from an admin, from the sign-in provider's
// picture claim or from the photo of the directory entry. The server never
// keeps or hands on what it was given: Make decodes the image (JPEG, PNG,
// WebP or the first frame of a GIF; never SVG), turns it upright, cuts the
// middle square and encodes it again in two sizes, so metadata and
// anything else hidden in the file is gone. Viewers load the server's copy
// only, under an address that names its version (docs/accounts.md).
package pictures

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	_ "image/gif" // Decode reads the first frame of a GIF
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // Decode reads WebP
)

// The sides of the stored squares, in pixels.
const (
	SmallSide = 96
	LargeSide = 512
)

// Limits of a picture the server takes.
const (
	// MaxUploadBytes is the largest upload.
	MaxUploadBytes = 8 << 20
	// MaxFetchBytes is the largest picture fetched from a provider or
	// read from the directory.
	MaxFetchBytes = 2 << 20
	// MaxSide and MaxPixels bound the decoded image, so a small file
	// cannot unpack into a huge one.
	MaxSide   = 10000
	MaxPixels = 24_000_000
	// MaxScans bounds the scans of a progressive JPEG. The decoder walks
	// every block once per scan, so a small file of thousands of empty
	// scans would keep a core busy for an hour. Encoders write about ten.
	MaxScans = 64
)

// decoding holds one place for each picture being decoded: a large one
// takes a few hundred MB while it is, so only a few are decoded at once.
var decoding = make(chan struct{}, 2)

// The refusals of a picture. Each is the end of a language key
// (api_errors.avatar_<reason>).
var (
	ErrType     = errors.New("type")      // not JPEG, PNG, WebP or GIF (SVG among them)
	ErrBroken   = errors.New("broken")    // the bytes do not decode
	ErrSize     = errors.New("size")      // a side over MaxSide, too many pixels, or none
	ErrTooLarge = errors.New("too_large") // more bytes than the limit
)

// Picture is a picture as the server stores it.
type Picture struct {
	// ContentType is image/jpeg, or image/png for a picture with
	// transparent parts.
	ContentType string
	Small       []byte
	Large       []byte
	// Version names the picture; it changes with the picture.
	Version string
}

// Kind names the type of the bytes: image/jpeg, image/png, image/gif,
// image/webp, or "" for anything else.
func Kind(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "image/gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// check reads what the file says of itself before anything is decoded: its
// type and its size in pixels.
func check(data []byte, limit int) (kind string, cfg image.Config, err error) {
	if len(data) > limit {
		return "", cfg, ErrTooLarge
	}
	if kind = Kind(data); kind == "" {
		return "", cfg, ErrType
	}
	if cfg, _, err = image.DecodeConfig(bytes.NewReader(data)); err != nil {
		return "", cfg, ErrBroken
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxSide || cfg.Height > MaxSide || cfg.Width*cfg.Height > MaxPixels {
		return "", cfg, ErrSize
	}
	if kind == "image/jpeg" && jpegScans(data) > MaxScans {
		return "", cfg, ErrBroken
	}
	return kind, cfg, nil
}

// Make checks the bytes and makes the stored picture from them.
func Make(data []byte, limit int) (Picture, error) {
	kind, _, err := check(data, limit)
	if err != nil {
		return Picture{}, err
	}
	large, err := decodeSquare(data, LargeSide)
	if err != nil {
		return Picture{}, err
	}
	small := scale(large, large.Bounds(), SmallSide)
	if kind == "image/jpeg" {
		// The middle square of a turned picture is the turned middle
		// square, so the small squares are turned, not the whole photo
		o := orientation(data)
		large, small = upright(large, o), upright(small, o)
	}
	p := Picture{ContentType: "image/jpeg"}
	if opaque(large) {
		if p.Small, err = encodeJPEG(small); err == nil {
			p.Large, err = encodeJPEG(large)
		}
	} else {
		p.ContentType = "image/png"
		if p.Small, err = encodePNG(small); err == nil {
			p.Large, err = encodePNG(large)
		}
	}
	if err != nil {
		return Picture{}, err
	}
	sum := sha256.New()
	sum.Write(p.Small)
	sum.Write(p.Large)
	p.Version = hex.EncodeToString(sum.Sum(nil))[:16]
	return p, nil
}

// decodeSquare decodes the picture and draws its middle square at side
// pixels, waiting for a place in decoding.
func decodeSquare(data []byte, side int) (*image.NRGBA, error) {
	decoding <- struct{}{}
	defer func() { <-decoding }()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrBroken
	}
	return scale(img, middle(img.Bounds()), side), nil
}

// middle is the middle square of a rectangle.
func middle(b image.Rectangle) image.Rectangle {
	side := min(b.Dx(), b.Dy())
	x, y := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	return image.Rect(x, y, x+side, y+side)
}

// scale draws the square src of img at side pixels, or at its own size
// when it is smaller: a small picture is not blown up.
func scale(img image.Image, src image.Rectangle, side int) *image.NRGBA {
	side = min(side, src.Dx())
	out := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.CatmullRom.Scale(out, out.Bounds(), img, src, draw.Src, nil)
	return out
}

// jpegScans counts the scans of a JPEG, read the way the decoder reads
// its markers.
func jpegScans(data []byte) int {
	n := 0
	for i := 2; i+1 < len(data); {
		if data[i] != 0xff {
			// Entropy-coded data of a scan
			i++
			continue
		}
		m := data[i+1]
		switch {
		case m == 0xff:
			i++
			continue
		case m == 0x00, m >= 0xd0 && m <= 0xd7:
			i += 2
			continue
		case m == 0xd9:
			return n
		}
		if i+3 >= len(data) {
			return n
		}
		if m == 0xda {
			n++
		}
		i += 2 + (int(data[i+2])<<8 | int(data[i+3]))
	}
	return n
}

func opaque(img *image.NRGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xff {
			return false
		}
	}
	return true
}

func encodeJPEG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	return buf.Bytes(), err
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, img)
	return buf.Bytes(), err
}

// upright turns a decoded JPEG the way its EXIF orientation (1 to 8) says,
// since the tag is gone once the picture is encoded again.
func upright(img *image.NRGBA, o int) *image.NRGBA {
	if o < 2 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			out.Set(nx, ny, color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)))
		}
	}
	return out
}

// orientation reads the EXIF orientation of a JPEG, 1 when it has none.
func orientation(data []byte) int {
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xff {
			return 1
		}
		marker := data[i+1]
		if marker == 0xda || marker == 0xd9 {
			return 1
		}
		n := int(data[i+2])<<8 | int(data[i+3])
		if n < 2 || i+2+n > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+n]
		if marker == 0xe1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return exifOrientation(seg[6:])
		}
		i += 2 + n
	}
	return 1
}

func exifOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var u16 func([]byte) int
	var u32 func([]byte) int
	switch string(t[:2]) {
	case "II":
		u16 = func(b []byte) int { return int(b[0]) | int(b[1])<<8 }
		u32 = func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 | int(b[3])<<24 }
	case "MM":
		u16 = func(b []byte) int { return int(b[1]) | int(b[0])<<8 }
		u32 = func(b []byte) int { return int(b[3]) | int(b[2])<<8 | int(b[1])<<16 | int(b[0])<<24 }
	default:
		return 1
	}
	off := u32(t[4:8])
	if off < 8 || off+2 > len(t) {
		return 1
	}
	n := u16(t[off:])
	for k := 0; k < n; k++ {
		e := off + 2 + 12*k
		if e+12 > len(t) {
			return 1
		}
		if u16(t[e:]) == 0x0112 {
			return u16(t[e+8:])
		}
	}
	return 1
}
