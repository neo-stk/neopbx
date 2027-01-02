// Package brandmail is the one layout of every mail the server sends. A
// sender writes what its mail says as Content, in the reader's language;
// Render lays it out as an HTML part and a plain-text part that say the
// same. The HTML is a table 600 pixels wide and fluid below that, with
// inline styles, no scripts and no remote images: the logo goes along as
// an inline image (Logo). It says its language and direction, so Arabic
// reads right to left.
package brandmail

import (
	"bytes"
	_ "embed"
	"html/template"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/console/mail"
)

//go:embed logo/logo-on-light-64h.png
var logoPNG []byte

// LogoCID is the Content-ID the HTML part shows the logo by.
const LogoCID = "logo@neopbx"

// Logo is the inline image every mail carries.
func Logo() mail.Inline {
	return mail.Inline{ContentID: LogoCID, ContentType: "image/png", Name: "neopbx.png", Data: logoPNG}
}

// Name is the product's name in every mail.
const Name = "NeoPBX"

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
  .np-page { background-color: #141616 !important; }
  .np-ink { color: #e8ebeb !important; }
  .np-muted { color: #aab3b6 !important; }
  .np-rule { border-color: #3a4144 !important; }
  .np-link { color: #58a6ff !important; }
  .np-btn { background-color: #58a6ff !important; border-color: #58a6ff !important; }
  .np-btn-a { color: #0b1a2e !important; }
}
</style>
</head>
<body class="np-page" style="margin: 0; padding: 0; width: 100%; background-color: #ffffff;">
{{if .Preheader}}<div style="display: none; font-size: 1px; line-height: 1px; max-height: 0; max-width: 0; opacity: 0; overflow: hidden;">{{.Preheader}}</div>{{end}}
<table role="presentation" class="np-page" width="100%" cellspacing="0" cellpadding="0" border="0" style="width: 100%; background-color: #ffffff;"><tr><td align="center" style="padding: 0 16px;">
<table role="presentation" dir="{{.Dir}}" width="100%" cellspacing="0" cellpadding="0" border="0" style="width: 100%; max-width: 600px; margin: 0 auto;">
<tr><td class="np-rule" style="padding: 28px 0 20px 0; border-bottom: 1px solid #dde1e2; text-align: {{.Start}};">
<table role="presentation" cellspacing="0" cellpadding="0" border="0" style="display: inline-table;"><tr><td bgcolor="#ffffff" style="background-color: #ffffff; padding: 6px; border-radius: 4px;">
<img src="cid:{{.CID}}" alt="{{.Name}}" width="124" height="32" style="display: block; width: 124px; height: 32px; border: 0;">
</td></tr></table>
</td></tr>
<tr><td style="padding: 28px 0 0 0; text-align: {{.Start}};"><h1 class="np-ink" style="margin: 0; {{.Font}} font-size: 24px; line-height: 1.3; font-weight: 700; color: #1b1e1f;">{{.Heading}}</h1></td></tr>
{{if .Greeting}}<tr><td style="padding: 16px 0 0 0; text-align: {{.Start}};"><p class="np-ink" style="margin: 0; {{.Font}} font-size: 16px; line-height: 1.5; color: #1b1e1f;">{{.Greeting}}</p></td></tr>{{end}}
{{range .Paragraphs}}<tr><td style="padding: 16px 0 0 0; text-align: {{$.Start}};"><p class="np-ink" style="margin: 0; {{$.Font}} font-size: 16px; line-height: 1.5; color: #1b1e1f;">{{.}}</p></td></tr>
{{end}}{{if .Facts}}<tr><td style="padding: 20px 0 0 0;"><table width="100%" cellspacing="0" cellpadding="0" border="0" style="width: 100%; border-collapse: collapse;">
{{range .Facts}}<tr><th scope="row" class="np-muted np-rule" valign="top" style="width: 34%; padding: 8px 12px 8px 0; border-top: 1px solid #dde1e2; text-align: {{$.Start}}; {{$.Font}} font-size: 14px; line-height: 1.5; font-weight: 600; color: #566064;">{{.Label}}</th><td class="np-ink np-rule" valign="top" style="padding: 8px 0; border-top: 1px solid #dde1e2; text-align: {{$.Start}}; {{$.Font}} font-size: 15px; line-height: 1.5; color: #1b1e1f; word-break: break-word;">{{.Value}}</td></tr>
{{end}}</table></td></tr>{{end}}
{{if .URL}}<tr><td style="padding: 28px 0 0 0; text-align: {{.Start}};">
<table role="presentation" cellspacing="0" cellpadding="0" border="0" style="display: inline-table;"><tr><td class="np-btn" bgcolor="#1b62cf" style="border-radius: 4px; background-color: #1b62cf; border: 1px solid #1b62cf;">
<a class="np-btn-a" href="{{.URL}}" target="_blank" style="display: inline-block; padding: 13px 24px; {{.Font}} font-size: 16px; line-height: 20px; font-weight: 600; color: #ffffff; text-decoration: none; border-radius: 4px;">{{.Button}}</a>
</td></tr></table></td></tr>
<tr><td style="padding: 16px 0 0 0; text-align: {{.Start}};"><p class="np-muted" style="margin: 0; {{.Font}} font-size: 14px; line-height: 1.5; color: #566064;">{{.LinkHint}}<br><a class="np-link" href="{{.URL}}" target="_blank" dir="ltr" style="color: #1b62cf; text-decoration: underline; word-break: break-all;">{{.URL}}</a></p></td></tr>{{end}}
{{range .Note}}<tr><td style="padding: 16px 0 0 0; text-align: {{$.Start}};"><p class="np-muted" style="margin: 0; {{$.Font}} font-size: 14px; line-height: 1.5; color: #566064;">{{.}}</p></td></tr>
{{end}}<tr><td style="padding: 32px 0 0 0;"><table role="presentation" width="100%" cellspacing="0" cellpadding="0" border="0"><tr><td class="np-rule" style="padding: 16px 0 32px 0; border-top: 1px solid #dde1e2; text-align: {{.Start}};">
{{range .Footer}}<p class="np-muted" style="margin: 0 0 6px 0; {{$.Font}} font-size: 13px; line-height: 1.5; color: #566064;">{{.}}</p>
{{end}}</td></tr></table></td></tr>
</table>
</td></tr></table>
</body>
</html>
`))

type view struct {
	Content
	Dir, Start string
	Font       template.CSS
	CID, Name  string
}

// Render returns the plain-text part and the HTML part of a mail.
func Render(c Content) (text, html string, err error) {
	v := view{Content: c, Dir: "ltr", Start: "left", CID: LogoCID, Name: Name,
		Font: template.CSS(`font-family: 'IBM Plex Sans', 'Segoe UI', Roboto, Helvetica, Arial, sans-serif;`)}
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
