package brandmail

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
)

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 0, G: 106, B: 156, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sampleContent() Content {
	return Content{
		Lang:       "en",
		Preheader:  "Sign-in confirmation",
		Heading:    "Welcome to Fernhill IT",
		Greeting:   "Hello Clara,",
		Paragraphs: []string{"Your account is ready."},
		Facts:      []Fact{{Label: "Extension", Value: "200"}},
		Button:     "Open console",
		URL:        "https://pbx.fernhill.example/",
		LinkHint:   "Or open this address:",
		Note:       []string{"If you did not expect this email, contact your administrator."},
		Footer:     []string{"Sent by Fernhill IT."},
	}
}

func TestRenderDefaultThemeMatchesDefaults(t *testing.T) {
	_, html, err := RenderWithTheme(sampleContent(), DefaultTheme())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "ZgotmplZ") {
		t.Fatalf("unexpected ZgotmplZ in rendered email:\n%s", html)
	}
	for _, want := range []string{
		"background-color: #ffffff;",
		"background-color: #141616 !important;",
		"background-color: #1b62cf;",
		"background-color: #58a6ff !important;",
		"color: #0b1a2e !important;",
		"border-radius: 4px;",
		`width="124" height="32"`,
		`alt="NeoPBX"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("default email HTML missing %q", want)
		}
	}
}

func TestRenderCustomThemeAndLogoWidth(t *testing.T) {
	logoBytes := makePNG(t, 128, 64)
	custom := Theme{
		AppName: "Fernhill Phone",
		Light: Palette{
			PageBg:     "#f8fafc",
			Ink:        "#171c20",
			Muted:      "#46525c",
			Rule:       "#d8dfe5",
			Accent:     "#006a9c",
			ButtonText: "#ffffff",
		},
		Dark: Palette{
			PageBg:     "#181d21",
			Ink:        "#e8edf1",
			Muted:      "#a2b0bb",
			Rule:       "#303840",
			Accent:     "#38bdf8",
			ButtonText: "#0f172a",
		},
		Font:   "'IBM Plex Sans', sans-serif",
		Radius: "6px",
		Logo:   &mail.Inline{ContentType: "image/png", Name: "brand.png", Data: logoBytes},
	}
	_, html, err := RenderWithTheme(sampleContent(), custom)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "ZgotmplZ") {
		t.Fatalf("unexpected ZgotmplZ in custom email:\n%s", html)
	}
	for _, want := range []string{
		"background-color: #f8fafc;",
		"background-color: #181d21 !important;",
		"background-color: #006a9c;",
		"background-color: #38bdf8 !important;",
		"color: #0f172a !important;",
		"border-radius: 6px;",
		"font-family: &#39;IBM Plex Sans&#39;, sans-serif;",
		`width="64" height="32"`,
		`alt="Fernhill Phone"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("custom email HTML missing %q", want)
		}
	}

	SetProvider(func() Theme { return custom })
	t.Cleanup(func() { SetProvider(nil) })
	gotLogo := CurrentLogo()
	if gotLogo.ContentID != LogoCID || !bytes.Equal(gotLogo.Data, logoBytes) {
		t.Fatalf("CurrentLogo did not return active theme logo")
	}
}

func TestRenderFallsBackOnUnsafeThemeValues(t *testing.T) {
	_, html, err := RenderWithTheme(sampleContent(), Theme{
		Light: Palette{
			Accent: "red; background:url(https://evil.example)",
		},
		Font:   "url(https://evil.example/font.woff2)",
		Radius: "999px",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "evil.example") || strings.Contains(html, "999px") {
		t.Fatalf("unsafe theme value leaked into email HTML:\n%s", html)
	}
	if !strings.Contains(html, "background-color: #1b62cf;") || !strings.Contains(html, "border-radius: 4px;") {
		t.Fatalf("expected fallback to default accent and radius")
	}
}
