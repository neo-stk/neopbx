// Package paper lays fax pages out on the paper of a printer and writes them in
// a format it takes: PDF, PWG raster or Apple raster. A fax is black and white,
// so every dot stays black or white; the page is made smaller where the paper
// or its edges need it, and never cut.
package paper

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
)

// ErrFormat is a printer that takes none of the formats.
var ErrFormat = errors.New("paper: the printer takes neither PDF nor PWG raster nor Apple raster")

// edge is the least border kept, in inches: hardly any printer prints up to
// the edge, and one that does not say loses the outer lines.
const edge = 0.17

// Options are the settings of the printer.
type Options struct {
	TwoSided bool
	Copies   int
	// Format is the format to write, "" for the printer's best (ipp.Info.Format).
	Format string
}

// Lay makes a print job of pages for a printer. The job has no name yet. The
// document is made while it is written, one page at a time.
func Lay(pages document.Pages, info ipp.Info, o Options) (ipp.Job, error) {
	if pages.Len() == 0 {
		return ipp.Job{}, document.ErrCorrupt
	}
	format := o.Format
	if format == "" {
		format = info.Format()
	}
	tallest := 0.0
	for i := range pages.Len() {
		// A page that goes over several sheets does not choose the paper
		if _, h := pages.Size(i); h <= tall {
			tallest = max(tallest, h)
		}
	}
	media := info.Paper(tallest)
	job := ipp.Job{Format: format, Media: media.Name, TwoSided: o.TwoSided && info.TwoSided, Copies: max(1, o.Copies)}
	s := sheet{pages: pages, media: media, marginX: max(edge, info.MarginX), marginY: max(edge, info.MarginY)}
	if media.Width <= 2*s.marginX || media.Height <= 2*s.marginY {
		// It names a paper with no room between its edges
		return job, ErrFormat
	}
	once := s.plan()
	sheets := once
	if job.Copies > info.Copies {
		// A printer that makes no copies gets the pages as often
		if job.TwoSided && len(once)%2 == 1 {
			// The next copy starts on a new sheet
			once = append(once, part{page: -1})
		}
		sheets = slices.Repeat(once, job.Copies)
		job.Copies = 1
	}
	job.Sheets = len(sheets)
	switch format {
	case ipp.FormatPDF:
		job.Write = func(w io.Writer) error { return s.pdf(w, once, len(sheets)/len(once)) }
	case ipp.FormatPWG:
		job.Write = func(w io.Writer) error { return s.pwg(w, sheets, info, job.TwoSided) }
	case ipp.FormatURF:
		job.Write = func(w io.Writer) error { return s.urf(w, sheets, info, job.TwoSided) }
	default:
		return job, ErrFormat
	}
	return job, nil
}

const (
	// tall is a page of A4 with a tenth more, in inches: up to there a page is
	// made to fit one sheet.
	tall = 11.69 * 1.1
	// again is how much of a long page the next sheet repeats, in inches, so a
	// line at the end of a sheet is whole on one of the two.
	again = 0.25
	// most is how many sheets a page may take; a longer one gets small instead.
	most = 40
)

// part is what goes on one side of a sheet: some rows of a page, or nothing
// (page -1).
type part struct {
	page       int
	from, upto float64 // inches of the page
	scale      float64
	// split is a part of a page that goes over several sheets.
	split bool
}

// plan spreads the pages over sheets. A page much longer than the paper goes
// over several, as wide as every other page, instead of getting too small to
// read.
func (s sheet) plan() []part {
	var out []part
	room := s.media.Height - 2*s.marginY
	for i := range s.pages.Len() {
		w, h := s.pages.Size(i)
		wide := min(1, (s.media.Width-2*s.marginX)/w)
		rows := room / wide
		// Where a sheet holds hardly more than it repeats, going over several
		// helps nobody
		if h <= max(tall, s.media.Height*1.1) || h <= rows || rows < 4*again || (h-again)/(rows-again) > most {
			out = append(out, part{page: i, upto: h, scale: min(wide, room/h)})
			continue
		}
		for from := 0.0; ; from += rows - again {
			out = append(out, part{page: i, from: from, upto: min(h, from+rows), scale: wide, split: true})
			if from+rows >= h {
				break
			}
		}
	}
	return out
}

// Side is what goes on one side of a sheet.
type Side struct {
	Page *document.Page
	// Scale makes the page as large as it is printed, 1 for its own size.
	Scale float64
	// Top is whether it starts at the top instead of in the middle: a part of a
	// page that goes over several sheets.
	Top bool
}

// Sides spreads pages over sheets with room for width by height inches, for a
// print system that is given pictures. side draws one, best in order.
func Sides(pages document.Pages, width, height float64) (n int, side func(i int) (Side, error)) {
	s := sheet{pages: pages, media: ipp.Media{Width: width, Height: height}}
	list, r := s.plan(), s.reader()
	return len(list), func(i int) (Side, error) {
		p, err := r.part(list[i])
		return Side{Page: p, Scale: list[i].scale, Top: list[i].split}, err
	}
}

type sheet struct {
	pages            document.Pages
	media            ipp.Media
	marginX, marginY float64
}

// reader reads the parts of the pages in order and keeps the page it is on.
type reader struct {
	s    sheet
	page int
	pg   *document.Page
}

func (s sheet) reader() *reader { return &reader{s: s, page: -1} }

// part are the rows of a part as a page of their own; nil for nothing.
func (r *reader) part(p part) (*document.Page, error) {
	if p.page < 0 {
		return nil, nil
	}
	if r.page != p.page {
		r.pg = nil
		pg, err := r.s.pages.Page(p.page)
		if err != nil {
			return nil, err
		}
		r.page, r.pg = p.page, pg
	}
	pg := *r.pg
	from := min(pg.Height-1, int(p.from*pg.YRes+0.5))
	upto := max(from+1, min(pg.Height, int(p.upto*pg.YRes+0.5)))
	pg.Bits, pg.Height = pg.Bits[from*pg.Stride:upto*pg.Stride], upto-from
	return &pg, nil
}

// box is where a page goes on the sheet, in inches from its top left corner.
type box struct{ x, y, w, h float64 }

func (s sheet) place(p *document.Page, one part) box {
	w, h := float64(p.Width)/p.XRes*one.scale, float64(p.Height)/p.YRes*one.scale
	b := box{(s.media.Width - w) / 2, (s.media.Height - h) / 2, w, h}
	if one.split {
		// The sheets of a long page start at the top, the last one too
		b.y = s.marginY
	}
	return b
}

// pdfWriter counts what it writes, for the table of the objects.
type pdfWriter struct {
	w       io.Writer
	n       int64
	offsets []int64
	err     error
}

func (p *pdfWriter) printf(format string, args ...any) {
	if p.err != nil {
		return
	}
	var n int
	n, p.err = fmt.Fprintf(p.w, format, args...)
	p.n += int64(n)
}

func (p *pdfWriter) object(num int, format string, args ...any) {
	for len(p.offsets) < num {
		p.offsets = append(p.offsets, 0)
	}
	p.offsets[num-1] = p.n
	p.printf("%d 0 obj\n", num)
	p.printf(format, args...)
	p.printf("\nendobj\n")
}

// pdf writes the sides of once, and them again for each copy with the same
// pictures.
func (s sheet) pdf(w io.Writer, once []part, copies int) error {
	pt := func(inches float64) string { return strconv.FormatFloat(inches*72, 'f', 2, 64) }
	buffered := bufio.NewWriterSize(w, 64<<10)
	out := &pdfWriter{w: buffered}
	out.printf("%%PDF-1.4\n%%\xe2\xe3\xcf\xd3\n")
	// 1 is the catalog and 2 the page tree, written last; then the content and
	// the picture of each side, then a page for each side and copy
	pages := 3 + 2*len(once)
	r := s.reader()
	var img bytes.Buffer
	zw := zlib.NewWriter(&img)
	for i, one := range once {
		p, err := r.part(one)
		if err != nil {
			return err
		}
		content, width, height := "", 1, 1
		img.Reset()
		zw.Reset(&img)
		if p != nil {
			b := s.place(p, one)
			content = fmt.Sprintf("q %s 0 0 %s %s %s cm /Im0 Do Q", pt(b.w), pt(b.h), pt(b.x), pt(s.media.Height-b.y-b.h))
			width, height = p.Width, p.Height
			_, err = zw.Write(p.Bits)
		} else {
			_, err = zw.Write([]byte{0})
		}
		if err := errors.Join(err, zw.Close()); err != nil {
			return err
		}
		out.object(3+2*i, "<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
		out.object(4+2*i, "<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 1 /Decode [1 0] /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream",
			width, height, img.Len(), img.Bytes())
		if out.err != nil {
			return out.err
		}
	}
	kids := make([]string, 0, copies*len(once))
	for range copies {
		for i := range once {
			n := pages + len(kids)
			kids = append(kids, fmt.Sprintf("%d 0 R", n))
			out.object(n, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>",
				pt(s.media.Width), pt(s.media.Height), 4+2*i, 3+2*i)
		}
	}
	out.object(1, "<< /Type /Catalog /Pages 2 0 R /ViewerPreferences << /PrintScaling /None >> >>")
	out.object(2, "<< /Type /Pages /Count %d /Kids [ %s ] >>", len(kids), strings.Join(kids, " "))
	xref := out.n
	out.printf("xref\n0 %d\n0000000000 65535 f \n", len(out.offsets)+1)
	for _, o := range out.offsets {
		out.printf("%010d 00000 n \n", o)
	}
	out.printf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(out.offsets)+1, xref)
	return errors.Join(out.err, buffered.Flush())
}

// The colour spaces of PWG raster.
const (
	spaceBlack = 3
	spaceGray  = 18
	spaceRGB   = 19
)

// drawing is a sheet as dots: what fits a printer's resolution and page type.
type drawing struct {
	width, height int
	xdpi, ydpi    int
	// bits per dot: 1 (black is 1), 8 or 24 (white is 255)
	bits int
}

func (d drawing) stride() int { return (d.width*d.bits + 7) / 8 }

// spans maps the dots of the sheet to those of the page: for each dot from
// start on the first and the one after the last of the page's dots it stands
// for. A page drawn larger takes the dot under the middle; one drawn smaller
// takes all of them, so no thin line is lost.
func spans(start, length float64, dpi, dots, limit int) (first int, out [][2]int) {
	first = int(math.Round(start * float64(dpi)))
	n := min(max(1, int(math.Round(length*float64(dpi)))), limit-first)
	per := float64(dots) / float64(max(1, n))
	for i := 0; i < n; i++ {
		a := min(dots-1, int((float64(i)+0.5)*per))
		b := a + 1
		if per > 1 {
			a, b = int(float64(i)*per), min(dots, int(math.Ceil(float64(i+1)*per)))
		}
		out = append(out, [2]int{a, b})
	}
	return first, out
}

// draw writes the lines of a page on the sheet in the coding PWG and Apple
// raster share: a repeat count for the line, then runs of one dot (or byte of
// eight) or of different ones. turnX and turnY turn the back of a sheet.
func (s sheet) draw(out *bufio.Writer, d drawing, p *document.Page, one part, turnX, turnY bool) error {
	var left, top int
	var cols, rows [][2]int
	if p != nil {
		b := s.place(p, one)
		left, cols = spans(b.x, b.w, d.xdpi, p.Width, d.width)
		top, rows = spans(b.y, b.h, d.ydpi, p.Height, d.height)
	}
	// at are the rows of the page a line of the sheet shows, none for a white
	// line
	at := func(y int) [2]int {
		if turnY {
			y = d.height - 1 - y
		}
		if y < top || y >= top+len(rows) {
			return [2]int{}
		}
		return rows[y-top]
	}
	line := func(row [2]int, into []byte) {
		blank := byte(0xff)
		if d.bits == 1 {
			blank = 0
		}
		for i := range into {
			into[i] = blank
		}
		if row[1] == 0 {
			return
		}
		on, last := false, [2]int{-1, -1}
		for i, c := range cols {
			if c != last {
				on, last = black(p, c, row), c
			}
			if !on {
				continue
			}
			x := left + i
			if turnX {
				x = d.width - 1 - x
			}
			switch d.bits {
			case 1:
				into[x>>3] |= 0x80 >> uint(x&7)
			case 8:
				into[x] = 0
			default:
				into[3*x], into[3*x+1], into[3*x+2] = 0, 0, 0
			}
		}
	}
	size := max(1, d.bits/8)
	cur, next := make([]byte, d.stride()), make([]byte, d.stride())
	row := at(0)
	line(row, cur)
	for y := 0; y < d.height; {
		n := 1
		for ; y+n < d.height; n++ {
			r := at(y + n)
			if r == row {
				continue // the same rows of the page: the same line
			}
			row = r
			if line(row, next); !bytes.Equal(cur, next) {
				break
			}
		}
		for left := n; left > 0; left -= 256 {
			if err := out.WriteByte(byte(min(left, 256) - 1)); err != nil {
				return err
			}
			pack(out, cur, size)
		}
		y += n
		cur, next = next, cur
	}
	return nil
}

func black(p *document.Page, c, r [2]int) bool {
	for y := r[0]; y < r[1]; y++ {
		for x := c[0]; x < c[1]; x++ {
			if p.Black(x, y) {
				return true
			}
		}
	}
	return false
}

// pack writes one line in runs of size bytes; an error shows at the next line.
func pack(out *bufio.Writer, line []byte, size int) {
	n := len(line) / size
	if size == 1 {
		packBytes(out, line)
		return
	}
	at := func(i int) []byte { return line[i*size : (i+1)*size] }
	for i := 0; i < n; {
		run := 1
		for i+run < n && run < 128 && bytes.Equal(at(i), at(i+run)) {
			run++
		}
		if run > 1 || i == n-1 {
			_ = out.WriteByte(byte(run - 1))
			_, _ = out.Write(at(i))
			i += run
			continue
		}
		lit := 1
		for i+lit < n && lit < 128 && (i+lit == n-1 || !bytes.Equal(at(i+lit), at(i+lit+1))) {
			lit++
		}
		if lit == 1 {
			_ = out.WriteByte(0)
		} else {
			_ = out.WriteByte(byte(257 - lit))
		}
		_, _ = out.Write(line[i*size : (i+lit)*size])
		i += lit
	}
}

// packBytes is pack for dots of one byte.
func packBytes(out *bufio.Writer, line []byte) {
	for i := 0; i < len(line); {
		rest := line[i:min(len(line), i+128)]
		run := 1
		for run < len(rest) && rest[run] == rest[0] {
			run++
		}
		if run > 1 || i == len(line)-1 {
			_, _ = out.Write([]byte{byte(run - 1), rest[0]})
			i += run
			continue
		}
		lit := 1
		for lit < len(rest) && (i+lit == len(line)-1 || rest[lit] != line[i+lit+1]) {
			lit++
		}
		if lit == 1 {
			_ = out.WriteByte(0)
		} else {
			_ = out.WriteByte(byte(257 - lit))
		}
		_, _ = out.Write(rest[:lit])
		i += lit
	}
}

// resolution is the one to draw in: 600 dots an inch, sharp enough for the 204
// by 196 of a fax, else 300, else the finest.
func resolution(list []ipp.Resolution) ipp.Resolution {
	best := ipp.Resolution{X: 300, Y: 300, Units: 3}
	if len(list) > 0 {
		best = slices.MaxFunc(list, func(a, b ipp.Resolution) int { return int(a.X) - int(b.X) })
	}
	for _, want := range []int32{600, 300} {
		for _, r := range list {
			if r.X == want && r.Y == want {
				return r
			}
		}
	}
	return best
}

func (s sheet) pwg(w io.Writer, sheets []part, info ipp.Info, twoSided bool) error {
	r := resolution(info.PWG)
	d := drawing{xdpi: int(r.X), ydpi: int(r.Y), bits: 8}
	space, colours := spaceGray, 1
	switch {
	case slices.Contains(info.PWGTypes, "black_1"):
		d.bits, space = 1, spaceBlack
	case !slices.Contains(info.PWGTypes, "sgray_8") && slices.Contains(info.PWGTypes, "srgb_8"):
		d.bits, space, colours = 24, spaceRGB, 3
	}
	d.width, d.height = int(math.Round(s.media.Width*float64(d.xdpi))), int(math.Round(s.media.Height*float64(d.ydpi)))
	out, r2 := bufio.NewWriterSize(w, 64<<10), s.reader()
	_, _ = out.WriteString("RaS2")
	for i, one := range sheets {
		p, err := r2.part(one)
		if err != nil {
			return err
		}
		turnX, turnY := false, false
		if twoSided && i%2 == 1 {
			turnX, turnY = info.SheetBack == "rotated", info.SheetBack == "rotated" || info.SheetBack == "flipped"
		}
		h := make([]byte, 1796)
		put := func(at, v int) { binary.BigEndian.PutUint32(h[at:], uint32(int32(v))) }
		copy(h, "PwgRaster")
		put(272, map[bool]int{true: 1}[twoSided])
		put(276, d.xdpi)
		put(280, d.ydpi)
		put(352, int(math.Round(s.media.Width*72)))
		put(356, int(math.Round(s.media.Height*72)))
		put(372, d.width)
		put(376, d.height)
		put(384, d.bits/colours)
		put(388, d.bits)
		put(392, d.stride())
		put(400, space)
		put(420, colours)
		put(452, len(sheets))
		put(456, map[bool]int{false: 1, true: -1}[turnX])
		put(460, map[bool]int{false: 1, true: -1}[turnY])
		copy(h[1732:1795], s.media.Name)
		_, _ = out.Write(h)
		if err := s.draw(out, d, p, one, turnX, turnY); err != nil {
			return err
		}
	}
	return out.Flush()
}

func (s sheet) urf(w io.Writer, sheets []part, info ipp.Info, twoSided bool) error {
	var list []ipp.Resolution
	back := ""
	for _, a := range info.URF {
		if rs, ok := strings.CutPrefix(a, "RS"); ok {
			for _, v := range strings.Split(rs, "-") {
				if n, err := strconv.Atoi(v); err == nil && n >= 150 && n <= 1200 {
					list = append(list, ipp.Resolution{X: int32(n), Y: int32(n), Units: 3})
				}
			}
		}
		if strings.HasPrefix(a, "DM") {
			back = a
		}
	}
	d := drawing{xdpi: int(resolution(list).X), bits: 8}
	d.ydpi = d.xdpi
	d.width, d.height = int(math.Round(s.media.Width*float64(d.xdpi))), int(math.Round(s.media.Height*float64(d.ydpi)))
	out, r := bufio.NewWriterSize(w, 64<<10), s.reader()
	_, _ = out.WriteString("UNIRAST\x00")
	_, _ = out.Write(binary.BigEndian.AppendUint32(nil, uint32(len(sheets))))
	for i, one := range sheets {
		p, err := r.part(one)
		if err != nil {
			return err
		}
		turnX, turnY := false, false
		if twoSided && i%2 == 1 {
			turnX, turnY = back == "DM3", back == "DM3" || back == "DM2"
		}
		h := make([]byte, 32)
		h[0], h[1], h[2], h[3] = byte(d.bits), 0, 1, 4
		if twoSided {
			h[2] = 3
		}
		binary.BigEndian.PutUint32(h[12:], uint32(d.width))
		binary.BigEndian.PutUint32(h[16:], uint32(d.height))
		binary.BigEndian.PutUint32(h[20:], uint32(d.xdpi))
		_, _ = out.Write(h)
		if err := s.draw(out, d, p, one, turnX, turnY); err != nil {
			return err
		}
	}
	return out.Flush()
}
