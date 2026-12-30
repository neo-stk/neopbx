package extkit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
)

func TestSanitizeThemeCSSRejectsUnlistedConstructs(t *testing.T) {
	cases := []struct {
		name string
		css  string
	}{
		{"import", `@import "https://evil.example/a.css";`},
		{"font-face", `@font-face { font-family: X; src: url("x.woff2"); }`},
		{"url-bg", `.rail { background-color: url("https://evil.example/x.png"); }`},
		{"image-func", `.rail { background-color: image("x.png"); }`},
		{"src-func", `.rail { background-color: src("x.png"); }`},
		{"var-func", `.rail { color: var(--text); }`},
		{"calc-func", `.rail { border-radius: calc(2px + 2px); }`},
		{"backslash-escape", `.rail { color: \72 ed; }`},
		{"important", `.rail { color: #ffffff !important; }`},
		{"important-spaced", `.rail { color: #ffffff ! important; }`},
		{"repeated-selector", `.rail.rail.rail { color: #112233; }`},
		{"descendant-deep", `.rail .rail-item .brand-name { color: #112233; }`},
		{"two-attrs", `.rail[dir='ltr'][data-theme='light'] { color: #112233; }`},
		{"viewing-banner", `.viewing-banner { color: #000000; }`},
		{"role-dialog", `[role=dialog] { color: #000000; }`},
		{"role-alertdialog", `[role='alertdialog'] { color: #000000; }`},
		{"emergency-only", `[data-testid='emergency-only'] { color: #000000; }`},
		{"theme-reset", `[data-theme-reset] { color: #000000; }`},
		{"input-keylog", `input[value^="a"] { background-color: #ffffff; }`},
		{"input-bare", `input { color: #000000; }`},
		{"textarea-bare", `textarea { color: #000000; }`},
		{"select-bare", `select { color: #000000; }`},
		{"form-bare", `form { color: #000000; }`},
		{"has-pseudo", `.rail:has(.topbar) { color: #000000; }`},
		{"before-pseudo", `.rail::before { color: #000000; }`},
		{"universal", `* { color: #000000; }`},
		{"var-bg-subtle", `:root[data-theme='light'] { --bg-subtle: #000000; }`},
		{"var-warning", `:root[data-theme='light'] { --warning: #000000; }`},
		{"var-text", `:root[data-theme='light'] { --text: #ffffff; }`},
		{"var-layer-dialog", `:root[data-theme='light'] { --layer-dialog: 0; }`},
		{"var-layer-topbar", `:root[data-theme='light'] { --layer-topbar: 0; }`},
		{"var-layer-menu", `:root[data-theme='light'] { --layer-menu: 0; }`},
		{"var-layer-search", `:root[data-theme='light'] { --layer-search: 0; }`},
		{"var-on-accent", `:root[data-theme='dark'] { --on-accent: #111111; }`},
		{"var-np-bg", `:root[data-theme='light'] { --np-bg: #111111; }`},
		{"var-np-ink", `:root[data-theme='dark'] { --np-ink: #111111; }`},
		{"var-np-red", `:root[data-theme='light'] { --np-red: #111111; }`},
		{"var-danger-on-ui", `.rail { --danger: #ffffff; }`},
		{"mixed-root-and-ui", `:root[data-theme='light'], .rail { --rail-bg: #112233; }`},
		{"multiline-string-lf", ":root[data-theme='light'] { --font-sans: 'foo\nbar'; }"},
		{"multiline-string-cr", ":root[data-theme='light'] { --font-sans: 'foo\rbar'; }"},
		{"unclosed-string", ":root[data-theme='light'] { --font-sans: 'foo; }"},
		{"shadow-huge-blur", `.rail { box-shadow: 0 0 99px #000000; }`},
		{"shadow-huge-offset", `.rail { box-shadow: 20px 0 2px #000000; }`},
		{"shadow-huge-spread", `.rail { box-shadow: 0 0 2px 20px #000000; }`},
		{"shadow-three-layers", `.rail { box-shadow: 0 1px 1px #000, 0 2px 2px #111, 0 3px 3px #222; }`},
		{"outline-too-wide", `.rail { outline: 8px solid #000000; }`},
		{"border-too-wide", `.rail { border-width: 10px; }`},
		{"radius-too-large", `.rail { border-radius: 80px; }`},
		{"transition", `.rail { transition: opacity 2s linear; }`},
		{"position-fixed", `.rail { position: fixed; }`},
		{"z-index", `.rail { z-index: 9999; }`},
		{"display-none", `.rail { display: none; }`},
		{"visibility-hidden", `.rail { visibility: hidden; }`},
		{"opacity-zero", `.rail { opacity: 0; }`},
		{"pointer-events", `.rail { pointer-events: none; }`},
		{"content-prop", `.rail { content: "fake"; }`},
		{"font-size-zero", `.rail { font-size: 0px; }`},
		{"html-delimiter", `.rail { color: #fff; } </style><script>alert(1)</script>`},
		{"media-evil", `@media (min-color: 1) { .rail { color: #fff; } }`},
		{"unclosed-comment", `/* oops .rail { color: #fff; }`},
		{"color-name", `.rail { color: red; }`},
	}
	for _, tc := range cases {
		if out, err := SanitizeThemeCSS(tc.css); err == nil {
			t.Errorf("%s: expected rejection, got %q", tc.name, out)
		}
	}
}

func TestSanitizeThemeCSSAcceptsValidRulesAndSlateCyan(t *testing.T) {
	slateRaw, err := os.ReadFile(filepath.Join("..", "..", "examples", "themes", "slate-cyan", "styles", "theme.css"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SanitizeThemeCSS(string(slateRaw)); err != nil {
		t.Fatalf("Slate Cyan CSS rejected: %v", err)
	}

	okCSS := `
		:root[data-theme='light'] {
			--rail-bg: #1e2328;
			--rail-ink: #e8ecef;
			--radius: 4px;
			--font-sans: 'IBM Plex Sans', system-ui, sans-serif;
		}
		.rail .rail-item[aria-current="true"] {
			background-color: #0077a8;
			border-radius: 4px;
		}
		@media (prefers-contrast: more) {
			.topbar .search-trigger {
				outline: 2px solid #ffffff;
				outline-offset: -2px;
			}
		}
	`
	out, err := SanitizeThemeCSS(okCSS)
	if err != nil {
		t.Fatalf("expected valid CSS to pass, got %v", err)
	}
	for _, want := range []string{"--rail-bg: #1e2328;", "--rail-ink: #e8ecef;", "[aria-current='true']", "@media (prefers-contrast: more)"} {
		if !strings.Contains(out, want) {
			t.Errorf("sanitized output missing %q:\n%s", want, out)
		}
	}
}

func TestSanitizerEnforcesPairedBarVariablesAndContrast(t *testing.T) {
	bad := []struct {
		name string
		css  string
	}{
		{"light-rail-bg-only", `:root[data-theme='light'] { --rail-bg: #111111; }`},
		{"dark-rail-bg-only", `:root[data-theme='dark'] { --rail-bg: #ffffff; }`},
		{"light-topbar-bg-only", `:root[data-theme='light'] { --topbar-bg: #111111; }`},
		{"dark-topbar-bg-only", `:root[data-theme='dark'] { --topbar-bg: #f8f9fa; }`},
		{"light-search-bg-only", `:root[data-theme='light'] { --search-bg: #111111; }`},
		{"dark-search-bg-only", `:root[data-theme='dark'] { --search-bg: #ffffff; }`},
		{"light-rail-current-bg-only", `:root[data-theme='light'] { --rail-current-bg: #111111; }`},
		{"dark-rail-current-bg-only", `:root[data-theme='dark'] { --rail-current-bg: #ffffff; }`},
		{"light-rail-hover-bg-only", `:root[data-theme='light'] { --rail-hover-bg: #ffffff; }`},
		{"dark-rail-hover-bg-only", `:root[data-theme='dark'] { --rail-hover-bg: #111111; }`},
		{"light-search-hover-bg-only", `:root[data-theme='light'] { --search-hover-bg: #ffffff; }`},
		{"dark-search-hover-bg-only", `:root[data-theme='dark'] { --search-hover-bg: #111111; }`},
		{"low-contrast-rail-hover", `:root[data-theme='light'] { --rail-bg: #27292b; --rail-ink: #d4d8dc; --rail-hover-bg: #cccccc; }`},
		{"low-contrast-search-hover", `:root[data-theme='dark'] { --search-bg: #ffffff; --search-ink: #171c20; --search-hover-bg: #222222; }`},
		{"ink-without-bg", `:root[data-theme='light'] { --rail-ink: #ffffff; }`},
		{"low-contrast-rail", `:root[data-theme='light'] { --rail-bg: #222222; --rail-ink: #333333; }`},
		{"low-contrast-topbar", `:root[data-theme='dark'] { --topbar-bg: #f0f0f0; --theme-topbar-text: #cccccc; }`},
		{"low-contrast-search", `:root[data-theme='light'] { --search-bg: #ffffff; --search-ink: #eeeeee; }`},
		{"low-contrast-rail-current", `:root[data-theme='dark'] { --rail-current-bg: #007db0; --rail-current-ink: #1a4b66; }`},
		{"transparent-bar-bg", `:root[data-theme='light'] { --topbar-bg: transparent; --theme-topbar-text: #ffffff; }`},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if out, err := SanitizeThemeCSS(tc.css); err == nil {
				t.Fatalf("expected %s rejected, got:\n%s", tc.name, out)
			}
		})
	}

	good := `
		:root[data-theme='light'] {
			--rail-bg: #27292b;
			--rail-hover-bg: #32363a;
			--rail-ink: #d4d8dc;
			--rail-current-bg: #007db0;
			--rail-current-ink: #ffffff;
			--topbar-bg: #27292b;
			--theme-topbar-text: #ffffff;
			--search-bg: #363a3e;
			--search-hover-bg: #3f444a;
			--search-ink: #e8ecef;
		}
		:root[data-theme='dark'] {
			--rail-bg: #f4f6f8;
			--rail-hover-bg: #e6eaee;
			--rail-ink: #171c20;
			--rail-current-bg: #006a9c;
			--rail-current-ink: #ffffff;
			--topbar-bg: #f4f6f8;
			--theme-topbar-text: #171c20;
			--search-bg: #ffffff;
			--search-hover-bg: #edf1f4;
			--search-ink: #171c20;
		}
	`
	if _, err := SanitizeThemeCSS(good); err != nil {
		t.Fatalf("expected paired high-contrast bar vars accepted, got: %v", err)
	}
}

func TestSanitizerBlocksEveryProtectedVariable(t *testing.T) {
	protected := []string{
		"--bg", "--bg-subtle", "--bg-float", "--text", "--text-muted",
		"--border", "--rule", "--warning", "--danger", "--accent", "--on-accent",
		"--float-line", "--np-bg", "--np-ink", "--np-ink-2", "--np-red",
		"--layer-topbar", "--layer-dialog", "--layer-menu", "--layer-search",
	}
	for _, mode := range []string{"light", "dark"} {
		for _, v := range protected {
			css := ":root[data-theme='" + mode + "'] { " + v + ": #112233; }"
			if out, err := SanitizeThemeCSS(css); err == nil {
				t.Errorf("%s %s: expected rejection, got %q", mode, v, out)
			}
		}
	}
}

func TestGuardCSSPreservesBrandAndSkipsLayersAndForcedColors(t *testing.T) {
	brand := branding.Palettes{
		Light: branding.Palette{
			"bgPrimary":       "#fafafa",
			"bgSecondary":     "#f0f2f4",
			"bgTertiary":      "#e3e7ea",
			"bgElevated":      "#ffffff",
			"textPrimary":     "#122026",
			"textSecondary":   "#42525a",
			"borderPrimary":   "#64747c",
			"borderSecondary": "#cfd8dc",
			"accentBlue":      "#0d5c75",
			"accentGreen":     "#1b6e3c",
			"accentRed":       "#b3261e",
			"accentYellow":    "#7e5400",
			"accentPurple":    "#3b5260",
		}.Derive(false),
		Dark: branding.Palette{
			"bgPrimary":       "#101417",
			"bgSecondary":     "#171c20",
			"bgTertiary":      "#22292f",
			"bgElevated":      "#1c2227",
			"textPrimary":     "#edf1f3",
			"textSecondary":   "#a6b4bd",
			"borderPrimary":   "#6d7b85",
			"borderSecondary": "#313b44",
			"accentBlue":      "#5bc0eb",
			"accentGreen":     "#6bcf93",
			"accentRed":       "#ff8f80",
			"accentYellow":    "#f0be59",
			"accentPurple":    "#a8bcc8",
		}.Derive(true),
	}
	css := GuardCSS(brand)
	for _, want := range []string{
		"@media (forced-colors: none)",
		":root[data-theme='light']:not([data-a11y-more-contrast='true']) .viewing-banner",
		":root[data-theme='dark']:not([data-a11y-more-contrast='true']) .viewing-banner",
		"[data-testid='emergency-only']",
		"[role='dialog']",
		"[role='alertdialog']",
		"[data-theme-reset]",
		"[data-theme-protected]",
		"html:root [data-testid='emergency-only']",
		"--bg-subtle: #f0f2f4;",
		"--bg-subtle: #171c20;",
		"--text: #122026;",
		"--text: #edf1f3;",
		"--warning: #7e5400;",
		"--accent: #0d5c75;",
		"visibility: visible !important;",
		"opacity: 1 !important;",
		"pointer-events: auto !important;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("GuardCSS missing %q", want)
		}
	}
	for _, forbid := range []string{"--layer-topbar", "--layer-dialog", "#fff6e5", "#2b2316"} {
		if strings.Contains(css, forbid) {
			t.Errorf("GuardCSS must not contain %q", forbid)
		}
	}
}
