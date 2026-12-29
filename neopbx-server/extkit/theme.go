package extkit

import (
	"fmt"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
)

// ActiveTheme is the public JSON payload served by GET /api/theme/active.
// Sign-in pages, the web caller, the console, and (in PR 2) mail, widget,
// desktop, browser extension, and mobile clients consume this contract.
type ActiveTheme struct {
	Source         string            `json:"source"` // "builtin", "custom", or "package"
	Scope          string            `json:"scope"`  // "server" or "department"
	DepartmentID   string            `json:"department_id,omitempty"`
	PackageID      string            `json:"package_id,omitempty"`
	Name           string            `json:"name"`
	Version        string            `json:"version,omitempty"`
	Revision       string            `json:"revision"`
	AppName        string            `json:"app_name"`
	AppDescription string            `json:"app_description"`
	FooterText     string            `json:"footer_text"`
	ThemeMode      string            `json:"theme_mode"`
	Palettes       branding.Palettes `json:"palettes"`
	Tokens         *ThemeTokensPair  `json:"tokens,omitempty"`
	Caller         *CallerTokensPair `json:"caller,omitempty"`
	Mail           *MailTokensPair   `json:"mail,omitempty"`
	Widget         *WidgetTokens     `json:"widget,omitempty"`
	Assets         ActiveThemeAssets `json:"assets"`
	Fonts          []ActiveThemeFont `json:"fonts,omitempty"`
	CSSURL         string            `json:"css_url"`
	SafeCSSURL     string            `json:"safe_css_url"`
}

// ActiveThemeAssets holds resolved URLs for theme images.
type ActiveThemeAssets struct {
	LogoURL     string `json:"logo_url,omitempty"`
	LogoDarkURL string `json:"logo_dark_url,omitempty"`
	FaviconURL  string `json:"favicon_url,omitempty"`
	MailLogoURL string `json:"mail_logo_url,omitempty"`
}

// ActiveThemeFont holds a resolved URL for a bundled WOFF2 font file.
type ActiveThemeFont struct {
	Family string `json:"family"`
	URL    string `json:"url"`
	Weight string `json:"weight,omitempty"`
	Style  string `json:"style,omitempty"`
}

// RenderCSS renders a complete theme package stylesheet: bundled @font-face
// declarations (using host-provided assetURL), light/dark palette tokens,
// typography, radius, density spacing, chart series, shell chrome colours,
// web caller tokens, optional sanitized custom CSS, and the immutable safety
// trailer that keeps protected UI elements visible and interactive.
func RenderCSS(spec ThemeSpec, assetURL func(relPath string) string, sanitizedCSS string, includeCustomCSS bool) string {
	var b strings.Builder

	// 1. Bundled WOFF2 fonts served from the same host.
	if assetURL != nil {
		for _, f := range spec.FontFiles {
			u := assetURL(f.File)
			if u == "" || !strings.HasPrefix(u, "/") || strings.ContainsAny(u, "'\"<>\\);") {
				continue
			}
			weight := f.Weight
			if weight == "" {
				weight = "400"
			}
			style := f.Style
			if style == "" {
				style = "normal"
			}
			fmt.Fprintf(&b, "@font-face {\n\tfont-family: '%s';\n\tfont-style: %s;\n\tfont-weight: %s;\n\tfont-display: swap;\n\tsrc: url('%s') format('woff2');\n}\n",
				f.Family, style, weight, u)
		}
	}

	// 2. Derived palettes matching branding.CSS.
	b.WriteString(branding.CSS(spec.Palettes()))

	// 3. Extended console tokens (fonts, radius, density, chart series, chrome).
	for _, pair := range []struct {
		mode string
		tok  ThemeTokens
	}{
		{"light", spec.Tokens.Light},
		{"dark", spec.Tokens.Dark},
	} {
		lines := renderTokenLines(pair.tok)
		if len(lines) > 0 {
			fmt.Fprintf(&b, "html:root[data-theme='%s'] {\n", pair.mode)
			for _, l := range lines {
				b.WriteString("\t" + l + "\n")
			}
			b.WriteString("}\n")
		}
		if pair.tok.Chrome != nil {
			writeChromeCSS(&b, pair.mode, *pair.tok.Chrome)
		}
	}

	// 4. Web caller Quiet tokens (including display/text font overrides).
	if spec.Caller != nil {
		writeCallerCSS(&b, "light", spec.Caller.Light, spec.Tokens.Light.Fonts)
		writeCallerCSS(&b, "dark", spec.Caller.Dark, spec.Tokens.Dark.Fonts)
	}

	// 4b. Optional framed sign-in surface tokens.
	if spec.Login != nil {
		writeLoginCSS(&b, "light", spec.Login.Light)
		writeLoginCSS(&b, "dark", spec.Login.Dark)
	}

	// 5. Optional sanitized custom CSS.
	if includeCustomCSS && strings.TrimSpace(sanitizedCSS) != "" {
		b.WriteString("\n/* Theme custom CSS (allowlist-validated) */\n")
		b.WriteString(strings.TrimSpace(sanitizedCSS))
		b.WriteString("\n")
	}

	return b.String()
}

// GuardCSS is served from /css/theme-guard.css as its own stylesheet after
// /css/branding.css. It locks protected UI variables and states to immutable
// high-contrast colours so no theme stylesheet can obscure emergency screens,
// viewing-as banners, dialogs, or theme reset controls.
func GuardCSS() string {
	return `/* NeoPBX protected UI stylesheet */
:root[data-theme='light'] [data-theme-protected],
:root[data-theme='light'] .viewing-banner,
:root[data-theme='light'] [data-testid='emergency-only'],
:root[data-theme='light'] .modal-overlay,
:root[data-theme='light'] .sheet-layer,
:root[data-theme='light'] [role='dialog'],
:root[data-theme='light'] [role='alertdialog'],
:root[data-theme='light'] [data-theme-reset] {
	--bg: #ffffff;
	--bg-subtle: #fff6e5;
	--bg-float: #ffffff;
	--text: #14171a;
	--text-muted: #465058;
	--warning: #8a4b00;
	--danger: #b42318;
	--rule: #c8d0d8;
	--float-line: #b4bec8;
	--accent: #005b8f;
	--accent-ink: #ffffff;
	--np-bg: #ffffff;
	--np-ink: #14171a;
	--np-ink-2: #465058;
	--np-red: #b42318;
	--layer-topbar: 40;
	--layer-dialog: 60;
}

:root[data-theme='dark'] [data-theme-protected],
:root[data-theme='dark'] .viewing-banner,
:root[data-theme='dark'] [data-testid='emergency-only'],
:root[data-theme='dark'] .modal-overlay,
:root[data-theme='dark'] .sheet-layer,
:root[data-theme='dark'] [role='dialog'],
:root[data-theme='dark'] [role='alertdialog'],
:root[data-theme='dark'] [data-theme-reset] {
	--bg: #16191c;
	--bg-subtle: #2b2316;
	--bg-float: #1e2328;
	--text: #eef2f5;
	--text-muted: #bcc7d0;
	--warning: #f5b951;
	--danger: #ff8b7d;
	--rule: #46505a;
	--float-line: #586470;
	--accent: #4ec3fa;
	--accent-ink: #08151e;
	--np-bg: #16191c;
	--np-ink: #eef2f5;
	--np-ink-2: #bcc7d0;
	--np-red: #ff8b7d;
	--layer-topbar: 40;
	--layer-dialog: 60;
}

:root[data-theme='light'] .viewing-banner,
:root[data-theme='light'] [data-testid='emergency-only'],
:root[data-theme='light'] [role='dialog'],
:root[data-theme='light'] [role='alertdialog'],
:root[data-theme='light'] [data-theme-reset] {
	background-color: #ffffff !important;
	color: #14171a !important;
	border-color: #b4bec8 !important;
}

:root[data-theme='light'] .viewing-banner {
	background-color: #fff6e5 !important;
	border-bottom-color: #8a4b00 !important;
}

:root[data-theme='dark'] .viewing-banner,
:root[data-theme='dark'] [data-testid='emergency-only'],
:root[data-theme='dark'] [role='dialog'],
:root[data-theme='dark'] [role='alertdialog'],
:root[data-theme='dark'] [data-theme-reset] {
	background-color: #1e2328 !important;
	color: #eef2f5 !important;
	border-color: #586470 !important;
}

:root[data-theme='dark'] .viewing-banner {
	background-color: #2b2316 !important;
	border-bottom-color: #f5b951 !important;
}

[data-theme-protected]:not([hidden]),
.viewing-banner:not([hidden]),
[data-theme-reset]:not([hidden]),
[data-testid='emergency-only']:not([hidden]),
.modal-overlay:not([hidden]),
.sheet-layer:not([hidden]),
[role='dialog']:not([hidden]),
[role='alertdialog']:not([hidden]) {
	visibility: visible !important;
	opacity: 1 !important;
	pointer-events: auto !important;
	clip-path: none !important;
	filter: none !important;
	transform: none !important;
}
`
}

func renderTokenLines(t ThemeTokens) []string {
	var lines []string
	if t.Fonts.Sans != "" {
		lines = append(lines, "--font: "+t.Fonts.Sans+";")
	}
	if t.Fonts.Display != "" {
		lines = append(lines, "--font-display: "+t.Fonts.Display+";")
	}
	if t.Fonts.Mono != "" {
		lines = append(lines, "--mono: "+t.Fonts.Mono+";")
	}
	if t.Radius != "" {
		lines = append(lines, "--radius: "+t.Radius+";", "--shell-radius: "+t.Radius+";", "--search-radius: "+t.Radius+";")
	}
	if t.Series != nil {
		for i, c := range t.Series {
			lines = append(lines, fmt.Sprintf("--series-%d: %s;", i+1, strings.ToLower(c)))
		}
	}
	switch t.Density {
	case "compact":
		lines = append(lines,
			"--space-3: 10px;",
			"--space-4: 12px;",
			"--space-5: 18px;",
			"--space-6: 24px;",
		)
	case "comfortable":
		lines = append(lines,
			"--space-3: 14px;",
			"--space-4: 20px;",
			"--space-5: 28px;",
			"--space-6: 36px;",
		)
	}
	if t.Chrome != nil {
		c := t.Chrome
		if c.RailBg != "" {
			lines = append(lines, "--theme-rail-bg: "+strings.ToLower(c.RailBg)+";")
		}
		if c.RailText != "" {
			lines = append(lines, "--theme-rail-text: "+strings.ToLower(c.RailText)+";")
		}
		if c.RailActiveBg != "" {
			lines = append(lines, "--theme-rail-active-bg: "+strings.ToLower(c.RailActiveBg)+";")
		}
		if c.RailActiveText != "" {
			lines = append(lines, "--theme-rail-active-text: "+strings.ToLower(c.RailActiveText)+";")
		}
		if c.TopbarBg != "" {
			lines = append(lines, "--theme-topbar-bg: "+strings.ToLower(c.TopbarBg)+";")
		}
		if c.TopbarText != "" {
			lines = append(lines, "--theme-topbar-text: "+strings.ToLower(c.TopbarText)+";")
		}
	}
	return lines
}

// writeChromeCSS maps chrome tokens onto the shared kit shell variables
// without modifying web-ui/kit itself.
func writeChromeCSS(b *strings.Builder, mode string, c ChromeTokens) {
	var lines []string
	if c.RailBg != "" {
		v := strings.ToLower(c.RailBg)
		lines = append(lines, "--rail-bg: "+v+";")
		lines = append(lines, "--rail-hover-bg: color-mix(in srgb, "+v+" 84%, #ffffff);")
		lines = append(lines, "--rail-line: color-mix(in srgb, "+v+" 78%, #88929b);")
	}
	if c.RailText != "" {
		lines = append(lines, "--rail-ink: "+strings.ToLower(c.RailText)+";")
	}
	if c.RailActiveBg != "" {
		lines = append(lines, "--rail-current-bg: "+strings.ToLower(c.RailActiveBg)+";")
	}
	if c.RailActiveText != "" {
		lines = append(lines, "--rail-current-ink: "+strings.ToLower(c.RailActiveText)+";")
	}
	if c.TopbarBg != "" {
		v := strings.ToLower(c.TopbarBg)
		lines = append(lines, "--topbar-bg: "+v+";")
		if c.SearchBg == "" {
			lines = append(lines, "--search-bg: color-mix(in srgb, "+v+" 88%, #ffffff);")
			lines = append(lines, "--search-hover-bg: color-mix(in srgb, "+v+" 80%, #ffffff);")
		}
		if c.SearchLine == "" {
			lines = append(lines, "--search-line: color-mix(in srgb, "+v+" 72%, #9aa5b1);")
		}
	}
	if c.SearchBg != "" {
		sv := strings.ToLower(c.SearchBg)
		lines = append(lines, "--search-bg: "+sv+";")
		lines = append(lines, "--search-hover-bg: color-mix(in srgb, "+sv+" 92%, #6b7280);")
	}
	if c.SearchLine != "" {
		lines = append(lines, "--search-line: "+strings.ToLower(c.SearchLine)+";")
	}
	if c.SearchInk != "" {
		lines = append(lines, "--search-ink: "+strings.ToLower(c.SearchInk)+";")
	} else if c.TopbarText != "" {
		lines = append(lines, "--search-ink: "+strings.ToLower(c.TopbarText)+";")
	}
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(b, "html:root[data-theme='%s'] {\n", mode)
	for _, l := range lines {
		b.WriteString("\t" + l + "\n")
	}
	b.WriteString("}\n")
	if c.TopbarText != "" || c.TopbarLine != "" {
		fmt.Fprintf(b, "html:root[data-theme='%s'] .topbar {\n", mode)
		if c.TopbarText != "" {
			fmt.Fprintf(b, "\tcolor: %s;\n", strings.ToLower(c.TopbarText))
		}
		if c.TopbarLine != "" {
			fmt.Fprintf(b, "\tborder-bottom-color: %s;\n", strings.ToLower(c.TopbarLine))
		}
		b.WriteString("}\n")
	}
	if c.RailActiveBar != "" {
		fmt.Fprintf(b, "html:root[data-theme='%s'] .rail .rail-item[aria-current='true'] {\n\tbox-shadow: inset 3px 0 0 0 %s;\n}\n", mode, strings.ToLower(c.RailActiveBar))
	}
}

func writeLoginCSS(b *strings.Builder, mode string, l LoginTokens) {
	if l.Backdrop != "" {
		fmt.Fprintf(b, "html:root[data-theme='%s'] .public-root {\n\tbackground-color: %s;\n}\n", mode, strings.ToLower(l.Backdrop))
	}
	if l.BoxBg != "" || l.BoxBorder != "" || l.BoxRadius != "" {
		fmt.Fprintf(b, "html:root[data-theme='%s'] .public-box {\n", mode)
		if l.BoxBg != "" {
			fmt.Fprintf(b, "\tbackground-color: %s;\n", strings.ToLower(l.BoxBg))
		}
		if l.BoxBorder != "" {
			fmt.Fprintf(b, "\tborder: 1px solid %s;\n", strings.ToLower(l.BoxBorder))
		}
		if l.BoxRadius != "" {
			fmt.Fprintf(b, "\tborder-radius: %s;\n", l.BoxRadius)
		}
		fmt.Fprintf(b, "\tpadding: 28px;\n}\n")
	}
}

func writeCallerCSS(b *strings.Builder, mode string, c CallerTokens, fonts FontStacks) {
	pairs := [][2]string{
		{"--np-bg", c.Bg},
		{"--np-canvas", c.Canvas},
		{"--np-raised", c.Raised},
		{"--np-fill", c.Fill},
		{"--np-hover", c.Hover},
		{"--np-pressed", c.Pressed},
		{"--np-ink", c.Ink},
		{"--np-ink-2", c.Ink2},
		{"--np-ink-3", c.Ink3},
		{"--np-line", c.Line},
		{"--np-line-strong", c.LineStrong},
		{"--np-tint", c.Tint},
		{"--np-lime", c.Lime},
		{"--np-lime-hover", c.LimeHover},
		{"--np-on-lime", c.OnLime},
		{"--np-lime-ink", c.LimeInk},
		{"--np-red", c.Red},
		{"--np-red-hover", c.RedHover},
		{"--np-on-red", c.OnRed},
		{"--np-red-ink", c.RedInk},
		{"--np-amber", c.Amber},
		{"--np-focus", c.Focus},
		{"--np-radius-s", c.RadiusS},
		{"--np-radius-m", c.RadiusM},
		{"--np-radius-l", c.RadiusL},
	}
	var lines []string
	if fonts.Display != "" {
		lines = append(lines, "--np-font-display: "+fonts.Display+";")
	} else if fonts.Sans != "" {
		lines = append(lines, "--np-font-display: "+fonts.Sans+";")
	}
	if fonts.Sans != "" {
		lines = append(lines, "--np-font-text: "+fonts.Sans+";")
	}
	for _, p := range pairs {
		if p[1] != "" {
			lines = append(lines, p[0]+": "+strings.ToLower(p[1])+";")
		}
	}
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(b, "html:root[data-theme='%s']:where(:has(.np-app, .np-mini-root)) {\n", mode)
	for _, l := range lines {
		b.WriteString("\t" + l + "\n")
	}
	b.WriteString("}\n")
}
