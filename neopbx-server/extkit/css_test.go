package extkit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	for _, want := range []string{"--rail-bg: #1e2328;", "[aria-current='true']", "@media (prefers-contrast: more)"} {
		if !strings.Contains(out, want) {
			t.Errorf("sanitized output missing %q:\n%s", want, out)
		}
	}
}

func TestGuardCSSLocksProtectedSurfaces(t *testing.T) {
	css := GuardCSS()
	for _, want := range []string{
		":root[data-theme='light'] .viewing-banner",
		":root[data-theme='dark'] .viewing-banner",
		"[data-testid='emergency-only']",
		"[role='dialog']",
		"[role='alertdialog']",
		"[data-theme-reset]",
		"[data-theme-protected]",
		"background-color: #fff6e5 !important;",
		"background-color: #2b2316 !important;",
		"color: #14171a !important;",
		"color: #eef2f5 !important;",
		"visibility: visible !important;",
		"opacity: 1 !important;",
		"pointer-events: auto !important;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("GuardCSS missing %q", want)
		}
	}
}
