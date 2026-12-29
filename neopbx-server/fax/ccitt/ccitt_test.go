package ccitt

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
)

// gopher reads the reference image of the test vectors as packed rows.
func gopher(t *testing.T) ([]byte, int, int) {
	t.Helper()
	f, err := os.Open("testdata/bw-gopher.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	stride := (w + 7) / 8
	rows := make([]byte, stride*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if g := img.(*image.Gray).GrayAt(b.Min.X+x, b.Min.Y+y).Y; g < 0x80 {
				rows[y*stride+x/8] |= 0x80 >> uint(x%8)
			}
		}
	}
	return rows, w, h
}

func TestDecodesAnotherEncodersMHAndMMR(t *testing.T) {
	want, w, h := gopher(t)
	for _, tc := range []struct {
		file   string
		coding Coding
	}{
		{"testdata/bw-gopher.ccitt_group3", MH},
		{"testdata/bw-gopher.ccitt_group4", MMR},
	} {
		data, err := os.ReadFile(tc.file)
		if err != nil {
			t.Fatal(err)
		}
		img, err := Decode(data, Options{Coding: tc.coding, Width: w, Rows: h})
		if err != nil {
			t.Fatalf("%s: %v", tc.file, err)
		}
		if !bytes.Equal(img.Bits, want) {
			t.Errorf("%s: the decoded image differs from the PNG", tc.file)
		}
		if img.BadRows != 0 {
			t.Errorf("%s: %d bad rows", tc.file, img.BadRows)
		}
	}
}

// randomPage makes a page of runs of random length, with full black and
// full white rows among them.
func randomPage(r *rand.Rand, w, h int) []byte {
	stride := (w + 7) / 8
	rows := make([]byte, stride*h)
	for y := 0; y < h; y++ {
		switch y % 13 {
		case 0:
			continue // white
		case 1:
			for x := 0; x < w; x++ {
				rows[y*stride+x/8] |= 0x80 >> uint(x%8)
			}
			continue
		}
		black := r.IntN(2) == 0
		for x := 0; x < w; {
			n := 1 + r.IntN(40)
			if r.IntN(20) == 0 {
				n = 1 + r.IntN(3000)
			}
			for i := 0; i < n && x < w; i, x = i+1, x+1 {
				if black {
					rows[y*stride+x/8] |= 0x80 >> uint(x%8)
				}
			}
			black = !black
		}
	}
	return rows
}

func TestMHRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, w := range []int{1, 7, 64, 1728, 2048, 3000, 4864} {
		page := randomPage(r, w, 40)
		data, err := EncodeMH(page, w, 40)
		if err != nil {
			t.Fatal(err)
		}
		img, err := Decode(data, Options{Coding: MH, Width: w, Rows: 40})
		if err != nil {
			t.Fatalf("width %d: %v", w, err)
		}
		if !bytes.Equal(img.Bits, page) || img.BadRows != 0 || img.Truncated {
			t.Fatalf("width %d: the page did not come back (bad rows %d)", w, img.BadRows)
		}
	}
}

// encode2D codes rows two-dimensionally, as T.4 and T.6 describe; the
// tests use it to make MR and MMR data.
func encode2D(w *bitWriter, ref, cur []int, width int) {
	refp := append(append([]int{}, ref...), width, width)
	curp := append(append([]int{}, cur...), width, width)
	a0, black := -1, false
	next := func(list []int, after int, toBlack bool) int {
		for i, p := range list {
			if p > after && (i%2 == 0) == toBlack {
				return i
			}
		}
		return len(list) - 1
	}
	for a0 < width {
		i1 := next(curp, a0, !black)
		a1 := curp[i1]
		a2 := curp[min(i1+1, len(curp)-1)]
		j := next(refp, a0, !black)
		b1 := refp[j]
		b2 := refp[min(j+1, len(refp)-1)]
		switch {
		case b2 < a1:
			w.write(codeFor(modeCodes, modePass))
			a0 = b2
		case a1-b1 >= -3 && a1-b1 <= 3:
			m := map[int]int{0: modeV0, 1: modeVR1, 2: modeVR2, 3: modeVR3, -1: modeVL1, -2: modeVL2, -3: modeVL3}[a1-b1]
			w.write(codeFor(modeCodes, m))
			a0 = a1
			black = !black
		default:
			w.write(codeFor(modeCodes, modeHorizontal))
			start := max(a0, 0)
			w.run(a1-start, black)
			w.run(a2-a1, !black)
			a0 = a2
		}
	}
}

func changesOf(row []byte, width int) []int {
	var out []int
	black := false
	for x := 0; x < width; x++ {
		if pixel(row, x) != black {
			out = append(out, x)
			black = !black
		}
	}
	return out
}

func TestMRAndMMRRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	const w, h = 1728, 120
	page := randomPage(r, w, h)
	stride := (w + 7) / 8
	for _, coding := range []Coding{MR, MMR} {
		bw := &bitWriter{}
		var ref []int
		for y := 0; y < h; y++ {
			cur := changesOf(page[y*stride:(y+1)*stride], w)
			if coding == MR {
				bw.write("000000000001")
				if y%4 == 0 {
					bw.write("1")
					x, black := 0, false
					for _, c := range append(cur, w) {
						if c < x {
							continue
						}
						bw.run(c-x, black)
						x, black = c, !black
						if x >= w {
							break
						}
					}
					ref = cur
					continue
				}
				bw.write("0")
			}
			encode2D(bw, ref, cur, w)
			ref = cur
		}
		img, err := Decode(bw.bytes(), Options{Coding: coding, Width: w, Rows: h})
		if err != nil {
			t.Fatalf("coding %d: %v", coding, err)
		}
		if !bytes.Equal(img.Bits, page) || img.BadRows != 0 {
			t.Fatalf("coding %d: the page did not come back (bad rows %d)", coding, img.BadRows)
		}
	}
}

func TestBadMHRowsRepeatTheRowAbove(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	const w, h = 200, 30
	page := randomPage(r, w, h)
	data, err := EncodeMH(page, w, h)
	if err != nil {
		t.Fatal(err)
	}
	// Overwrite a stretch in the middle with ones: no code is all ones,
	// so the rows there fail and the decoder finds the next EOL.
	mid := len(data) / 2
	for i := mid; i < mid+3; i++ {
		data[i] = 0xff
	}
	img, err := Decode(data, Options{Coding: MH, Width: w, Rows: h})
	if err != nil {
		t.Fatal(err)
	}
	if img.BadRows == 0 {
		t.Fatal("no row counted as bad")
	}
	if bytes.Equal(img.Bits, page) {
		t.Fatal("the damaged page decoded as the original")
	}
}

func TestTruncatedDataGivesWhiteRows(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	const w, h = 300, 50
	page := randomPage(r, w, h)
	data, _ := EncodeMH(page, w, h)
	img, err := Decode(data[:len(data)/3], Options{Coding: MH, Width: w, Rows: h})
	if err != nil {
		t.Fatal(err)
	}
	if !img.Truncated {
		t.Fatal("not marked truncated")
	}
	stride := (w + 7) / 8
	last := img.Bits[(h-1)*stride:]
	for _, b := range last {
		if b != 0 {
			t.Fatal("the last row is not white")
		}
	}
}

func TestRefusesSizesOutOfRange(t *testing.T) {
	for _, o := range []Options{{Width: 0, Rows: 1}, {Width: MaxWidth + 1, Rows: 1}, {Width: 10, Rows: MaxRows + 1}, {Width: 10, Rows: 0}} {
		if _, err := Decode([]byte{0}, o); !errors.Is(err, ErrBroken) {
			t.Errorf("%+v: %v", o, err)
		}
	}
	if _, err := Decode(nil, Options{Width: 10, Rows: 10}); !errors.Is(err, ErrBroken) {
		t.Errorf("empty data: %v", err)
	}
}

func TestRandomBytesNeverPanicOrOverrun(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	for i := 0; i < 2000; i++ {
		data := make([]byte, r.IntN(400))
		for j := range data {
			data[j] = byte(r.IntN(256))
		}
		for _, c := range []Coding{MH, MR, MMR, RLE} {
			img, err := Decode(data, Options{Coding: c, Width: 1 + r.IntN(2000), Rows: 1 + r.IntN(100)})
			if err == nil && len(img.Bits) != img.Stride*img.Height {
				t.Fatal("image size does not match")
			}
		}
	}
}

func FuzzDecode(f *testing.F) {
	data, _ := os.ReadFile("testdata/bw-gopher.ccitt_group4")
	f.Add(data, uint8(MMR), uint16(153), uint16(55))
	data, _ = os.ReadFile("testdata/bw-gopher.ccitt_group3")
	f.Add(data, uint8(MH), uint16(153), uint16(55))
	f.Fuzz(func(t *testing.T, data []byte, coding uint8, w, h uint16) {
		img, err := Decode(data, Options{Coding: Coding(coding % 4), Width: int(w%3000) + 1, Rows: int(h%300) + 1})
		if err == nil && len(img.Bits) != img.Stride*img.Height {
			t.Fatal("image size does not match")
		}
	})
}

// A row has as many runs as its width allows; one with more is a bad row.
func TestARowHasNoMoreRunsThanItsWidthAllows(t *testing.T) {
	var bits strings.Builder
	for range 100 {
		bits.WriteString("00110101" + "0000110111") // no white, no black
	}
	bits.WriteString("10011") // eight white
	for bits.Len()%8 != 0 {
		bits.WriteByte('0')
	}
	var data []byte
	for s := bits.String(); s != ""; s = s[8:] {
		v, err := strconv.ParseUint(s[:8], 2, 8)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, byte(v))
	}
	img, err := Decode(data, Options{Coding: MH, Width: 8, Rows: 1})
	if err != nil || img.BadRows != 1 {
		t.Fatalf("%+v, %v", img, err)
	}
}

func TestMRDataThatEndsAfterItsFirstEOLIsTruncated(t *testing.T) {
	img, err := Decode([]byte{0x00, 0x01}, Options{Coding: MR, Width: 200, Rows: 10})
	if err != nil || !img.Truncated {
		t.Fatalf("%+v, %v", img, err)
	}
}
