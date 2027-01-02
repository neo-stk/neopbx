package pdfdoc

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-text/typesetting/font"
	"github.com/neo-stk/neopbx/neopbx-server/pdfdoc/pdftest"
)

// TestEveryConsoleStringHasAFont: every character of every console
// language file is in one of the embedded fonts, so a label never shows
// as an empty box.
func TestEveryConsoleStringHasAFont(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "console", "static", "files", "lang", "*.json"))
	if err != nil || len(files) < 26 {
		t.Fatalf("%d language files: %v", len(files), err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var texts any
		if err := json.Unmarshal(raw, &texts); err != nil {
			t.Fatal(err)
		}
		var all strings.Builder
		var walk func(any)
		walk = func(v any) {
			switch v := v.(type) {
			case map[string]any:
				for _, x := range v {
					walk(x)
				}
			case []any:
				for _, x := range v {
					walk(x)
				}
			case string:
				all.WriteString(v)
			}
		}
		walk(texts)
		missing, err := Covers(all.String())
		if err != nil {
			t.Fatal(err)
		}
		// emoji and symbols the console draws with its icon font are no
		// labels of the PDF
		missing = slices.DeleteFunc(missing, func(r rune) bool { return r >= 0x2190 && r < 0x2c00 || r >= 0x1f000 || r == 0xfe0f })
		if len(missing) > 0 {
			t.Errorf("%s: no font has %q", filepath.Base(file), string(missing))
		}
	}
}

func TestSubsetKeepsTheGlyphsItWasGiven(t *testing.T) {
	fonts, err := loadFonts()
	if err != nil {
		t.Fatal(err)
	}
	noto := fonts[0]
	gid, ok := noto.face.NominalGlyph('Ä')
	if !ok {
		t.Fatal("Noto Sans has no Ä")
	}
	sub, err := subsetTTF(noto.data, map[uint16]bool{uint16(gid): true})
	if err != nil {
		t.Fatal(err)
	}
	if len(sub) >= len(noto.data)/4 {
		t.Errorf("subset of one glyph is %d bytes of %d", len(sub), len(noto.data))
	}
	face, err := font.ParseTTF(bytes.NewReader(sub))
	if err != nil {
		t.Fatalf("the subset does not read as a font: %v", err)
	}
	if face.HorizontalAdvance(gid) != noto.face.HorizontalAdvance(gid) {
		t.Errorf("Ä is %v wide in the subset, %v in the font", face.HorizontalAdvance(gid), noto.face.HorizontalAdvance(gid))
	}
	if _, ok := face.GlyphData(gid).(font.GlyphOutline); !ok {
		t.Error("Ä lost its outline")
	}
	other, _ := noto.face.NominalGlyph('Z')
	if outline, ok := face.GlyphData(other).(font.GlyphOutline); ok && len(outline.Segments) > 0 {
		t.Error("Z kept its outline though nobody asked for it")
	}
}

func TestMissingCharactersAreReported(t *testing.T) {
	d, err := New(Options{Paper: "A4", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	d.Paragraph("Ünïcödé 日本 한국 ไทย हिन्दी عربي", 10, Black, 0)
	if m := d.Missing(); len(m) != 0 {
		t.Errorf("missing %q", string(m))
	}
	d.Paragraph("Egyptian 𓂀", 10, Black, 0)
	if m := d.Missing(); string(m) != "𓂀" {
		t.Errorf("missing %q, want the hieroglyph", string(m))
	}
}

// TestArabicInALeftToRightLine: an Arabic phrase with a number in it, in
// a left-to-right document, reads right to left as a whole: its first
// word is drawn right of its number.
func TestArabicInALeftToRightLine(t *testing.T) {
	d, err := New(Options{Paper: "A4", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	lines := d.lines("تقرير 12 العمل", 10, 400)
	if len(lines) != 1 {
		t.Fatalf("%d lines", len(lines))
	}
	var order []string
	for _, run := range lines[0].runs {
		order = append(order, strings.TrimSpace(string(lines[0].text[run.Runes.Offset:run.Runes.Offset+run.Runes.Count])))
	}
	if strings.Join(order, "|") != "العمل|12|تقرير" && strings.Join(order, "|") != "|العمل|12|تقرير" {
		t.Errorf("runs from left to right: %q", order)
	}
	pdf, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := pdftest.Texts(pdf)
	if err != nil {
		t.Fatal(err)
	}
	if len(texts) != 0 {
		t.Errorf("lines measured but not drawn hold text: %q", texts)
	}
}
