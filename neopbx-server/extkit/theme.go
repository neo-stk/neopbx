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

var defaultLightPalette = branding.Palette{
	"bgPrimary":       "#ffffff",
	"bgSecondary":     "#f3f4f4",
	"bgTertiary":      "#e8ebeb",
	"bgElevated":      "#ffffff",
	"textPrimary":     "#1b1e1f",
	"textSecondary":   "#566064",
	"borderPrimary":   "#7e888b",
	"borderSecondary": "#dde1e2",
	"accentBlue":      "#1b62cf",
	"accentBlueHover": "#1854b3",
	"accentGreen":     "#1c793b",
	"accentRed":       "#b3261e",
	"accentRedHover":  "#8c1d17",
	"accentYellow":    "#875b00",
	"accentPurple":    "#4a5a62",
}

var defaultDarkPalette = branding.Palette{
	"bgPrimary":       "#141616",
	"bgSecondary":     "#1b1e1e",
	"bgTertiary":      "#262a2a",
	"bgElevated":      "#1f2323",
	"textPrimary":     "#e4e7e7",
	"textSecondary":   "#a3abad",
	"borderPrimary":   "#6a7474",
	"borderSecondary": "#2c3131",
	"accentBlue":      "#58a6ff",
	"accentBlueHover": "#79b8ff",
	"accentGreen":     "#72c98c",
	"accentRed":       "#ff8f80",
	"accentRedHover":  "#ffaba0",
	"accentYellow":    "#e3b85a",
	"accentPurple":    "#a9bcc4",
}

func resolvedGuardPalette(in branding.Palette, dark bool) branding.Palette {
	fallback := defaultLightPalette
	if dark {
		fallback = defaultDarkPalette
	}
	out := fallback.Clone()
	derived := in.Derive(dark)
	for k := range out {
		v := strings.ToLower(strings.TrimSpace(in[k]))
		if !branding.IsHexColor(v) {
			v = strings.ToLower(strings.TrimSpace(derived[k]))
		}
		if branding.IsHexColor(v) {
			out[k] = v
		}
	}
	return out
}

// GuardCSS is served from /css/theme-guard.css while a package theme is active.
// It re-binds protected UI surfaces to the server's standard or brand palette
// (leaving layer numbers, high-contrast mode, and forced colours untouched) and
// locks visibility and pointer interactivity so theme styles cannot hide or
// disable emergency screens, viewing-as banners, dialogs, or reset controls.
func GuardCSS(base branding.Palettes) string {
	light := resolvedGuardPalette(base.Light, false)
	dark := resolvedGuardPalette(base.Dark, true)
	lightOnAccent := light.OnAccent()
	darkOnAccent := dark.OnAccent()
	var b strings.Builder
	b.WriteString("/* NeoPBX protected UI stylesheet */\n")
	b.WriteString("@media (forced-colors: none) {\n")
	writeGuardPaletteBlock(&b, "light", light, lightOnAccent, "#cdd3cb",
		"#ffffff", "#ffffff", "#f3f5f2", "#eef1ec", "#e3e7e1", "#ededed", "#dfe0e0",
		"#1b1e1f", "#59615d", "#636c67", "#ffffff", "#e4e8e2", "#cdd3cb",
		"#c0272d", "#a82127", "#931c21", "#ffffff", "#b3232a", "#9a5b00", "#1f6feb")
	writeGuardPaletteBlock(&b, "dark", dark, darkOnAccent, "#3d4645",
		"#141616", "#1b1e1e", "#1e2222", "#232828", "#2a3030", "#2f3131", "#3c3e3e",
		"#e4e7e7", "#a3abaa", "#8a9492", "#141616", "#2b3231", "#3d4645",
		"#d93036", "#c62a30", "#b2252a", "#ffffff", "#ff8a86", "#f0a43a", "#58a6ff")
	b.WriteString("\thtml:root [data-testid='emergency-only'] {\n")
	b.WriteString("\t\tbackground-color: var(--np-bg);\n")
	b.WriteString("\t\tcolor: var(--np-ink);\n")
	b.WriteString("\t}\n")
	b.WriteString("}\n\n")
	b.WriteString(`[data-theme-protected]:not([hidden]),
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
`)
	return b.String()
}

func writeGuardPaletteBlock(
	b *strings.Builder,
	mode string,
	pal branding.Palette,
	onAccent, floatLine string,
	npBg, npRaised, npFill, npHover, npPressed, npFace, npFaceHover string,
	npInk, npInk2, npInk3, npInverse, npLine, npLineStrong string,
	npRed, npRedHover, npRedPressed, npOnRed, npRedInk, npAmber, npFocus string,
) {
	targets := []string{
		"[data-theme-protected]",
		".viewing-banner",
		"[data-testid='emergency-only']",
		".modal-overlay",
		".sheet-layer",
		"[role='dialog']",
		"[role='alertdialog']",
		"[data-theme-reset]",
	}
	prefix := fmt.Sprintf("\t:root[data-theme='%s']:not([data-a11y-more-contrast='true']) ", mode)
	for i, sel := range targets {
		b.WriteString(prefix)
		b.WriteString(sel)
		if i < len(targets)-1 {
			b.WriteString(",\n")
		} else {
			b.WriteString(" {\n")
		}
	}
	vars := [][2]string{
		{"--bg-primary", pal["bgPrimary"]},
		{"--bg-secondary", pal["bgSecondary"]},
		{"--bg-tertiary", pal["bgTertiary"]},
		{"--bg-elevated", pal["bgElevated"]},
		{"--text-primary", pal["textPrimary"]},
		{"--text-secondary", pal["textSecondary"]},
		{"--border-primary", pal["borderPrimary"]},
		{"--border-secondary", pal["borderSecondary"]},
		{"--accent-blue", pal["accentBlue"]},
		{"--accent-blue-hover", pal["accentBlueHover"]},
		{"--accent-green", pal["accentGreen"]},
		{"--accent-red", pal["accentRed"]},
		{"--accent-red-hover", pal["accentRedHover"]},
		{"--accent-yellow", pal["accentYellow"]},
		{"--accent-purple", pal["accentPurple"]},
		{"--bg", pal["bgPrimary"]},
		{"--bg-subtle", pal["bgSecondary"]},
		{"--hover", pal["bgTertiary"]},
		{"--bg-float", pal["bgElevated"]},
		{"--text", pal["textPrimary"]},
		{"--text-muted", pal["textSecondary"]},
		{"--border", pal["borderPrimary"]},
		{"--rule", pal["borderSecondary"]},
		{"--accent", pal["accentBlue"]},
		{"--accent-hover", pal["accentBlueHover"]},
		{"--on-accent", onAccent},
		{"--success", pal["accentGreen"]},
		{"--danger", pal["accentRed"]},
		{"--danger-hover", pal["accentRedHover"]},
		{"--warning", pal["accentYellow"]},
		{"--info", pal["accentPurple"]},
		{"--focus", pal["accentBlue"]},
		{"--float-line", floatLine},
		{"--btn-ink", pal["accentBlue"]},
		{"--btn-primary-bg", pal["accentBlue"]},
		{"--btn-primary-hover", pal["accentBlueHover"]},
		{"--btn-primary-ink", onAccent},
		{"--np-bg", npBg},
		{"--ui-bg", npBg},
		{"--np-raised", npRaised},
		{"--ui-raised", npRaised},
		{"--np-fill", npFill},
		{"--ui-fill", npFill},
		{"--np-hover", npHover},
		{"--ui-hover", npHover},
		{"--np-pressed", npPressed},
		{"--ui-pressed", npPressed},
		{"--np-face", npFace},
		{"--np-face-hover", npFaceHover},
		{"--np-ink", npInk},
		{"--ui-ink", npInk},
		{"--np-ink-2", npInk2},
		{"--ui-ink-2", npInk2},
		{"--np-ink-3", npInk3},
		{"--ui-ink-3", npInk3},
		{"--np-inverse", npInverse},
		{"--ui-inverse", npInverse},
		{"--np-line", npLine},
		{"--ui-line", npLine},
		{"--np-line-strong", npLineStrong},
		{"--ui-line-strong", npLineStrong},
		{"--np-red", npRed},
		{"--np-red-hover", npRedHover},
		{"--np-red-pressed", npRedPressed},
		{"--np-on-red", npOnRed},
		{"--np-red-ink", npRedInk},
		{"--ui-red-ink", npRedInk},
		{"--np-amber", npAmber},
		{"--ui-amber", npAmber},
		{"--np-focus", npFocus},
	}
	for _, kv := range vars {
		fmt.Fprintf(b, "\t\t%s: %s;\n", kv[0], kv[1])
	}
	b.WriteString("\t}\n")
	// Keep the theme-reset button in normal protected text colour so it stays
	// readable on any theme without clashing with the active theme's link blue.
	fmt.Fprintf(b, "\t:root[data-theme='%s']:not([data-a11y-more-contrast='true']) [data-theme-reset] {\n", mode)
	fmt.Fprintf(b, "\t\t--btn-ink: %s;\n", pal["textPrimary"])
	fmt.Fprintf(b, "\t\tcolor: %s;\n", pal["textPrimary"])
	b.WriteString("\t}\n")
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
		if c.TopbarLine != "" {
			lines = append(lines, "--theme-topbar-line: "+strings.ToLower(c.TopbarLine)+";")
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
	}
	if c.RailText != "" {
		lines = append(lines, "--rail-ink: "+strings.ToLower(c.RailText)+";")
	}
	if c.RailActiveBg != "" {
		lines = append(lines, "--rail-current-bg: "+strings.ToLower(c.RailActiveBg)+";")
	}
	if c.RailActiveText != "" {
		lines = append(lines, "--rail-current-ink: "+strings.ToLower(c.RailActiveText)+";")
	} else if c.RailText != "" {
		lines = append(lines, "--rail-current-ink: "+strings.ToLower(c.RailText)+";")
	}
	if c.RailActiveBar != "" {
		lines = append(lines, "--np-rail-bar: "+strings.ToLower(c.RailActiveBar)+";")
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
	if c.RailBg != "" {
		v := strings.ToLower(c.RailBg)
		fmt.Fprintf(b, "html:root[data-theme='%s'] .rail {\n\tborder-inline-end-color: color-mix(in srgb, %s 82%%, #88929b);\n}\n", mode, v)
	}
	if c.RailText != "" {
		fmt.Fprintf(b, "html:root[data-theme='%s'] .rail .rail-item:focus-visible {\n\toutline-color: %s;\n}\n", mode, strings.ToLower(c.RailText))
	}
	if c.TopbarBg != "" || c.TopbarLine != "" {
		fmt.Fprintf(b, "html:root[data-theme='%s'] .topbar,\nhtml:root[data-theme='%s'] .area-nav-head {\n", mode, mode)
		if c.TopbarBg != "" {
			fmt.Fprintf(b, "\tbackground-color: %s;\n", strings.ToLower(c.TopbarBg))
		}
		if c.TopbarLine != "" {
			fmt.Fprintf(b, "\tborder-bottom-color: %s;\n", strings.ToLower(c.TopbarLine))
		}
		b.WriteString("}\n")
		topbarLine := strings.ToLower(c.TopbarLine)
		if topbarLine == "" && c.TopbarBg != "" {
			topbarLine = fmt.Sprintf("color-mix(in srgb, %s 82%%, #88929b)", strings.ToLower(c.TopbarBg))
		}
		if topbarLine != "" {
			fmt.Fprintf(b, "html:root[data-theme='%s'] .area-nav-head {\n\tmargin-inline-end: -1px;\n\tborder-inline-end: 1px solid %s;\n}\n", mode, topbarLine)
		}
	}
	if c.TopbarText != "" {
		tt := strings.ToLower(c.TopbarText)
		kbdColor := tt
		if c.SearchInk != "" {
			kbdColor = strings.ToLower(c.SearchInk)
		}
		fmt.Fprintf(b, "html:root[data-theme='%s'] .topbar,\nhtml:root[data-theme='%s'] .area-nav-head .site-name {\n\tcolor: %s;\n}\n", mode, mode, tt)
		fmt.Fprintf(b, "html:root[data-theme='%s'] .topbar .search-keys kbd {\n\tcolor: %s;\n}\n", mode, kbdColor)
		fmt.Fprintf(b, "html:root[data-theme='%s'] .topbar .topbar-icon-btn,\nhtml:root[data-theme='%s'] .topbar .topbar-right > .notif-anchor > .icon-btn,\nhtml:root[data-theme='%s'] .topbar .topbar-right > .icon-btn {\n\tcolor: %s;\n}\n", mode, mode, mode, tt)
		fmt.Fprintf(b, "html:root[data-theme='%s'] .topbar .search-trigger:focus-visible,\nhtml:root[data-theme='%s'] .topbar .topbar-icon-btn:focus-visible,\nhtml:root[data-theme='%s'] .topbar .topbar-right > .notif-anchor > .icon-btn:focus-visible,\nhtml:root[data-theme='%s'] .topbar .topbar-right > .icon-btn:focus-visible {\n\toutline-color: %s;\n}\n", mode, mode, mode, mode, tt)
		if c.TopbarBg != "" {
			tb := strings.ToLower(c.TopbarBg)
			fmt.Fprintf(b, "html:root[data-theme='%s'] .topbar .topbar-icon-btn:hover,\nhtml:root[data-theme='%s'] .topbar .topbar-right > .notif-anchor > .icon-btn:hover,\nhtml:root[data-theme='%s'] .topbar .topbar-right > .icon-btn:hover {\n\tbackground-color: color-mix(in srgb, %s 82%%, %s);\n\tcolor: %s;\n}\n", mode, mode, mode, tb, tt, tt)
		}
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
	pairs := []struct {
		np, ui, val string
	}{
		{"--np-bg", "--ui-bg", c.Bg},
		{"--np-canvas", "", c.Canvas},
		{"--np-raised", "--ui-raised", c.Raised},
		{"--np-fill", "--ui-fill", c.Fill},
		{"--np-hover", "--ui-hover", c.Hover},
		{"--np-pressed", "--ui-pressed", c.Pressed},
		{"--np-ink", "--ui-ink", c.Ink},
		{"--np-ink-2", "--ui-ink-2", c.Ink2},
		{"--np-ink-3", "--ui-ink-3", c.Ink3},
		{"--np-line", "--ui-line", c.Line},
		{"--np-line-strong", "--ui-line-strong", c.LineStrong},
		{"--np-tint", "", c.Tint},
		{"--np-lime", "", c.Lime},
		{"--np-lime-hover", "", c.LimeHover},
		{"--np-on-lime", "", c.OnLime},
		{"--np-lime-ink", "", c.LimeInk},
		{"--np-red", "", c.Red},
		{"--np-red-hover", "", c.RedHover},
		{"--np-on-red", "", c.OnRed},
		{"--np-red-ink", "--ui-red-ink", c.RedInk},
		{"--np-amber", "--ui-amber", c.Amber},
		{"--np-focus", "", c.Focus},
		{"--np-radius-s", "", c.RadiusS},
		{"--np-radius-m", "", c.RadiusM},
		{"--np-radius-l", "", c.RadiusL},
	}
	var lines []string
	if fonts.Display != "" {
		lines = append(lines, "--np-font-display: "+fonts.Display+";", "--ui-font-display: "+fonts.Display+";")
	} else if fonts.Sans != "" {
		lines = append(lines, "--np-font-display: "+fonts.Sans+";", "--ui-font-display: "+fonts.Sans+";")
	}
	if fonts.Sans != "" {
		lines = append(lines, "--np-font-text: "+fonts.Sans+";", "--ui-font-text: "+fonts.Sans+";")
	}
	for _, p := range pairs {
		if p.val != "" {
			v := strings.ToLower(p.val)
			lines = append(lines, p.np+": "+v+";")
			if p.ui != "" {
				lines = append(lines, p.ui+": "+v+";")
			}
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
