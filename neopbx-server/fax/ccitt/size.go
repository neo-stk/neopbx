package ccitt

// Bits says how many bits a page takes on the line in the codings fax
// machines agree on, without writing them: MMR (T.6) with error
// correction, MH (T.4 one-dimensional) at worst without. How long a page
// takes follows from them and the speed (docs/fax.md, Progress).
type Bits struct {
	MH, MMR int
}

// PageBits counts the bits of a page. rows is as EncodeMH takes it; rows
// that are missing count as nothing.
func PageBits(rows []byte, width, height int) Bits {
	stride := (width + 7) / 8
	var b Bits
	if width < 1 || width > MaxWidth || height < 1 {
		return b
	}
	var ref, cur []int
	for y := 0; y < height && (y+1)*stride <= len(rows); y++ {
		cur = appendChanges(cur[:0], rows[y*stride:(y+1)*stride], width)
		// EOL before every row
		b.MH += 12 + rowBits(cur, width)
		b.MMR += rowBits2D(ref, cur, width)
		ref, cur = cur, ref
	}
	return b
}

// appendChanges appends the positions where a row's colour changes, from
// white.
func appendChanges(out []int, row []byte, width int) []int {
	black := false
	for x := 0; x < width; {
		// Whole bytes of one colour, the most of a page, in one step
		if x&7 == 0 && x+8 <= width && (row[x>>3] == 0 && !black || row[x>>3] == 0xff && black) {
			x += 8
			continue
		}
		if pixel(row, x) != black {
			out = append(out, x)
			black = !black
		}
		x++
	}
	return out
}

func rowBits(changes []int, width int) int {
	n, x, black := 0, 0, false
	for _, c := range changes {
		n += runBits(c-x, black)
		x, black = c, !black
	}
	return n + runBits(width-x, black)
}

// rowBits2D counts a row coded against the row above it, with the choice
// of modes T.6 prescribes.
func rowBits2D(ref, cur []int, width int) int {
	at := func(list []int, i int) int {
		if i < len(list) {
			return list[i]
		}
		return width
	}
	// i is the first change of the row that is not coded yet (its colour
	// is black for an even one), j where the search in ref stands.
	n, a0, i, j := 0, -1, 0, 0
	for a0 < width {
		a1, a2 := at(cur, i), at(cur, i+1)
		// b1: the first change above, right of a0, to the colour of a1
		for j > 0 && at(ref, j-1) > a0 {
			j--
		}
		for j < len(ref) && (ref[j] <= a0 || j%2 != i%2) {
			j++
		}
		b1, b2 := at(ref, j), at(ref, j+1)
		switch d := a1 - b1; {
		case b2 < a1:
			n += modeBits[modePass]
			a0 = b2
		case d >= -3 && d <= 3:
			n += verticalBits[d+3]
			a0 = a1
			i++
		default:
			black := i%2 == 1
			n += modeBits[modeHorizontal] + runBits(a1-max(a0, 0), black) + runBits(a2-a1, !black)
			a0 = a2
			i += 2
		}
	}
	return n
}

// runBits is the length of the codes bitWriter.run writes.
func runBits(n int, black bool) int {
	bits, list := 0, 0
	if black {
		list = 1
	}
	for n > 2560 {
		bits += makeupBits[len(makeupBits)-1]
		n -= 2560
	}
	if n >= 64 {
		if m := n / 64; m >= 28 {
			bits += makeupBits[m-28]
		} else {
			bits += runCodeBits[list][63+m]
		}
		n %= 64
	}
	return bits + runCodeBits[list][n]
}

// The lengths of the codes: runs of white and black (0 to 63, then 64 to
// 1728 in steps of 64), the longer make-up codes, the modes, and the
// vertical modes from three to the left to three to the right.
var (
	runCodeBits  = [2][]int{lengths(whiteCodes), lengths(blackCodes)}
	makeupBits   = lengths(extendedMakeup)
	modeBits     = lengths(modeCodes)
	verticalBits = [7]int{modeBits[modeVL3], modeBits[modeVL2], modeBits[modeVL1], modeBits[modeV0],
		modeBits[modeVR1], modeBits[modeVR2], modeBits[modeVR3]}
)

func lengths(list []code) []int {
	out := make([]int, len(list))
	for i, c := range list {
		out[i] = len(c.bits)
	}
	return out
}
