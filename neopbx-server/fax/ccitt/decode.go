package ccitt

import (
	"errors"
	"fmt"
)

// Coding is how the rows of an image are coded.
type Coding int

// The codings.
const (
	// MH is T.4 one-dimensional coding (TIFF compression 3 without the
	// two-dimensional option). Rows may begin with EOL.
	MH Coding = iota
	// MR is T.4 two-dimensional coding (TIFF compression 3 with
	// two-dimensional coding): EOL and a tag bit begin every row.
	MR
	// MMR is T.6 coding (TIFF compression 4): no EOL, every row is coded
	// against the one above it.
	MMR
	// RLE is TIFF compression 2: MH without EOL, every row starts on a byte
	// boundary.
	RLE
)

// The limits of a page this package accepts.
const (
	MaxWidth = 10000
	MaxRows  = 30000
	// maxBadRows is how many rows of a T.4 page may fail to decode before
	// the page counts as broken. A bad row repeats the row above it, as a
	// fax machine does.
	maxBadRows = 64
)

// Options describe the coded data.
type Options struct {
	Coding Coding
	// Width is the width of a row in pixels.
	Width int
	// Rows is the number of rows to decode.
	Rows int
	// LSBFirst says the bits of each byte come lowest first (TIFF
	// FillOrder 2).
	LSBFirst bool
}

// Image is a decoded page: rows of Stride bytes, the leftmost pixel in the
// highest bit, 1 is black.
type Image struct {
	Width, Height int
	Stride        int
	Bits          []byte
	// BadRows counts the rows of a T.4 page that did not decode and repeat
	// the row above them.
	BadRows int
	// Truncated is set when the data ended before every row: the rows
	// after it are white.
	Truncated bool
}

// ErrBroken is returned for data that does not decode as a page.
var ErrBroken = errors.New("ccitt: the data is no fax image")

// Decode decodes a page. Data that ends early gives a page with white
// rows at the end and Truncated set; a T.4 page with up to 64 bad rows
// decodes with those rows repeated; anything else fails with ErrBroken.
func Decode(data []byte, o Options) (*Image, error) {
	if o.Width < 1 || o.Width > MaxWidth || o.Rows < 1 || o.Rows > MaxRows {
		return nil, fmt.Errorf("%w: %d by %d pixels is out of range", ErrBroken, o.Width, o.Rows)
	}
	img := &Image{Width: o.Width, Height: o.Rows, Stride: (o.Width + 7) / 8}
	img.Bits = make([]byte, img.Stride*o.Rows)
	d := &decoder{b: bitReader{data: data, n: len(data) * 8, lsb: o.LSBFirst}, width: o.Width}
	ref := []int{}
	for row := 0; row < o.Rows; row++ {
		if d.b.atEnd() {
			img.Truncated = row > 0
			if row == 0 {
				return nil, fmt.Errorf("%w: no data", ErrBroken)
			}
			return img, nil
		}
		var cur []int
		var err error
		switch o.Coding {
		case MMR:
			if d.b.peekEOL() {
				// EOFB: the page ends here.
				img.Truncated = true
				return img, nil
			}
			cur, err = d.row2D(ref)
			if err != nil {
				if row == 0 {
					return nil, fmt.Errorf("%w: %v", ErrBroken, err)
				}
				img.Truncated = true
				return img, nil
			}
		case RLE:
			d.b.align()
			cur, err = d.row1D()
			if err != nil {
				if row == 0 {
					return nil, fmt.Errorf("%w: %v", ErrBroken, err)
				}
				img.Truncated = true
				return img, nil
			}
		case MH, MR:
			if d.b.eol() && d.b.peekEOL() {
				// RTC: the page ends here.
				img.Truncated = true
				return img, nil
			}
			twoD := false
			if o.Coding == MR {
				tag, ok := d.b.bit()
				if !ok {
					img.Truncated = row > 0
					return img, nil
				}
				twoD = tag == 0
			}
			if twoD {
				cur, err = d.row2D(ref)
			} else {
				cur, err = d.row1D()
			}
			if err != nil {
				img.BadRows++
				if img.BadRows > maxBadRows {
					return nil, fmt.Errorf("%w: more than %d rows do not decode", ErrBroken, maxBadRows)
				}
				cur = ref
				d.b.skipToEOL()
			}
		default:
			return nil, fmt.Errorf("ccitt: unknown coding %d", o.Coding)
		}
		fill(img.Bits[row*img.Stride:(row+1)*img.Stride], cur, o.Width)
		ref = cur
	}
	return img, nil
}

// fill sets the black pixels of a row from its changing elements.
func fill(row []byte, changes []int, width int) {
	for i := 0; i < len(changes); i += 2 {
		start, end := changes[i], width
		if i+1 < len(changes) {
			end = changes[i+1]
		}
		if start < 0 {
			start = 0
		}
		if end > width {
			end = width
		}
		for x := start; x < end; x++ {
			row[x>>3] |= 0x80 >> uint(x&7)
		}
	}
}

type decoder struct {
	b     bitReader
	width int
}

var (
	errCode  = errors.New("no such code")
	errRange = errors.New("run outside the row")
	errLoop  = errors.New("row does not end")
	errMode  = errors.New("uncompressed mode is not supported")
)

// run reads one run length of a colour: make-up codes and a terminating
// code.
func (d *decoder) run(black bool) (int, error) {
	t := whiteTable
	if black {
		t = blackTable
	}
	total := 0
	for i := 0; i <= d.width/64+2; i++ {
		v, err := d.b.code(t)
		if err != nil {
			return 0, err
		}
		total += v
		if total > d.width {
			return 0, errRange
		}
		if v < 64 {
			return total, nil
		}
	}
	return 0, errLoop
}

// row1D decodes a row coded on its own (MH). It returns the row's
// changing elements: the positions where the colour changes, from white.
func (d *decoder) row1D() ([]int, error) {
	var changes []int
	pos, black := 0, false
	for pos < d.width {
		n, err := d.run(black)
		if err != nil {
			return nil, err
		}
		pos += n
		if pos > d.width {
			return nil, errRange
		}
		if len(changes) > 2*d.width+4 {
			return nil, errLoop
		}
		changes = append(changes, pos)
		black = !black
	}
	return changes, nil
}

// row2D decodes a row coded against the row above it (MR and MMR).
func (d *decoder) row2D(ref []int) ([]int, error) {
	w := d.width
	refp := make([]int, 0, len(ref)+2)
	refp = append(refp, ref...)
	refp = append(refp, w, w)
	var changes []int
	a0, black, i := -1, false, 0
	for steps := 0; a0 < w; steps++ {
		if steps > 2*w+4 {
			return nil, errLoop
		}
		mode, err := d.b.code(modeTable)
		if err != nil {
			return nil, err
		}
		// b1 is the first changing element of the row above, right of a0,
		// that changes to the colour opposite a0's; b2 the next one.
		for i < len(refp)-1 && refp[i] <= a0 {
			i++
		}
		// Changes to black sit at even positions of the list.
		if (i%2 == 0) == black {
			i++
		}
		if i > len(refp)-2 {
			i = len(refp) - 2
		}
		b1, b2 := refp[i], refp[i+1]
		switch mode {
		case modePass:
			a0 = b2
		case modeHorizontal:
			start := a0
			if start < 0 {
				start = 0
			}
			r1, err := d.run(black)
			if err != nil {
				return nil, err
			}
			r2, err := d.run(!black)
			if err != nil {
				return nil, err
			}
			a1, a2 := start+r1, start+r1+r2
			if a2 > w {
				return nil, errRange
			}
			changes = append(changes, a1, a2)
			a0 = a2
		case modeExtension:
			return nil, errMode
		default:
			delta := map[int]int{modeV0: 0, modeVR1: 1, modeVR2: 2, modeVR3: 3, modeVL1: -1, modeVL2: -2, modeVL3: -3}[mode]
			a1 := b1 + delta
			if a1 > w || a1 < 0 || a1 <= a0 {
				return nil, errRange
			}
			changes = append(changes, a1)
			a0 = a1
			black = !black
		}
		// A vertical mode to the left can put a0 before where the search
		// stands; step back so no changing element right of a0 is missed.
		for i > 0 && refp[i-1] > a0 {
			i--
		}
	}
	return changes, nil
}

// bitReader reads bits from a byte slice and never past its end.
type bitReader struct {
	data []byte
	pos  int
	n    int
	lsb  bool
}

func (b *bitReader) atEnd() bool { return b.pos >= b.n }

func (b *bitReader) at(p int) uint32 {
	by := b.data[p>>3]
	if b.lsb {
		return uint32(by>>uint(p&7)) & 1
	}
	return uint32(by>>uint(7-p&7)) & 1
}

func (b *bitReader) bit() (uint32, bool) {
	if b.pos >= b.n {
		return 0, false
	}
	v := b.at(b.pos)
	b.pos++
	return v, true
}

func (b *bitReader) align() { b.pos = (b.pos + 7) &^ 7 }

// code reads the next code of a table.
func (b *bitReader) code(t table) (int, error) {
	var v uint32
	for n := 1; n <= 13; n++ {
		bit, ok := b.bit()
		if !ok {
			return 0, errCode
		}
		v = v<<1 | bit
		if val, ok := t[key(n, v)]; ok {
			return val, nil
		}
	}
	return 0, errCode
}

// eolAt reports whether an EOL (at least eleven zeros and a one; more
// zeros are fill) starts at p, and where it ends.
func (b *bitReader) eolAt(p int) (int, bool) {
	zeros := 0
	for ; p < b.n; p++ {
		if b.at(p) == 1 {
			return p + 1, zeros >= 11
		}
		zeros++
	}
	return p, false
}

// eol consumes an EOL when one comes next.
func (b *bitReader) eol() bool {
	end, ok := b.eolAt(b.pos)
	if ok {
		b.pos = end
	}
	return ok
}

// peekEOL reports whether an EOL comes next, without consuming it.
func (b *bitReader) peekEOL() bool {
	_, ok := b.eolAt(b.pos)
	return ok
}

// skipToEOL moves to the next EOL after a row that did not decode, so the
// next row starts there.
func (b *bitReader) skipToEOL() {
	zeros := 0
	for p := b.pos; p < b.n; p++ {
		if b.at(p) == 0 {
			zeros++
			continue
		}
		if zeros >= 11 {
			b.pos = p - zeros
			return
		}
		zeros = 0
	}
	b.pos = b.n
}
