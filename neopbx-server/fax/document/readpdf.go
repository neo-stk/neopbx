package document

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
)

var (
	ownPage  = regexp.MustCompile(`/Type /Page /Parent 2 0 R /MediaBox \[0 0 ([0-9]+\.[0-9]{2}) ([0-9]+\.[0-9]{2})\]`)
	ownImage = regexp.MustCompile(`/Subtype /Image /Width ([0-9]{1,5}) /Height ([0-9]{1,5}) /ColorSpace /DeviceGray /BitsPerComponent 1 /Decode \[1 0\] /Filter /FlateDecode /Length ([0-9]{1,9}) >>\nstream\n`)
)

// Pages are the pages of a document that are read one at a time, so a long fax
// never is in memory as a whole.
type Pages interface {
	Len() int
	// Size is a page's size in inches.
	Size(i int) (width, height float64)
	Page(i int) (*Page, error)
}

// PageList are pages that are in memory already.
type PageList []*Page

// Len implements Pages.
func (l PageList) Len() int { return len(l) }

// Size implements Pages.
func (l PageList) Size(i int) (float64, float64) {
	return float64(l[i].Width) / l[i].XRes, float64(l[i].Height) / l[i].YRes
}

// Page implements Pages.
func (l PageList) Page(i int) (*Page, error) { return l[i], nil }

// ownPDF is a PDF this package wrote, by where its pictures are.
type ownPDF struct {
	r    io.ReaderAt
	list []ownPicture
}

type ownPicture struct {
	w, h          float64 // points
	width, height int
	at, length    int64
}

// ownHead is far more than PDF writes between two pictures.
const ownHead = 4 << 10

// OpenPDF finds the pages of a PDF this package wrote (PDF), which Page then
// reads dot for dot. Any other PDF fails with ErrUnsupported.
func OpenPDF(r io.ReaderAt, size int64, lim Limits) (Pages, error) {
	d := &ownPDF{r: r}
	head := make([]byte, ownHead)
	for pos := int64(0); pos < size; {
		n, err := r.ReadAt(head, pos)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		b := head[:n]
		m := ownPage.FindSubmatchIndex(b)
		if m == nil {
			break
		}
		p := ownPicture{}
		p.w, _ = strconv.ParseFloat(string(b[m[2]:m[3]]), 64)
		p.h, _ = strconv.ParseFloat(string(b[m[4]:m[5]]), 64)
		i := ownImage.FindSubmatchIndex(b[m[1]:])
		if i == nil {
			return nil, ErrUnsupported
		}
		rest := b[m[1]:]
		p.width, _ = strconv.Atoi(string(rest[i[2]:i[3]]))
		p.height, _ = strconv.Atoi(string(rest[i[4]:i[5]]))
		p.length, _ = strconv.ParseInt(string(rest[i[6]:i[7]]), 10, 64)
		p.at = pos + int64(m[1]) + int64(i[1])
		if p.length > size-p.at || p.w <= 0 || p.h <= 0 || p.width < 1 || p.height < 1 {
			return nil, fmt.Errorf("%w: a page ends early", ErrCorrupt)
		}
		if len(d.list) == lim.MaxPages || p.width*p.height > lim.MaxPagePixels {
			return nil, tooLarge("page %d of %d by %d pixels", len(d.list)+1, p.width, p.height)
		}
		d.list = append(d.list, p)
		pos = p.at + p.length
	}
	if len(d.list) == 0 {
		return nil, ErrUnsupported
	}
	return d, nil
}

func (d *ownPDF) Len() int { return len(d.list) }

func (d *ownPDF) Size(i int) (float64, float64) { return d.list[i].w / 72, d.list[i].h / 72 }

func (d *ownPDF) Page(i int) (*Page, error) {
	p := d.list[i]
	pg := NewPage(p.width, p.height, float64(p.width)/p.w*72, float64(p.height)/p.h*72)
	zr, err := zlib.NewReader(bufio.NewReaderSize(io.NewSectionReader(d.r, p.at, p.length), 32<<10))
	if err != nil {
		return nil, fmt.Errorf("%w: page %d", ErrCorrupt, i+1)
	}
	if _, err := io.ReadFull(zr, pg.Bits); err != nil {
		return nil, fmt.Errorf("%w: page %d", ErrCorrupt, i+1)
	}
	return pg, nil
}

// ReadPDF reads the pages of a PDF this package wrote that is in memory.
func ReadPDF(data []byte, lim Limits, each func(*Page) error) (int, error) {
	d, err := OpenPDF(bytes.NewReader(data), int64(len(data)), lim)
	if err != nil {
		return 0, err
	}
	for i := range d.Len() {
		p, err := d.Page(i)
		if err != nil {
			return i, err
		}
		if err := each(p); err != nil {
			return i, err
		}
	}
	return d.Len(), nil
}
