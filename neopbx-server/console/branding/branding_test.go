package branding

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func clip(s string) string {
	if len(s) > 1500 {
		return s[:700] + " ... " + s[len(s)-700:]
	}
	return s
}

func builtIn(t *testing.T) Palettes {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "static", "files", "config", "theme-palettes.json"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePalettes(raw)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The built-in palettes keep the rule, as the web app's contrast test
// says too.
func TestBuiltInPalettesKeepTheContrastRule(t *testing.T) {
	if problems := CheckBoth(builtIn(t)); len(problems) > 0 {
		t.Fatalf("%v", problems)
	}
}

func TestCheckFindsEachKindOfPair(t *testing.T) {
	base := builtIn(t)
	for _, tc := range []struct {
		theme, key, value, front, back string
	}{
		{"light", "textSecondary", "#9aa3a6", "--text-muted", "--bg"},
		{"light", "borderPrimary", "#d0d4d6", "--border", "--bg"},
		{"dark", "accentRed", "#7a2a22", "--danger", "--bg"},
		{"dark", "bgSecondary", "#5a6060", "--series-1", "--bg-subtle"},
		{"light", "bgTertiary", "#c8cccc", "--text-muted", "--hover"},
	} {
		pal := base.Of(tc.theme).Clone()
		pal[tc.key] = tc.value
		problems := Check(tc.theme, pal.Derive(tc.theme == "dark"))
		found := false
		for _, p := range problems {
			found = found || p.Front == tc.front && p.Back == tc.back && p.Ratio < p.Min && p.Theme == tc.theme
		}
		if !found {
			t.Errorf("%s %s=%s: %v, want %s on %s", tc.theme, tc.key, tc.value, problems, tc.front, tc.back)
		}
	}
	// A colour that does not read is a problem too
	pal := base.Light.Clone()
	pal["textPrimary"] = "red;}"
	if len(Check("light", pal)) == 0 {
		t.Error("a broken colour passed")
	}
}

// A pale accent on the light theme fails as text, and the text on it is
// switched to the dark one, which reads.
func TestAccentAndTheTextOnIt(t *testing.T) {
	base := builtIn(t)
	pale := base.Light.WithAccent("#7fb2ff", false)
	if pale.OnAccent() != darkOnAccent {
		t.Errorf("on a pale accent: %s", pale.OnAccent())
	}
	found := false
	for _, p := range Check("light", pale) {
		found = found || p.Front == "--accent" && p.Back == "--bg"
	}
	if !found {
		t.Error("a pale accent passed as text on the light page")
	}
	deep := base.Light.WithAccent("#0b5c2e", false)
	if deep.OnAccent() != "#ffffff" || len(Check("light", deep)) != 0 {
		t.Errorf("a deep green accent: on %s, %v", deep.OnAccent(), Check("light", deep))
	}
	if base.Light.OnAccent() != "#ffffff" || base.Dark.OnAccent() != darkOnAccent {
		t.Errorf("built in: %s %s", base.Light.OnAccent(), base.Dark.OnAccent())
	}
	if got := base.Light.WithAccent("", false); got["accentBlue"] != base.Light["accentBlue"] {
		t.Error("an empty accent changed the palette")
	}
}

func TestDeriveMakesTheShades(t *testing.T) {
	p := Palette{"accentBlue": "#1b62cf", "accentGreen": "#1c793b", "accentRed": "#b3261e", "accentYellow": "#875b00", "accentPurple": "#4a5a62"}
	light := p.Derive(false)
	dark := p.Derive(true)
	if light["accentBlueHover"] == "" || light["accentBlueHover"] == dark["accentBlueHover"] {
		t.Errorf("hover %s / %s", light["accentBlueHover"], dark["accentBlueHover"])
	}
	lh, _ := parseColor(light["accentBlueHover"])
	dh, _ := parseColor(dark["accentBlueHover"])
	acc, _ := parseColor("#1b62cf")
	if !(lh.luminance() < acc.luminance() && dh.luminance() > acc.luminance()) {
		t.Error("the hover shade goes the wrong way")
	}
	if light["accentRedMuted"] != "rgba(179, 38, 30, 0.15)" {
		t.Errorf("muted %q", light["accentRedMuted"])
	}
}

// branding.css carries every palette key as its custom property, for both
// themes, and nothing that could leave a declaration.
func TestCSS(t *testing.T) {
	base := builtIn(t)
	css := CSS(base)
	for _, want := range []string{
		":root[data-theme='light'] {", ":root[data-theme='dark'] {", "\t--bg-primary: #141616;", "\t--accent-blue-muted: rgba(27, 98, 207, 0.15);",
		"html:root[data-theme='dark'] {\n\t--on-accent: #0c1b1e;", "html:root[data-theme='light'] {\n\t--on-accent: #ffffff;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("no %q in\n%s", want, css)
		}
	}
	if n := strings.Count(css, "--border-secondary:"); n != 2 {
		t.Errorf("--border-secondary %d times", n)
	}
	bad := base.Light.Clone()
	bad["bgPrimary"] = "red;} body{display:none"
	if css := CSS(Palettes{Light: bad}); strings.Contains(css, "display") {
		t.Errorf("an unsafe value went through: %s", css)
	}
}

// The tokens tokens.css sets itself match fixedTokens, so the check sees
// the colours the console draws.
func TestFixedTokensMatchTokensCSS(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "web-ui", "src", "lib", "styles", "tokens.css"))
	if err != nil {
		t.Skipf("no web app here: %v", err)
	}
	css := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(string(raw), "")
	blocks := regexp.MustCompile(`(?s)([^{}]+)\{([^{}]*)\}`).FindAllStringSubmatch(css, -1)
	got := map[string]map[string]string{"light": {}, "dark": {}}
	for _, b := range blocks {
		sel := strings.TrimSpace(b[1])
		theme := ""
		switch sel {
		case ":root":
			theme = "light"
		case ":root[data-theme='dark']":
			theme = "dark"
		default:
			continue
		}
		for _, m := range regexp.MustCompile(`(--[\w-]+)\s*:\s*([^;]+);`).FindAllStringSubmatch(b[2], -1) {
			got[theme][m[1]] = strings.TrimSpace(m[2])
		}
	}
	for theme, tokens := range fixedTokens {
		for name, want := range tokens {
			v := got[theme][name]
			if v == "" {
				v = got["light"][name]
			}
			if !strings.EqualFold(v, want) {
				t.Errorf("%s %s: tokens.css %q, here %q", theme, name, v, want)
			}
		}
	}
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// webpOf is a WebP header whose one chunk is kind with the size w by h,
// with as much of the chunk as a reader of the size needs.
func webpOf(kind string, w, h int) []byte {
	p := make([]byte, 10)
	switch kind {
	case "VP8X":
		w, h = w-1, h-1
		p[4], p[5], p[6], p[7], p[8], p[9] = byte(w), byte(w>>8), byte(w>>16), byte(h), byte(h>>8), byte(h>>16)
	case "VP8L":
		p[0] = 0x2f
		binary.LittleEndian.PutUint32(p[1:5], uint32(w-1)&0x3fff|(uint32(h-1)&0x3fff)<<14)
	case "VP8 ":
		p[3], p[4], p[5] = 0x9d, 0x01, 0x2a
		binary.LittleEndian.PutUint16(p[6:8], uint16(w))
		binary.LittleEndian.PutUint16(p[8:10], uint16(h))
	}
	out := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(12+len(p)))
	out = binary.LittleEndian.AppendUint32(append(out, "WEBP"+kind...), uint32(len(p)))
	return append(out, p...)
}

func TestCheckPicture(t *testing.T) {
	small := pngOf(t, 32, 32)
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="#1b62cf"/></svg>`
	for _, tc := range []struct {
		name, kind, ctype string
		data              []byte
		reason            string
	}{
		{"png logo", KindLogo, TypePNG, small, ""},
		{"svg favicon", KindFavicon, TypeSVG, []byte(svg), ""},
		{"webp logo", KindLogo, TypeWebP, webpOf("VP8 ", 320, 80), ""},
		{"lossless webp logo", KindLogo, TypeWebP, webpOf("VP8L", 320, 80), ""},
		{"extended webp logo", KindLogo, TypeWebP, webpOf("VP8X", MaxPictureSide, MaxPictureSide), ""},
		{"webp without a size", KindLogo, TypeWebP, []byte("RIFF\x10\x00\x00\x00WEBPVP8 "), RefusedMismatch},
		{"too wide webp", KindLogo, TypeWebP, webpOf("VP8 ", MaxPictureSide+1, 1), RefusedSize},
		{"too wide lossless webp", KindLogo, TypeWebP, webpOf("VP8L", 1, MaxPictureSide+1), RefusedSize},
		{"too wide extended webp", KindLogo, TypeWebP, webpOf("VP8X", 1, MaxPictureSide*4), RefusedSize},
		{"jpeg favicon", KindFavicon, TypeJPEG, []byte{0xff, 0xd8, 0xff, 0xe0}, RefusedType},
		{"gif logo", KindLogo, "image/gif", []byte("GIF89a"), RefusedType},
		{"png named jpeg", KindLogo, TypeJPEG, small, RefusedMismatch},
		{"svg named png", KindLogo, TypePNG, []byte(svg), RefusedMismatch},
		{"png named svg", KindLogo, TypeSVG, small, RefusedMismatch},
		{"empty", KindLogo, TypePNG, nil, RefusedMismatch},
		{"too large", KindFavicon, TypePNG, append(append([]byte{}, small...), make([]byte, MaxFaviconBytes)...), RefusedTooLarge},
		{"too wide", KindLogo, TypePNG, pngOf(t, MaxPictureSide+1, 1), RefusedSize},
		{"not svg", KindLogo, TypeSVG, []byte("<html></html>"), RefusedSVG},
		{"svg with script", KindLogo, TypeSVG, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script><rect onload="x()"/></svg>`), RefusedSVGParts},
		{"svg with an outside picture", KindLogo, TypeSVG, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect style="fill:url(https://example.com/x)"/></svg>`), RefusedSVGParts},
	} {
		out, err := CheckPicture(tc.kind, tc.ctype, tc.data)
		if tc.reason == "" {
			if err != nil || len(out) == 0 {
				t.Errorf("%s: %v", tc.name, err)
			}
			continue
		}
		pe, ok := err.(*PictureError)
		if !ok || pe.Reason != tc.reason {
			t.Errorf("%s: %v, want %s", tc.name, err, tc.reason)
		}
	}
	_, err := CheckPicture(KindLogo, TypeSVG, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script/><g onclick="x"/></svg>`))
	if pe, _ := err.(*PictureError); pe == nil || strings.Join(pe.Parts, ",") != "<script>,onclick" {
		t.Errorf("parts %v", err)
	}
}

// The service shows the built-in palettes until an admin sets an accent or
// a theme, and the revision follows every change.
func TestServiceLoadsTheAppearance(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		base := builtIn(t)
		s := New(db, base)
		if err := s.Load(ctx); err != nil {
			t.Fatal(err)
		}
		first := s.State()
		if first.Settings.ShownAppName() != "NeoPBX" || first.Settings.ShownThemeMode() != "system" || first.Palettes.Dark["bgPrimary"] != "#141616" {
			t.Fatalf("defaults %+v", first.Settings)
		}
		now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
		dark := base.Dark.Editable()
		dark["bgPrimary"] = "#101418"
		id, err := SaveTheme(ctx, db, Theme{Name: "Fernhill", Light: base.Light.Editable(), Dark: dark}, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := WriteSettings(ctx, db, Settings{AppName: "Fernhill Phone", ThemeMode: "dark", ThemeID: id, AccentLight: "#0b5c2e"}, now); err != nil {
			t.Fatal(err)
		}
		if _, err := PutFile(ctx, db, KindLogo, TypePNG, pngOf(t, 8, 8), now); err != nil {
			t.Fatal(err)
		}
		if err := s.Load(ctx); err != nil {
			t.Fatal(err)
		}
		st := s.State()
		if st.Settings.ShownAppName() != "Fernhill Phone" || st.Settings.ThemeMode != "dark" || st.Palettes.Dark["bgPrimary"] != "#101418" ||
			st.Palettes.Light["accentBlue"] != "#0b5c2e" || st.Palettes.Dark["accentBlue"] != base.Dark["accentBlue"] {
			t.Errorf("after the save %+v %v", st.Settings, st.Palettes.Light["accentBlue"])
		}
		if st.Revision == first.Revision || !strings.HasPrefix(st.FileURL(KindLogo), "/branding/logo?v=") || st.FileURL(KindFavicon) != "" {
			t.Errorf("revision %s, urls %q %q", st.Revision, st.FileURL(KindLogo), st.FileURL(KindFavicon))
		}
		if !bytes.Equal(st.Files[KindLogo].Data(), pngOf(t, 8, 8)) {
			t.Error("the logo's bytes changed")
		}
		// A theme that is gone leaves the built-in palettes
		if err := DeleteTheme(ctx, db, id); err != nil {
			t.Fatal(err)
		}
		_ = s.Load(ctx)
		if s.State().Palettes.Dark["bgPrimary"] != "#141616" {
			t.Error("a deleted theme still shows")
		}
		if err := DeleteTheme(ctx, db, id); err != ErrThemeNotFound {
			t.Errorf("delete twice: %v", err)
		}
		raw, _ := json.Marshal(s.State().Palettes)
		if !json.Valid(raw) {
			t.Error("palettes do not marshal")
		}
	})
}
