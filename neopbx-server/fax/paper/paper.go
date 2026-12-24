// Package paper lays fax pages out on the paper of a printer and writes them in
// a format it takes: PDF, PWG raster or Apple raster. A fax is black and white,
// so every dot stays black or white; the page is made smaller where the paper
// or its edges need it, and never cut.
package paper

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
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

// Lay makes a print job of pages for a printer. The job has no name yet.
func Lay(pages []*document.Page, info ipp.Info, o Options) (ipp.Job, error) {
	if len(pages) == 0 {
		return ipp.Job{}, document.ErrCorrupt
	}
	format := o.Format
	if format == "" {
		format = info.Format()
	}
	tallest := 0.0
	for _, p := range pages {
		tallest = max(tallest, float64(p.Height)/p.YRes)
	}
	media := info.Paper(tallest)
	job := ipp.Job{Format: format, Media: media.Name, TwoSided: o.TwoSided && info.TwoSided, Copies: max(1, o.Copies)}
	if job.Copies > info.Copies {
		// A printer that makes no copies gets the pages as often
		once := pages
		if job.TwoSided && len(once)%2 == 1 {
			// The next copy starts on a new sheet
			once = append(slices.Clone(once), document.NewPage(8, 8, 1, 1))
		}
		pages = slices.Repeat(once, job.Copies)
		job.Copies = 1
	}
	s := sheet{media: media, marginX: max(edge, info.MarginX), marginY: max(edge, info.MarginY)}
	var err error
	switch format {
	case ipp.FormatPDF:
		job.Data, err = s.pdf(pages)
	case ipp.FormatPWG:
		job.Data, err = s.pwg(pages, info, job.TwoSided)
	case ipp.FormatURF:
		job.Data, err = s.urf(pages, info, job.TwoSided)
	default:
		err = ErrFormat
	}
	return job, err
}

type sheet struct {
	media            ipp.Media
	marginX, marginY float64
}

// box is where a page goes on the sheet, in inches from its top left corner.
type box struct{ x, y, w, h float64 }

func (s sheet) place(p *document.Page) box {
	w, h := float64(p.Width)/p.XRes, float64(p.Height)/p.YRes
	scale := min(1, (s.media.Width-2*s.marginX)/w, (s.media.Height-2*s.marginY)/h)
	w, h = w*scale, h*scale
	return box{(s.media.Width - w) / 2, (s.media.Height - h) / 2, w, h}
}

func (s sheet) pdf(pages []*document.Page) ([]byte, error) {
	var out bytes.Buffer
	var offsets []int
	object := func(format string, args ...any) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n", len(offsets))
		fmt.Fprintf(&out, format, args...)
		out.WriteString("\nendobj\n")
	}
	pt := func(inches float64) string { return strconv.FormatFloat(inches*72, 'f', 2, 64) }
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	object("<< /Type /Catalog /Pages 2 0 R /ViewerPreferences << /PrintScaling /None >> >>")
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 3+3*i)
	}
	object("<< /Type /Pages /Count %d /Kids [ %s ] >>", len(pages), strings.Join(kids, " "))
	for i, p := range pages {
		b := s.place(p)
		content := fmt.Sprintf("q %s 0 0 %s %s %s cm /Im0 Do Q", pt(b.w), pt(b.h), pt(b.x), pt(s.media.Height-b.y-b.h))
		n := 3 + 3*i
		object("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>",
			pt(s.media.Width), pt(s.media.Height), n+2, n+1)
		object("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
		var img bytes.Buffer
		zw := zlib.NewWriter(&img)
		if _, err := zw.Write(p.Bits); err != nil {
			return nil, err
		}
		if err := zw.Close(); err != nil {
			return nil, err
		}
		object("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 1 /Decode [1 0] /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream",
			p.Width, p.Height, img.Len(), img.Bytes())
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return out.Bytes(), nil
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
func (s sheet) draw(out *bytes.Buffer, d drawing, p *document.Page, turnX, turnY bool) {
	b := s.place(p)
	left, cols := spans(b.x, b.w, d.xdpi, p.Width, d.width)
	top, rows := spans(b.y, b.h, d.ydpi, p.Height, d.height)
	line := func(y int, into []byte) {
		blank := byte(0xff)
		if d.bits == 1 {
			blank = 0
		}
		for i := range into {
			into[i] = blank
		}
		if turnY {
			y = d.height - 1 - y
		}
		if y < top || y >= top+len(rows) {
			return
		}
		row := rows[y-top]
		for i, c := range cols {
			if !black(p, c, row) {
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
	line(0, cur)
	for y := 0; y < d.height; {
		n := 1
		for ; y+n < d.height; n++ {
			if line(y+n, next); !bytes.Equal(cur, next) {
				break
			}
		}
		for left := n; left > 0; left -= 256 {
			out.WriteByte(byte(min(left, 256) - 1))
			pack(out, cur, size)
		}
		y += n
		cur, next = next, cur
	}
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

// pack writes one line in runs of size bytes.
func pack(out *bytes.Buffer, line []byte, size int) {
	n := len(line) / size
	at := func(i int) []byte { return line[i*size : (i+1)*size] }
	for i := 0; i < n; {
		run := 1
		for i+run < n && run < 128 && bytes.Equal(at(i), at(i+run)) {
			run++
		}
		if run > 1 || i == n-1 {
			out.WriteByte(byte(run - 1))
			out.Write(at(i))
			i += run
			continue
		}
		lit := 1
		for i+lit < n && lit < 128 && (i+lit == n-1 || !bytes.Equal(at(i+lit), at(i+lit+1))) {
			lit++
		}
		if lit == 1 {
			out.WriteByte(0)
		} else {
			out.WriteByte(byte(257 - lit))
		}
		out.Write(line[i*size : (i+lit)*size])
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

func (s sheet) pwg(pages []*document.Page, info ipp.Info, twoSided bool) ([]byte, error) {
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
	var out bytes.Buffer
	out.WriteString("RaS2")
	for i, p := range pages {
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
		put(452, len(pages))
		put(456, map[bool]int{false: 1, true: -1}[turnX])
		put(460, map[bool]int{false: 1, true: -1}[turnY])
		copy(h[1732:1795], s.media.Name)
		out.Write(h)
		s.draw(&out, d, p, turnX, turnY)
	}
	return out.Bytes(), nil
}

func (s sheet) urf(pages []*document.Page, info ipp.Info, twoSided bool) ([]byte, error) {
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
	var out bytes.Buffer
	out.WriteString("UNIRAST\x00")
	out.Write(binary.BigEndian.AppendUint32(nil, uint32(len(pages))))
	for i, p := range pages {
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
		out.Write(h)
		s.draw(&out, d, p, turnX, turnY)
	}
	return out.Bytes(), nil
}
