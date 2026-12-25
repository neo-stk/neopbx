package document

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/ccitt"
)

// Limits bound what a document may be.
type Limits struct {
	// MaxBytes is the largest file.
	MaxBytes int
	// MaxPages is the most pages.
	MaxPages int
	// MaxPagePixels is the most pixels of one page.
	MaxPagePixels int
}

// ReceiveLimits are the limits for a received fax TIFF: 200 pages of up to
// 4864 by 6000 pixels (A3 at the finest resolution with room), 64 MiB.
var ReceiveLimits = Limits{MaxBytes: 64 << 20, MaxPages: 200, MaxPagePixels: 4864 * 6000}

// TIFFInfo says what ReadTIFF found.
type TIFFInfo struct {
	Pages int
	// BadRows counts rows that did not decode and repeat the row above.
	BadRows int
	// Truncated counts pages whose data ended early.
	Truncated int
}

// The TIFF tags ReadTIFF reads.
const (
	tagNewSubfileType  = 254
	tagImageWidth      = 256
	tagImageLength     = 257
	tagBitsPerSample   = 258
	tagCompression     = 259
	tagPhotometric     = 262
	tagFillOrder       = 266
	tagStripOffsets    = 273
	tagOrientation     = 274
	tagSamplesPerPixel = 277
	tagRowsPerStrip    = 278
	tagStripByteCounts = 279
	tagXResolution     = 282
	tagYResolution     = 283
	tagT4Options       = 292
	tagT6Options       = 293
	tagResolutionUnit  = 296
	tagPageNumber      = 297
)

type tiffReader struct {
	data  []byte
	order binary.ByteOrder
	// left is how much of the file no strip has named yet. Strips never
	// share data, so all of them together are no larger than the file.
	left uint64
}

type ifdEntry struct {
	typ   uint16
	count uint32
	value []byte // the value's bytes, inside data
}

// ReadTIFF reads a bilevel TIFF (a received fax) page by page and hands
// each page to each, which may keep it. It reads uncompressed, RLE, T.4
// one- and two-dimensional and T.6 data, never outside the file, and
// refuses anything over the limits, and with ErrCorrupt strips that add up
// to more than the file. A page with damaged rows still reads; TIFFInfo
// counts them.
func ReadTIFF(data []byte, lim Limits, each func(*Page) error) (TIFFInfo, error) {
	var info TIFFInfo
	if lim.MaxBytes > 0 && len(data) > lim.MaxBytes {
		return info, tooLarge("%d bytes", len(data))
	}
	if len(data) < 8 {
		return info, fmt.Errorf("%w: too short", ErrNotFax)
	}
	r := &tiffReader{data: data, left: uint64(len(data))}
	switch string(data[:4]) {
	case "II*\x00":
		r.order = binary.LittleEndian
	case "MM\x00*":
		r.order = binary.BigEndian
	default:
		return info, fmt.Errorf("%w: no TIFF header", ErrNotFax)
	}
	offset := r.order.Uint32(data[4:8])
	seen := map[uint32]bool{}
	for offset != 0 {
		if seen[offset] {
			return info, fmt.Errorf("%w: the pages form a loop", ErrNotFax)
		}
		seen[offset] = true
		if lim.MaxPages > 0 && info.Pages >= lim.MaxPages {
			return info, tooLarge("more than %d pages", lim.MaxPages)
		}
		entries, next, err := r.ifd(offset)
		if err != nil {
			return info, err
		}
		page, bad, truncated, err := r.page(entries, lim)
		if err != nil {
			return info, fmt.Errorf("page %d: %w", info.Pages+1, err)
		}
		info.Pages++
		info.BadRows += bad
		if page.Truncated = truncated; truncated {
			info.Truncated++
		}
		if err := each(page); err != nil {
			return info, err
		}
		offset = next
	}
	if info.Pages == 0 {
		return info, fmt.Errorf("%w: no pages", ErrNotFax)
	}
	return info, nil
}

// span returns data[off:off+n] or false when it lies outside the file.
func (r *tiffReader) span(off, n uint64) ([]byte, bool) {
	if off > uint64(len(r.data)) || n > uint64(len(r.data))-off {
		return nil, false
	}
	return r.data[off : off+n], true
}

func (r *tiffReader) ifd(offset uint32) (map[uint16]ifdEntry, uint32, error) {
	head, ok := r.span(uint64(offset), 2)
	if !ok {
		return nil, 0, fmt.Errorf("%w: a page lies outside the file", ErrNotFax)
	}
	n := uint64(r.order.Uint16(head))
	if n == 0 || n > 500 {
		return nil, 0, fmt.Errorf("%w: %d tags", ErrNotFax, n)
	}
	body, ok := r.span(uint64(offset)+2, n*12+4)
	if !ok {
		return nil, 0, fmt.Errorf("%w: the tags lie outside the file", ErrNotFax)
	}
	sizes := map[uint16]uint64{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8}
	out := map[uint16]ifdEntry{}
	for i := uint64(0); i < n; i++ {
		e := body[i*12 : i*12+12]
		tag, typ, count := r.order.Uint16(e[0:2]), r.order.Uint16(e[2:4]), r.order.Uint32(e[4:8])
		size, known := sizes[typ]
		if !known {
			continue
		}
		total := size * uint64(count)
		var value []byte
		if total <= 4 {
			value = e[8 : 8+total]
		} else {
			value, ok = r.span(uint64(r.order.Uint32(e[8:12])), total)
			if !ok {
				return nil, 0, fmt.Errorf("%w: tag %d lies outside the file", ErrNotFax, tag)
			}
		}
		out[tag] = ifdEntry{typ: typ, count: count, value: value}
	}
	return out, r.order.Uint32(body[n*12:]), nil
}

// ints reads an entry of bytes, shorts or longs.
func (r *tiffReader) ints(e ifdEntry) []uint64 {
	var out []uint64
	switch e.typ {
	case 1, 7:
		for _, b := range e.value {
			out = append(out, uint64(b))
		}
	case 3:
		for i := 0; i+2 <= len(e.value); i += 2 {
			out = append(out, uint64(r.order.Uint16(e.value[i:])))
		}
	case 4:
		for i := 0; i+4 <= len(e.value); i += 4 {
			out = append(out, uint64(r.order.Uint32(e.value[i:])))
		}
	}
	return out
}

func (r *tiffReader) one(entries map[uint16]ifdEntry, tag uint16, def uint64) uint64 {
	e, ok := entries[tag]
	if !ok {
		return def
	}
	e.value = e.value[:min(len(e.value), 4)]
	v := r.ints(e)
	if len(v) == 0 {
		return def
	}
	return v[0]
}

func (r *tiffReader) rational(entries map[uint16]ifdEntry, tag uint16) float64 {
	e, ok := entries[tag]
	if !ok || e.typ != 5 || len(e.value) < 8 {
		return 0
	}
	num, den := r.order.Uint32(e.value[0:4]), r.order.Uint32(e.value[4:8])
	if den == 0 {
		return 0
	}
	return float64(num) / float64(den)
}

func (r *tiffReader) page(entries map[uint16]ifdEntry, lim Limits) (*Page, int, bool, error) {
	width := r.one(entries, tagImageWidth, 0)
	height := r.one(entries, tagImageLength, 0)
	if width == 0 || height == 0 || width > ccitt.MaxWidth || height > ccitt.MaxRows {
		return nil, 0, false, fmt.Errorf("%w: %d by %d pixels", ErrNotFax, width, height)
	}
	if lim.MaxPagePixels > 0 && width*height > uint64(lim.MaxPagePixels) {
		return nil, 0, false, tooLarge("%d by %d pixels", width, height)
	}
	if bps := r.one(entries, tagBitsPerSample, 1); bps != 1 {
		return nil, 0, false, fmt.Errorf("%w: %d bits per pixel", ErrNotFax, bps)
	}
	if spp := r.one(entries, tagSamplesPerPixel, 1); spp != 1 {
		return nil, 0, false, fmt.Errorf("%w: %d samples per pixel", ErrNotFax, spp)
	}
	var coding ccitt.Coding
	compression := r.one(entries, tagCompression, 1)
	switch compression {
	case 1:
		coding = -1
	case 2:
		coding = ccitt.RLE
	case 3:
		coding = ccitt.MH
		opts := r.one(entries, tagT4Options, 0)
		if opts&2 != 0 {
			return nil, 0, false, fmt.Errorf("%w: uncompressed T.4 mode", ErrNotFax)
		}
		if opts&1 != 0 {
			coding = ccitt.MR
		}
	case 4:
		coding = ccitt.MMR
		if r.one(entries, tagT6Options, 0)&2 != 0 {
			return nil, 0, false, fmt.Errorf("%w: uncompressed T.6 mode", ErrNotFax)
		}
	default:
		return nil, 0, false, fmt.Errorf("%w: compression %d", ErrNotFax, compression)
	}
	offsets := r.ints(entries[tagStripOffsets])
	counts := r.ints(entries[tagStripByteCounts])
	if len(offsets) == 0 || len(offsets) != len(counts) || uint64(len(offsets)) > height {
		return nil, 0, false, fmt.Errorf("%w: the strips do not match", ErrNotFax)
	}
	rowsPerStrip := r.one(entries, tagRowsPerStrip, height)
	if rowsPerStrip == 0 || rowsPerStrip > height {
		rowsPerStrip = height
	}
	if (height+rowsPerStrip-1)/rowsPerStrip != uint64(len(offsets)) {
		return nil, 0, false, fmt.Errorf("%w: %d strips for %d rows", ErrNotFax, len(offsets), height)
	}
	xres := r.rational(entries, tagXResolution)
	yres := r.rational(entries, tagYResolution)
	if r.one(entries, tagResolutionUnit, 2) == 3 {
		xres, yres = xres*2.54, yres*2.54
	}
	if xres < 50 || xres > 1200 || math.IsNaN(xres) {
		xres = FaxXRes
	}
	if yres < 25 || yres > 1200 || math.IsNaN(yres) {
		yres = FineYRes
	}
	page := NewPage(int(width), int(height), xres, yres)
	lsb := r.one(entries, tagFillOrder, 1) == 2
	bad, truncated := 0, false
	for i := range offsets {
		strip, ok := r.span(offsets[i], counts[i])
		if !ok {
			return nil, 0, false, fmt.Errorf("%w: strip %d lies outside the file", ErrNotFax, i+1)
		}
		if counts[i] > r.left {
			return nil, 0, false, fmt.Errorf("%w: the strips name more data than the file has", ErrCorrupt)
		}
		r.left -= counts[i]
		first := uint64(i) * rowsPerStrip
		rows := min(rowsPerStrip, height-first)
		dst := page.Bits[first*uint64(page.Stride) : (first+rows)*uint64(page.Stride)]
		if coding < 0 {
			copy(dst, strip)
			if uint64(len(strip)) < uint64(len(dst)) {
				truncated = true
			}
			if lsb {
				for j := range dst {
					dst[j] = reverse(dst[j])
				}
			}
			continue
		}
		img, err := ccitt.Decode(strip, ccitt.Options{Coding: coding, Width: int(width), Rows: int(rows), LSBFirst: lsb})
		if err != nil {
			return nil, 0, false, fmt.Errorf("%w: strip %d: %v", ErrNotFax, i+1, err)
		}
		copy(dst, img.Bits)
		bad += img.BadRows
		truncated = truncated || img.Truncated
	}
	if r.one(entries, tagPhotometric, 0) == 1 {
		// Black is zero: turn the bits round, so 1 is black again.
		for i := range page.Bits {
			page.Bits[i] = ^page.Bits[i]
		}
		page.clearPadding()
	}
	return page, bad, truncated, nil
}

// clearPadding zeroes the bits right of the last pixel of each row.
func (p *Page) clearPadding() {
	if p.Width%8 == 0 {
		return
	}
	mask := byte(0xff << uint(8-p.Width%8))
	for y := 0; y < p.Height; y++ {
		p.Bits[y*p.Stride+p.Stride-1] &= mask
	}
}

func reverse(b byte) byte {
	b = b>>4 | b<<4
	b = (b&0xcc)>>2 | (b&0x33)<<2
	return (b&0xaa)>>1 | (b&0x55)<<1
}

// WriteTIFF writes pages as a TIFF for fax (TIFF Class F): one strip per
// page, T.4 one-dimensional coding with an EOL before every row, the
// resolution of each page. Every page must be FaxWidth wide.
func WriteTIFF(pages []*Page) ([]byte, error) {
	if len(pages) == 0 {
		return nil, fmt.Errorf("document: no pages")
	}
	var b bytes.Buffer
	le := binary.LittleEndian
	b.WriteString("II*\x00")
	ifdPointer := 4
	b.Write([]byte{0, 0, 0, 0})
	for i, p := range pages {
		if p.Width != FaxWidth {
			return nil, fmt.Errorf("document: page %d is %d pixels wide, not %d", i+1, p.Width, FaxWidth)
		}
		data, err := ccitt.EncodeMH(p.Bits, p.Width, p.Height)
		if err != nil {
			return nil, err
		}
		stripOffset := b.Len()
		b.Write(data)
		if b.Len()%2 == 1 {
			b.WriteByte(0)
		}
		ifd := b.Len()
		le.PutUint32(b.Bytes()[ifdPointer:], uint32(ifd))
		type entry struct {
			tag, typ uint16
			count    uint32
			value    uint32
		}
		const n = 17
		ratOffset := uint32(ifd + 2 + n*12 + 4)
		entries := []entry{
			{tagNewSubfileType, 4, 1, 2},
			{tagImageWidth, 4, 1, uint32(p.Width)},
			{tagImageLength, 4, 1, uint32(p.Height)},
			{tagBitsPerSample, 3, 1, 1},
			{tagCompression, 3, 1, 3},
			{tagPhotometric, 3, 1, 0},
			{tagFillOrder, 3, 1, 1},
			{tagStripOffsets, 4, 1, uint32(stripOffset)},
			{tagOrientation, 3, 1, 1},
			{tagSamplesPerPixel, 3, 1, 1},
			{tagRowsPerStrip, 4, 1, uint32(p.Height)},
			{tagStripByteCounts, 4, 1, uint32(len(data))},
			{tagXResolution, 5, 1, ratOffset},
			{tagYResolution, 5, 1, ratOffset + 8},
			{tagT4Options, 4, 1, 0},
			{tagResolutionUnit, 3, 1, 2},
			{tagPageNumber, 3, 2, uint32(i) | uint32(len(pages))<<16},
		}
		var buf [12]byte
		le.PutUint16(buf[:2], n)
		b.Write(buf[:2])
		for _, e := range entries {
			le.PutUint16(buf[0:], e.tag)
			le.PutUint16(buf[2:], e.typ)
			le.PutUint32(buf[4:], e.count)
			if e.typ == 3 && e.count == 1 {
				le.PutUint32(buf[8:], 0)
				le.PutUint16(buf[8:], uint16(e.value))
			} else {
				le.PutUint32(buf[8:], e.value)
			}
			b.Write(buf[:])
		}
		ifdPointer = b.Len()
		b.Write([]byte{0, 0, 0, 0})
		for _, res := range []float64{p.XRes, p.YRes} {
			le.PutUint32(buf[0:], uint32(math.Round(res)))
			le.PutUint32(buf[4:], 1)
			b.Write(buf[:8])
		}
	}
	return b.Bytes(), nil
}
