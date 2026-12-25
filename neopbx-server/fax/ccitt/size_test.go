package ccitt

import (
	"math/rand/v2"
	"testing"
)

// PageBits counts exactly the bits the encoders write.
func TestPageBitsAreTheBitsOfTheCodedPage(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for _, w := range []int{1, 7, 64, 1728, 2432, 3648} {
		const h = 60
		page := randomPage(r, w, h)
		stride := (w + 7) / 8
		// A white and a black row among them
		for x := range stride {
			page[10*stride+x], page[11*stride+x] = 0, 0xff
		}
		mh, mmr := 0, 0
		var ref []int
		for y := range h {
			row := page[y*stride : (y+1)*stride]
			count := func(code func(*bitWriter)) int {
				bw := &bitWriter{}
				code(bw)
				return len(bw.out)*8 + int(bw.used)
			}
			cur := changesOf(row, w)
			mh += count(func(bw *bitWriter) {
				bw.write("000000000001")
				x, black := 0, false
				for _, c := range append(append([]int{}, cur...), w) {
					bw.run(c-x, black)
					x, black = c, !black
				}
			})
			mmr += count(func(bw *bitWriter) { encode2D(bw, ref, cur, w) })
			ref = cur
		}
		if got := PageBits(page, w, h); got != (Bits{MH: mh, MMR: mmr}) {
			t.Errorf("width %d: %+v, want MH %d and MMR %d", w, got, mh, mmr)
		}
	}
	if got := PageBits(nil, 1728, 100); got != (Bits{}) {
		t.Errorf("a page without rows: %+v", got)
	}
}
