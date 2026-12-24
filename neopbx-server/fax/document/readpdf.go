package document

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"regexp"
	"strconv"
)

var (
	ownPage  = regexp.MustCompile(`/Type /Page /Parent 2 0 R /MediaBox \[0 0 ([0-9]+\.[0-9]{2}) ([0-9]+\.[0-9]{2})\]`)
	ownImage = regexp.MustCompile(`/Subtype /Image /Width ([0-9]{1,5}) /Height ([0-9]{1,5}) /ColorSpace /DeviceGray /BitsPerComponent 1 /Decode \[1 0\] /Filter /FlateDecode /Length ([0-9]{1,9}) >>\nstream\n`)
)

// ReadPDF reads the pages of a PDF this package wrote (PDF), dot for dot, so a
// fax is printed as it came. Any other PDF fails with ErrUnsupported.
func ReadPDF(data []byte, lim Limits, each func(*Page) error) (int, error) {
	pages := 0
	for {
		m := ownPage.FindSubmatchIndex(data)
		if m == nil {
			if pages == 0 {
				return 0, ErrUnsupported
			}
			return pages, nil
		}
		w, _ := strconv.ParseFloat(string(data[m[2]:m[3]]), 64)
		h, _ := strconv.ParseFloat(string(data[m[4]:m[5]]), 64)
		data = data[m[1]:]
		i := ownImage.FindSubmatchIndex(data)
		if i == nil {
			return pages, ErrUnsupported
		}
		width, _ := strconv.Atoi(string(data[i[2]:i[3]]))
		height, _ := strconv.Atoi(string(data[i[4]:i[5]]))
		length, _ := strconv.Atoi(string(data[i[6]:i[7]]))
		data = data[i[1]:]
		if length > len(data) || w <= 0 || h <= 0 || width < 1 || height < 1 {
			return pages, fmt.Errorf("%w: a page ends early", ErrCorrupt)
		}
		if pages++; pages > lim.MaxPages || width*height > lim.MaxPagePixels {
			return pages - 1, tooLarge("page %d of %d by %d pixels", pages, width, height)
		}
		pg := NewPage(width, height, float64(width)/w*72, float64(height)/h*72)
		zr, err := zlib.NewReader(bytes.NewReader(data[:length]))
		if err != nil {
			return pages - 1, fmt.Errorf("%w: page %d", ErrCorrupt, pages)
		}
		if _, err := io.ReadFull(zr, pg.Bits); err != nil {
			return pages - 1, fmt.Errorf("%w: page %d", ErrCorrupt, pages)
		}
		data = data[length:]
		if err := each(pg); err != nil {
			return pages - 1, err
		}
	}
}
