// Package brandmail is the one layout of every mail the server sends. A
// sender writes what its mail says as Content, in the reader's language;
// Render lays it out as an HTML part and a plain-text part that say the
// same. The HTML is a table 600 pixels wide and fluid below that, with
// inline styles, no scripts and no remote images: the logo goes along as
// an inline image (Logo or CurrentLogo). It says its language and direction,
// so Arabic reads right to left.
package brandmail

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
)

//go:embed logo/logo-on-light-64h.png
var logoPNG []byte

// LogoCID is the Content-ID the HTML part shows the logo by.
const LogoCID = "logo@neopbx"

// Logo is the built-in NeoPBX inline image.
func Logo() mail.Inline {
	return mail.Inline{ContentID: LogoCID, ContentType: "image/png", Name: "neopbx.png", Data: logoPNG}
}

// Name is the default product name in outgoing emails.
const Name = "NeoPBX"

// DefaultFont is the default font stack for outgoing emails.
const DefaultFont = "'IBM Plex Sans', 'Segoe UI', Roboto, Helvetica, Arial, sans-serif"

// Palette holds the validated hex colours for one email colour scheme.
type Palette struct {
	PageBg     string
	Ink        string
	Muted      string
	Rule       string
	Accent     string
	ButtonText string
}

// Theme defines optional brand overrides applied when rendering outgoing emails.
type Theme struct {
	AppName string
	Light   Palette
	Dark    Palette
	Font    string
	Radius  string
	Logo    *mail.Inline
}

// DefaultTheme returns the built-in NeoPBX email theme.
func DefaultTheme() Theme {
	return Theme{
		AppName: Name,
		Light: Palette{
			PageBg:     "#ffffff",
			Ink:        "#1b1e1f",
			Muted:      "#566064",
			Rule:       "#dde1e2",
			Accent:     "#1b62cf",
			ButtonText: "#ffffff",
		},
		Dark: Palette{
			PageBg:     "#141616",
			Ink:        "#e8ebeb",
			Muted:      "#aab3b6",
			Rule:       "#3a4144",
			Accent:     "#58a6ff",
			ButtonText: "#0b1a2e",
		},
		Font:   DefaultFont,
		Radius: "4px",
	}
}

var (
	providerMu sync.RWMutex
	providerFn func() Theme

	reHex6    = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	reSafeFnt = regexp.MustCompile(`^[a-zA-Z0-9 ,'"_-]+$`)
	rePx      = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)px$`)
)

// SetProvider registers the function that supplies the active email theme.
// Passing nil restores DefaultTheme.
func SetProvider(fn func() Theme) {
	providerMu.Lock()
	providerFn = fn
	providerMu.Unlock()
}

// Current returns the normalized active email theme, falling back to DefaultTheme.
func Current() Theme {
	providerMu.RLock()
	fn := providerFn
	providerMu.RUnlock()
	if fn == nil {
		return DefaultTheme()
	}
	return normalizeTheme(fn())
}

// CurrentLogo returns the inline logo image matching the active email theme.
func CurrentLogo() mail.Inline {
	th := Current()
	if th.Logo != nil && len(th.Logo.Data) > 0 {
		return *th.Logo
	}
	return Logo()
}

func normalizeTheme(in Theme) Theme {
	out := DefaultTheme()
	if name := strings.TrimSpace(in.AppName); name != "" && len([]rune(name)) <= 64 {
		out.AppName = name
	}
	out.Light = normalizePalette(in.Light, out.Light)
	out.Dark = normalizePalette(in.Dark, out.Dark)
	if f := normalizeFont(in.Font); f != "" {
		out.Font = f
	}
	if r := normalizeRadius(in.Radius); r != "" {
		out.Radius = r
	}
	if in.Logo != nil && len(in.Logo.Data) > 0 && (in.Logo.ContentType == "image/png" || in.Logo.ContentType == "image/jpeg") {
		cp := *in.Logo
		cp.ContentID = LogoCID
		if cp.Name == "" {
			if cp.ContentType == "image/jpeg" {
				cp.Name = "logo.jpg"
			} else {
				cp.Name = "logo.png"
			}
		}
		out.Logo = &cp
	}
	return out
}

func normalizePalette(in, fallback Palette) Palette {
	pick := func(v, def string) string {
		s := strings.ToLower(strings.TrimSpace(v))
		if reHex6.MatchString(s) {
			return s
		}
		return def
	}
	return Palette{
		PageBg:     pick(in.PageBg, fallback.PageBg),
		Ink:        pick(in.Ink, fallback.Ink),
		Muted:      pick(in.Muted, fallback.Muted),
		Rule:       pick(in.Rule, fallback.Rule),
		Accent:     pick(in.Accent, fallback.Accent),
		ButtonText: pick(in.ButtonText, fallback.ButtonText),
	}
}

func normalizeFont(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 160 || !reSafeFnt.MatchString(s) {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.Contains(lower, "url(") || strings.Contains(lower, "image(") || strings.Contains(lower, "src(") {
		return ""
	}
	return s
}

func normalizeRadius(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	if s == "0" {
		return "0"
	}
	m := rePx.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	px, err := strconv.ParseFloat(m[1], 64)
	if err != nil || px < 0 || px > 24 {
		return ""
	}
	return s
}

func logoDisplayWidth(data []byte) int {
	if len(data) == 0 {
		return 124
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Height <= 0 || cfg.Width <= 0 {
		return 124
	}
	w := (cfg.Width*32 + cfg.Height/2) / cfg.Height
	if w < 24 {
		return 24
	}
	if w > 180 {
		return 180
	}
	return w
}

// Fact is one line of a mail's facts table ("When", "Address").
type Fact struct {
	Label, Value string
}

// Content is what a mail says.
type Content struct {
	// Lang is the language code; RTL says it reads right to left.
	Lang string
	RTL  bool
	// Preheader is the line mail apps show next to the subject.
	Preheader string
	Heading   string
	// Greeting opens the mail ("Hello Clara,").
	Greeting   string
	Paragraphs []string
	Facts      []Fact
	// Button and URL are the one action; LinkHint is the line before the
	// plain link under the button ("Or open this address:").
	Button, URL, LinkHint string
	// Note is the small text after the action (what to do if it was not
	// you, until when a link works).
	Note []string
	// Footer are the lines at the end: which server sent it, why.
	Footer []string
}

var page = template.Must(template.New("mail").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}" dir="{{.Dir}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<meta name="supported-color-schemes" content="light dark">
<title>{{.Heading}}</title>
<style>
@media (prefers-color-scheme: dark) {
  .np-page { background-color: {{.DarkPageBg}} !important; }
  .np-ink { color: {{.DarkInk}} !important; }
  .np-muted { color: {{.DarkMuted}} !important; }
  .np-rule { border-color: {{.DarkRule}} !important; }
  .np-link { color: {{.DarkAccent}} !important; }
  .np-btn { background-color: {{.DarkAccent}} !important; border-color: {{.DarkAccent}} !important; }
  .np-btn-a { color: {{.DarkButtonText}} !important; }
}
</style>
</head>
<body class="np-page" style="margin: 0; padding: 0; width: 100%; background-color: {{.LightPageBg}};">
{{if .Preheader}}<div style="display: none; font-size: 1px; line-height: 1px; max-height: 0; max-width: 0; opacity: 0; overflow: hidden;">{{.Preheader}}</div>{{end}}
<table role="presentation" class="np-page" width="100%" cellspacing="0" cellpadding="0" border="0" style="width: 100%; background-color: {{.LightPageBg}};"><tr><td align="center" style="padding: 0 16px;">
<table role="presentation" dir="{{.Dir}}" width="100%" cellspacing="0" cellpadding="0" border="0" style="width: 100%; max-width: 600px; margin: 0 auto;">
<tr><td class="np-rule" style="padding: 28px 0 20px 0; border-bottom: 1px solid {{.LightRule}}; text-align: {{.Start}};">
<table role="presentation" cellspacing="0" cellpadding="0" border="0" style="display: inline-table;"><tr><td bgcolor="#ffffff" style="background-color: #ffffff; padding: 6px; border-radius: {{.Radius}};">
<img src="cid:{{.CID}}" alt="{{.Name}}" width="{{.LogoWidth}}" height="32" style="display: block; width: {{.LogoWidth}}px; height: 32px; border: 0;">
</td></tr></table>
</td></tr>
<tr><td style="padding: 28px 0 0 0; text-align: {{.Start}};"><h1 class="np-ink" style="margin: 0; {{.Font}} font-size: 24px; line-height: 1.3; font-weight: 700; color: {{.LightInk}};">{{.Heading}}</h1></td></tr>
{{if .Greeting}}<tr><td style="padding: 16px 0 0 0; text-align: {{.Start}};"><p class="np-ink" style="margin: 0; {{.Font}} font-size: 16px; line-height: 1.5; color: {{.LightInk}};">{{.Greeting}}</p></td></tr>{{end}}
{{range .Paragraphs}}<tr><td style="padding: 16px 0 0 0; text-align: {{$.Start}};"><p class="np-ink" style="margin: 0; {{$.Font}} font-size: 16px; line-height: 1.5; color: {{$.LightInk}};">{{.}}</p></td></tr>
{{end}}{{if .Facts}}<tr><td style="padding: 20px 0 0 0;"><table width="100%" cellspacing="0" cellpadding="0" border="0" style="width: 100%; border-collapse: collapse;">
{{range .Facts}}<tr><th scope="row" class="np-muted np-rule" valign="top" style="width: 34%; padding: 8px 12px 8px 0; border-top: 1px solid {{$.LightRule}}; text-align: {{$.Start}}; {{$.Font}} font-size: 14px; line-height: 1.5; font-weight: 600; color: {{$.LightMuted}};">{{.Label}}</th><td class="np-ink np-rule" valign="top" style="padding: 8px 0; border-top: 1px solid {{$.LightRule}}; text-align: {{$.Start}}; {{$.Font}} font-size: 15px; line-height: 1.5; color: {{$.LightInk}}; word-break: break-word;">{{.Value}}</td></tr>
{{end}}</table></td></tr>{{end}}
{{if .URL}}<tr><td style="padding: 28px 0 0 0; text-align: {{.Start}};">
<table role="presentation" cellspacing="0" cellpadding="0" border="0" style="display: inline-table;"><tr><td class="np-btn" bgcolor="{{.AccentAttr}}" style="border-radius: {{.Radius}}; background-color: {{.LightAccent}}; border: 1px solid {{.LightAccent}};">
<a class="np-btn-a" href="{{.URL}}" target="_blank" style="display: inline-block; padding: 13px 24px; {{.Font}} font-size: 16px; line-height: 20px; font-weight: 600; color: {{.LightButtonText}}; text-decoration: none; border-radius: {{.Radius}};">{{.Button}}</a>
</td></tr></table></td></tr>
<tr><td style="padding: 16px 0 0 0; text-align: {{.Start}};"><p class="np-muted" style="margin: 0; {{.Font}} font-size: 14px; line-height: 1.5; color: {{.LightMuted}};">{{.LinkHint}}<br><a class="np-link" href="{{.URL}}" target="_blank" dir="ltr" style="color: {{.LightAccent}}; text-decoration: underline; word-break: break-all;">{{.URL}}</a></p></td></tr>{{end}}
{{range .Note}}<tr><td style="padding: 16px 0 0 0; text-align: {{$.Start}};"><p class="np-muted" style="margin: 0; {{$.Font}} font-size: 14px; line-height: 1.5; color: {{$.LightMuted}};">{{.}}</p></td></tr>
{{end}}<tr><td style="padding: 32px 0 0 0;"><table role="presentation" width="100%" cellspacing="0" cellpadding="0" border="0"><tr><td class="np-rule" style="padding: 16px 0 32px 0; border-top: 1px solid {{.LightRule}}; text-align: {{.Start}};">
{{range .Footer}}<p class="np-muted" style="margin: 0 0 6px 0; {{$.Font}} font-size: 13px; line-height: 1.5; color: {{$.LightMuted}};">{{.}}</p>
{{end}}</td></tr></table></td></tr>
</table>
</td></tr></table>
</body>
</html>
`))

type view struct {
	Content
	Dir, Start      string
	Font            template.CSS
	Radius          template.CSS
	CID, Name       string
	LogoWidth       string
	AccentAttr      string
	LightPageBg     template.CSS
	LightInk        template.CSS
	LightMuted      template.CSS
	LightRule       template.CSS
	LightAccent     template.CSS
	LightButtonText template.CSS
	DarkPageBg      template.CSS
	DarkInk         template.CSS
	DarkMuted       template.CSS
	DarkRule        template.CSS
	DarkAccent      template.CSS
	DarkButtonText  template.CSS
}

// Render returns the plain-text part and the HTML part of a mail using the
// currently configured email theme.
func Render(c Content) (text, html string, err error) {
	return RenderWithTheme(c, Current())
}

// RenderWithTheme returns the plain-text part and the HTML part of a mail
// styled with th (normalized with DefaultTheme fallbacks).
func RenderWithTheme(c Content, th Theme) (text, html string, err error) {
	t := normalizeTheme(th)
	logoData := logoPNG
	if t.Logo != nil && len(t.Logo.Data) > 0 {
		logoData = t.Logo.Data
	}
	v := view{
		Content:         c,
		Dir:             "ltr",
		Start:           "left",
		CID:             LogoCID,
		Name:            t.AppName,
		Font:            template.CSS(fmt.Sprintf("font-family: %s;", t.Font)),
		Radius:          template.CSS(t.Radius),
		LogoWidth:       strconv.Itoa(logoDisplayWidth(logoData)),
		AccentAttr:      t.Light.Accent,
		LightPageBg:     template.CSS(t.Light.PageBg),
		LightInk:        template.CSS(t.Light.Ink),
		LightMuted:      template.CSS(t.Light.Muted),
		LightRule:       template.CSS(t.Light.Rule),
		LightAccent:     template.CSS(t.Light.Accent),
		LightButtonText: template.CSS(t.Light.ButtonText),
		DarkPageBg:      template.CSS(t.Dark.PageBg),
		DarkInk:         template.CSS(t.Dark.Ink),
		DarkMuted:       template.CSS(t.Dark.Muted),
		DarkRule:        template.CSS(t.Dark.Rule),
		DarkAccent:      template.CSS(t.Dark.Accent),
		DarkButtonText:  template.CSS(t.Dark.ButtonText),
	}
	if c.Lang == "" {
		v.Lang = "en"
	}
	if c.RTL {
		v.Dir, v.Start = "rtl", "right"
	}
	var b bytes.Buffer
	if err := page.Execute(&b, v); err != nil {
		return "", "", err
	}
	return Text(c), b.String(), nil
}

// Text is the plain-text part: the same content, line by line.
func Text(c Content) string {
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }
	line(c.Heading)
	line("")
	if c.Greeting != "" {
		line(c.Greeting)
		line("")
	}
	for _, p := range c.Paragraphs {
		line(p)
		line("")
	}
	for _, f := range c.Facts {
		line(f.Label + ": " + f.Value)
	}
	if len(c.Facts) > 0 {
		line("")
	}
	if c.URL != "" {
		line(c.Button + ":")
		line(c.URL)
		line("")
	}
	for _, n := range c.Note {
		line(n)
		line("")
	}
	if len(c.Footer) > 0 {
		line("--")
		for _, f := range c.Footer {
			line(f)
		}
	}
	return b.String()
}
