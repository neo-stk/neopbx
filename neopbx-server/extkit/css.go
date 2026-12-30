package extkit

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
)

// allowedBaseSelectors is the fixed set of UI parts a theme stylesheet may
// style. Each selector matches one entry with at most one attribute selector
// from allowedAttrSelectors.
var allowedBaseSelectors = map[string]bool{
	".rail":                   true,
	".rail-item":              true,
	".rail .rail-item":        true,
	".topbar":                 true,
	".search-trigger":         true,
	".topbar .search-trigger": true,
	".nav-rail":               true,
	".nav-item":               true,
	".sidebar":                true,
	".subnav":                 true,
	".page-head":              true,
	".section-head":           true,
	".brand-mark":             true,
	".brand-name":             true,
	".public-root":            true,
	".public-box":             true,
	".np-app":                 true,
	".np-dialpad":             true,
	".np-key":                 true,
	".np-call-card":           true,
}

// allowedRootSelectors may declare only the variables in allowedVarValidators.
var allowedRootSelectors = map[string]bool{
	":root[data-theme='light']": true,
	":root[data-theme='dark']":  true,
}

// allowedAttrSelectors lists the single normalized attribute selector that may
// be appended to an entry in allowedBaseSelectors.
var allowedAttrSelectors = map[string]bool{
	"data-theme='light'":    true,
	"data-theme='dark'":     true,
	"aria-current='true'":   true,
	"aria-current='page'":   true,
	"aria-selected='true'":  true,
	"aria-selected='false'": true,
	"aria-expanded='true'":  true,
	"aria-expanded='false'": true,
	"dir='ltr'":             true,
	"dir='rtl'":             true,
}

type valueValidator func(string) bool

var allowedVarValidators = map[string]valueValidator{
	"--rail-bg":           isSafeColorNoCurrent,
	"--rail-ink":          isSafeColorNoCurrent,
	"--rail-line":         isSafeColorNoCurrent,
	"--rail-current-bg":   isSafeColorNoCurrent,
	"--rail-current-ink":  isSafeColorNoCurrent,
	"--rail-hover-bg":     isSafeColorNoCurrent,
	"--topbar-bg":         isSafeColorNoCurrent,
	"--theme-topbar-text": isSafeColorNoCurrent,
	"--search-bg":         isSafeColorNoCurrent,
	"--search-ink":        isSafeColorNoCurrent,
	"--search-hover-bg":   isSafeColorNoCurrent,
	"--search-line":       isSafeColorNoCurrent,
	"--series-1":          isSafeColorNoCurrent,
	"--series-2":          isSafeColorNoCurrent,
	"--series-3":          isSafeColorNoCurrent,
	"--shell-radius":      isSafeRadiusToken,
	"--search-radius":     isSafeRadiusToken,
	"--radius":            isSafeRadiusToken,
	"--radius-s":          isSafeRadiusToken,
	"--radius-m":          isSafeRadiusToken,
	"--radius-l":          isSafeRadiusToken,
	"--font-sans":         isSafeFontValue,
	"--font-display":      isSafeFontValue,
	"--font-mono":         isSafeFontValue,
}

var allowedPropValidators = map[string]valueValidator{
	"color":                      isSafeColor,
	"background-color":           isSafeColor,
	"border-color":               isSafeColor,
	"border-top-color":           isSafeColor,
	"border-right-color":         isSafeColor,
	"border-bottom-color":        isSafeColor,
	"border-left-color":          isSafeColor,
	"outline-color":              isSafeColor,
	"accent-color":               isSafeColor,
	"fill":                       isSafeColor,
	"stroke":                     isSafeColor,
	"text-decoration-color":      isSafeColor,
	"border-width":               isSafeBorderWidth,
	"border-top-width":           isSafeBorderWidth,
	"border-right-width":         isSafeBorderWidth,
	"border-bottom-width":        isSafeBorderWidth,
	"border-left-width":          isSafeBorderWidth,
	"outline-width":              isSafeBorderWidth,
	"border-style":               isSafeBorderStyle,
	"outline-style":              isSafeBorderStyle,
	"border":                     isSafeBorderShorthand,
	"border-top":                 isSafeBorderShorthand,
	"border-right":               isSafeBorderShorthand,
	"border-bottom":              isSafeBorderShorthand,
	"border-left":                isSafeBorderShorthand,
	"outline":                    isSafeBorderShorthand,
	"outline-offset":             isSafeOutlineOffset,
	"border-radius":              isSafeRadiusList,
	"border-top-left-radius":     isSafeRadiusToken,
	"border-top-right-radius":    isSafeRadiusToken,
	"border-bottom-left-radius":  isSafeRadiusToken,
	"border-bottom-right-radius": isSafeRadiusToken,
	"box-shadow":                 isSafeBoxShadow,
	"font-weight":                isSafeFontWeight,
	"font-style":                 isSafeFontStyle,
	"letter-spacing":             isSafeLetterSpacing,
	"text-transform":             isSafeTextTransform,
	"text-decoration":            isSafeTextDecoration,
	"text-underline-offset":      isSafeUnderlineOffset,
	"font-variant-numeric":       isSafeFontVariantNumeric,
}

var (
	reMediaCond  = regexp.MustCompile(`^\(\s*(?:prefers-color-scheme\s*:\s*(?:light|dark)|prefers-reduced-motion\s*:\s*(?:no-preference|reduce)|prefers-contrast\s*:\s*(?:more|no-preference)|(?:min|max)-width\s*:\s*[0-9]+(?:\.[0-9]+)?px|pointer\s*:\s*(?:coarse|fine|none)|hover\s*:\s*(?:hover|none))\s*\)$`)
	reHexColor   = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	reRGBFunc    = regexp.MustCompile(`^rgba?\(\s*([0-9]{1,3})\s*,\s*([0-9]{1,3})\s*,\s*([0-9]{1,3})(?:\s*,\s*(0|1|0?\.[0-9]+))?\s*\)$`)
	rePx         = regexp.MustCompile(`^(-?[0-9]+(?:\.[0-9]+)?)px$`)
	reRem        = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)rem$`)
	reEm         = regexp.MustCompile(`^(-?[0-9]+(?:\.[0-9]+)?)em$`)
	reSafeFontCh = regexp.MustCompile(`^[a-zA-Z0-9 ,'"_-]+$`)
)

// SanitizeThemeCSS parses theme CSS and accepts only the fixed allowlist of
// selectors, custom properties, properties, and typed values. Any unrecognised
// construct is refused.
func SanitizeThemeCSS(raw string) (string, error) {
	if len(raw) > MaxCustomCSSBytes {
		return "", fmt.Errorf("custom CSS exceeds %d bytes", MaxCustomCSSBytes)
	}
	if !utf8.ValidString(raw) {
		return "", errors.New("custom CSS must be valid UTF-8")
	}
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("custom CSS contains null byte")
	}
	if strings.ContainsRune(raw, '\\') {
		return "", errors.New("custom CSS must not contain backslash escapes")
	}
	lowerRaw := strings.ToLower(raw)
	if strings.Contains(lowerRaw, "</style") || strings.Contains(lowerRaw, "<script") ||
		strings.Contains(lowerRaw, "<!--") || strings.Contains(lowerRaw, "-->") {
		return "", errors.New("custom CSS contains HTML markup delimiters")
	}
	stripped, err := stripCSSComments(raw)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	if err := parseCSSBlocks(stripped, 0, &out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}

func stripCSSComments(src string) (string, error) {
	var b strings.Builder
	b.Grow(len(src))
	inQuote := byte(0)
	for i := 0; i < len(src); i++ {
		ch := src[i]
		if inQuote != 0 {
			if ch == '\n' || ch == '\r' {
				return "", errors.New("CSS string literal must not span a line break")
			}
			b.WriteByte(ch)
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			inQuote = ch
			b.WriteByte(ch)
			continue
		}
		if ch == '/' && i+1 < len(src) && src[i+1] == '*' {
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return "", errors.New("unterminated CSS comment")
			}
			i += end + 3
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(ch)
	}
	if inQuote != 0 {
		return "", errors.New("unterminated CSS string literal")
	}
	return b.String(), nil
}

func parseCSSBlocks(src string, depth int, out *strings.Builder) error {
	if depth > 1 {
		return errors.New("CSS nesting exceeds maximum depth")
	}
	i := 0
	for i < len(src) {
		for i < len(src) && isCSSSpace(src[i]) {
			i++
		}
		if i >= len(src) {
			break
		}
		preludeStart := i
		inQuote := byte(0)
		for i < len(src) {
			ch := src[i]
			if inQuote != 0 {
				if ch == '\n' || ch == '\r' {
					return errors.New("CSS string literal must not span a line break")
				}
				if ch == inQuote {
					inQuote = 0
				}
				i++
				continue
			}
			if ch == '\'' || ch == '"' {
				inQuote = ch
				i++
				continue
			}
			if ch == '{' || ch == ';' || ch == '}' {
				break
			}
			i++
		}
		if i >= len(src) {
			return errors.New("unexpected end of CSS input")
		}
		prelude := strings.TrimSpace(src[preludeStart:i])
		delim := src[i]
		i++
		if delim == ';' {
			return fmt.Errorf("top-level CSS statement %q is not allowed", truncate(prelude, 48))
		}
		if delim == '}' {
			return errors.New("unexpected closing brace in CSS")
		}
		bodyStart := i
		braceDepth := 1
		inQuote = 0
		for i < len(src) && braceDepth > 0 {
			ch := src[i]
			if inQuote != 0 {
				if ch == '\n' || ch == '\r' {
					return errors.New("CSS string literal must not span a line break")
				}
				if ch == inQuote {
					inQuote = 0
				}
				i++
				continue
			}
			if ch == '\'' || ch == '"' {
				inQuote = ch
				i++
				continue
			}
			if ch == '{' {
				braceDepth++
			} else if ch == '}' {
				braceDepth--
				if braceDepth == 0 {
					break
				}
			}
			i++
		}
		if braceDepth != 0 {
			return errors.New("unclosed CSS block")
		}
		body := src[bodyStart:i]
		i++

		if strings.HasPrefix(prelude, "@") {
			if depth > 0 {
				return errors.New("nested @-rules are not allowed")
			}
			normMedia, err := validateMediaRule(prelude)
			if err != nil {
				return err
			}
			var inner strings.Builder
			if err := parseCSSBlocks(body, depth+1, &inner); err != nil {
				return err
			}
			if inner.Len() > 0 {
				out.WriteString(normMedia)
				out.WriteString(" {\n")
				out.WriteString(inner.String())
				out.WriteString("}\n")
			}
			continue
		}
		normSel, rootOnly, err := validateSelectorList(prelude)
		if err != nil {
			return err
		}
		decls, err := validateDeclarations(body, rootOnly)
		if err != nil {
			return err
		}
		if len(decls) == 0 {
			continue
		}
		out.WriteString(normSel)
		out.WriteString(" {\n")
		for _, d := range decls {
			out.WriteString("\t")
			out.WriteString(d.name)
			out.WriteString(": ")
			out.WriteString(d.value)
			out.WriteString(";\n")
		}
		out.WriteString("}\n")
	}
	return nil
}

func validateMediaRule(prelude string) (string, error) {
	lower := strings.ToLower(strings.TrimSpace(prelude))
	if !strings.HasPrefix(lower, "@media ") && !strings.HasPrefix(lower, "@media(") {
		return "", fmt.Errorf("at-rule %q is not allowed in theme CSS", truncate(prelude, 40))
	}
	rest := strings.TrimSpace(lower[len("@media"):])
	parts := strings.Split(rest, " and ")
	if len(parts) == 0 || len(parts) > 3 {
		return "", fmt.Errorf("invalid @media condition %q", truncate(prelude, 60))
	}
	norm := make([]string, 0, len(parts))
	for _, p := range parts {
		cond := strings.TrimSpace(p)
		if !reMediaCond.MatchString(cond) {
			return "", fmt.Errorf("@media condition %q is not allowed", cond)
		}
		norm = append(norm, cond)
	}
	return "@media " + strings.Join(norm, " and "), nil
}

func validateSelectorList(prelude string) (string, bool, error) {
	if prelude == "" {
		return "", false, errors.New("empty CSS selector")
	}
	rawParts, err := splitOutsideParens(prelude, ',')
	if err != nil {
		return "", false, err
	}
	out := make([]string, 0, len(rawParts))
	var rootCount int
	for _, p := range rawParts {
		sel, isRoot, err := validateSingleSelector(strings.TrimSpace(p))
		if err != nil {
			return "", false, err
		}
		if isRoot {
			rootCount++
		}
		out = append(out, sel)
	}
	if rootCount > 0 && rootCount != len(out) {
		return "", false, errors.New("cannot mix :root variable selectors with UI part selectors")
	}
	return strings.Join(out, ", "), rootCount > 0, nil
}

func validateSingleSelector(raw string) (string, bool, error) {
	if raw == "" {
		return "", false, errors.New("empty CSS selector")
	}
	collapsed := strings.Join(strings.Fields(raw), " ")
	// Extract at most one trailing attribute selector [name='val'].
	var attrNorm string
	base := collapsed
	if open := strings.IndexByte(collapsed, '['); open >= 0 {
		close := strings.IndexByte(collapsed[open:], ']')
		if close < 0 {
			return "", false, fmt.Errorf("unclosed attribute selector in %q", truncate(raw, 60))
		}
		endIdx := open + close + 1
		if endIdx != len(collapsed) {
			return "", false, fmt.Errorf("selector %q may only include one trailing attribute selector", truncate(raw, 60))
		}
		inner := strings.TrimSpace(collapsed[open+1 : endIdx-1])
		inner = strings.ReplaceAll(inner, `"`, `'`)
		inner = strings.ToLower(strings.Join(strings.Fields(inner), " "))
		inner = strings.ReplaceAll(inner, " = ", "=")
		inner = strings.ReplaceAll(inner, " =", "=")
		inner = strings.ReplaceAll(inner, "= ", "=")
		if !allowedAttrSelectors[inner] {
			return "", false, fmt.Errorf("attribute selector [%s] is not allowed in theme CSS", truncate(inner, 40))
		}
		attrNorm = "[" + inner + "]"
		base = strings.TrimSpace(collapsed[:open])
	}
	full := strings.ToLower(base) + attrNorm
	if allowedRootSelectors[full] {
		return full, true, nil
	}
	if !allowedBaseSelectors[strings.ToLower(base)] {
		return "", false, fmt.Errorf("selector %q is not in the allowed theme targets", truncate(raw, 60))
	}
	return strings.ToLower(base) + attrNorm, false, nil
}

type cssDecl struct {
	name, value string
}

func validateDeclarations(body string, rootOnly bool) ([]cssDecl, error) {
	parts, err := splitOutsideParens(body, ';')
	if err != nil {
		return nil, err
	}
	var out []cssDecl
	for _, p := range parts {
		item := strings.TrimSpace(p)
		if item == "" {
			continue
		}
		if strings.ContainsAny(item, "{}") {
			return nil, fmt.Errorf("nested rule inside declaration block %q is not allowed", truncate(item, 48))
		}
		colon := strings.IndexByte(item, ':')
		if colon <= 0 {
			return nil, fmt.Errorf("invalid CSS declaration %q", truncate(item, 48))
		}
		name := strings.ToLower(strings.TrimSpace(item[:colon]))
		val := strings.TrimSpace(item[colon+1:])
		if val == "" || strings.ContainsAny(val, "!<>{};\n\r") {
			return nil, fmt.Errorf("disallowed character in value for %q", name)
		}
		var check valueValidator
		var ok bool
		if rootOnly {
			check, ok = allowedVarValidators[name]
			if !ok {
				return nil, fmt.Errorf("variable %q is not allowed on %s", name, ":root")
			}
		} else {
			check, ok = allowedPropValidators[name]
			if !ok {
				return nil, fmt.Errorf("CSS property %q is not allowed in theme CSS", name)
			}
		}
		if !check(val) {
			return nil, fmt.Errorf("value %q is not valid for %q", truncate(val, 48), name)
		}
		out = append(out, cssDecl{name: name, value: val})
	}
	if rootOnly {
		if err := validateBarVarPairs(out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// barVarPairs pairs every chrome bar background custom property with its
// foreground ink so custom CSS cannot recolour a bar into unreadable contrast.
var barVarPairs = [][2]string{
	{"--rail-bg", "--rail-ink"},
	{"--rail-current-bg", "--rail-current-ink"},
	{"--topbar-bg", "--theme-topbar-text"},
	{"--search-bg", "--search-ink"},
}

// barHoverBgPairs pairs hover background variables with the foreground ink
// painted on top of them when hovered. Setting a hover background requires its
// paired ink in the same rule with >= 4.5:1 contrast.
var barHoverBgPairs = [][2]string{
	{"--rail-hover-bg", "--rail-ink"},
	{"--search-hover-bg", "--search-ink"},
}

func validateBarVarPairs(decls []cssDecl) error {
	vals := make(map[string]string, len(decls))
	for _, d := range decls {
		vals[d.name] = d.value
	}
	for _, pair := range barVarPairs {
		bgVar, inkVar := pair[0], pair[1]
		bgVal, hasBG := vals[bgVar]
		inkVal, hasInk := vals[inkVar]
		if !hasBG && !hasInk {
			continue
		}
		if hasBG && !hasInk {
			return fmt.Errorf("variable %q requires paired ink %q in the same rule", bgVar, inkVar)
		}
		if hasInk && !hasBG {
			return fmt.Errorf("variable %q requires paired background %q in the same rule", inkVar, bgVar)
		}
		bgHex, okBG := parseOpaqueHexColor(bgVal)
		inkHex, okInk := parseOpaqueHexColor(inkVal)
		if !okBG || !okInk {
			return fmt.Errorf("paired bar variables %q and %q must use opaque colours", bgVar, inkVar)
		}
		ratio, ok := branding.ContrastRatio(inkHex, bgHex)
		if !ok || ratio < 4.5 {
			return fmt.Errorf("variable %q on %q has contrast %.2f (minimum 4.5:1)", inkVar, bgVar, ratio)
		}
	}
	for _, pair := range barHoverBgPairs {
		bgVar, inkVar := pair[0], pair[1]
		bgVal, hasBG := vals[bgVar]
		if !hasBG {
			continue
		}
		inkVal, hasInk := vals[inkVar]
		if !hasInk {
			return fmt.Errorf("variable %q requires paired ink %q in the same rule", bgVar, inkVar)
		}
		bgHex, okBG := parseOpaqueHexColor(bgVal)
		inkHex, okInk := parseOpaqueHexColor(inkVal)
		if !okBG || !okInk {
			return fmt.Errorf("paired bar variables %q and %q must use opaque colours", bgVar, inkVar)
		}
		ratio, ok := branding.ContrastRatio(inkHex, bgHex)
		if !ok || ratio < 4.5 {
			return fmt.Errorf("variable %q on %q has contrast %.2f (minimum 4.5:1)", inkVar, bgVar, ratio)
		}
	}
	return nil
}

func parseOpaqueHexColor(v string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(v))
	if lower == "transparent" {
		return "", false
	}
	if reHexColor.MatchString(lower) {
		switch len(lower) {
		case 4:
			return fmt.Sprintf("#%c%c%c%c%c%c", lower[1], lower[1], lower[2], lower[2], lower[3], lower[3]), true
		case 7:
			return lower, true
		case 9:
			if lower[7:] != "ff" {
				return "", false
			}
			return lower[:7], true
		}
		return "", false
	}
	m := reRGBFunc.FindStringSubmatch(lower)
	if m == nil {
		return "", false
	}
	if m[4] != "" {
		a, err := strconv.ParseFloat(m[4], 64)
		if err != nil || a < 1.0 {
			return "", false
		}
	}
	r, err1 := strconv.Atoi(m[1])
	g, err2 := strconv.Atoi(m[2])
	b, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil || r < 0 || r > 255 || g < 0 || g > 255 || b < 0 || b > 255 {
		return "", false
	}
	return fmt.Sprintf("#%02x%02x%02x", r, g, b), true
}

func isSafeColorNoCurrent(v string) bool {
	lower := strings.ToLower(strings.TrimSpace(v))
	if lower == "transparent" {
		return true
	}
	if reHexColor.MatchString(lower) {
		return true
	}
	m := reRGBFunc.FindStringSubmatch(lower)
	if m == nil {
		return false
	}
	for _, idx := range []int{1, 2, 3} {
		n, err := strconv.Atoi(m[idx])
		if err != nil || n < 0 || n > 255 {
			return false
		}
	}
	if m[4] != "" {
		a, err := strconv.ParseFloat(m[4], 64)
		if err != nil || a < 0 || a > 1 {
			return false
		}
	}
	return true
}

func isSafeColor(v string) bool {
	if strings.EqualFold(strings.TrimSpace(v), "currentcolor") {
		return true
	}
	return isSafeColorNoCurrent(v)
}

func parsePx(tok string) (float64, bool) {
	if tok == "0" {
		return 0, true
	}
	m := rePx.FindStringSubmatch(tok)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	return n, err == nil
}

func parseRem(tok string) (float64, bool) {
	if tok == "0" {
		return 0, true
	}
	m := reRem.FindStringSubmatch(tok)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	return n, err == nil
}

func isSafeRadiusToken(v string) bool {
	tok := strings.ToLower(strings.TrimSpace(v))
	if tok == "0" || tok == "999px" {
		return true
	}
	if px, ok := parsePx(tok); ok {
		return px >= 0 && px <= 24
	}
	if rem, ok := parseRem(tok); ok {
		return rem >= 0 && rem <= 1.5
	}
	return false
}

func isSafeRadiusList(v string) bool {
	toks := strings.Fields(v)
	if len(toks) < 1 || len(toks) > 4 {
		return false
	}
	for _, tok := range toks {
		if !isSafeRadiusToken(tok) {
			return false
		}
	}
	return true
}

func isSafeBorderWidth(v string) bool {
	tok := strings.ToLower(strings.TrimSpace(v))
	px, ok := parsePx(tok)
	return ok && px >= 0 && px <= 4
}

func isSafeBorderStyle(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "none", "solid", "dashed", "dotted":
		return true
	}
	return false
}

func isSafeBorderShorthand(v string) bool {
	trimmed := strings.TrimSpace(v)
	if strings.EqualFold(trimmed, "none") {
		return true
	}
	// Color may contain rgba(...) with spaces, so split outside parens by whitespace.
	toks := splitSpacesOutsideParens(trimmed)
	if len(toks) != 3 {
		return false
	}
	return isSafeBorderWidth(toks[0]) && isSafeBorderStyle(toks[1]) && isSafeColor(toks[2])
}

func isSafeOutlineOffset(v string) bool {
	px, ok := parsePx(strings.ToLower(strings.TrimSpace(v)))
	return ok && px >= -4 && px <= 4
}

func isSafeBoxShadow(v string) bool {
	trimmed := strings.TrimSpace(v)
	if strings.EqualFold(trimmed, "none") {
		return true
	}
	layers, err := splitOutsideParens(trimmed, ',')
	if err != nil || len(layers) < 1 || len(layers) > 2 {
		return false
	}
	for _, layer := range layers {
		toks := splitSpacesOutsideParens(strings.TrimSpace(layer))
		if len(toks) < 3 || len(toks) > 6 {
			return false
		}
		idx := 0
		if strings.EqualFold(toks[idx], "inset") {
			idx++
		}
		rem := toks[idx:]
		if len(rem) < 3 || len(rem) > 5 {
			return false
		}
		colorTok := rem[len(rem)-1]
		if !isSafeColorNoCurrent(colorTok) {
			return false
		}
		nums := rem[:len(rem)-1]
		if len(nums) < 2 || len(nums) > 4 {
			return false
		}
		ox, okX := parsePx(strings.ToLower(nums[0]))
		oy, okY := parsePx(strings.ToLower(nums[1]))
		if !okX || !okY || ox < -4 || ox > 4 || oy < -4 || oy > 4 {
			return false
		}
		if len(nums) >= 3 {
			blur, okB := parsePx(strings.ToLower(nums[2]))
			if !okB || blur < 0 || blur > 12 {
				return false
			}
		}
		if len(nums) == 4 {
			spread, okS := parsePx(strings.ToLower(nums[3]))
			if !okS || spread < -2 || spread > 2 {
				return false
			}
		}
	}
	return true
}

func isSafeFontValue(v string) bool {
	if len(v) == 0 || len(v) > 160 || !reSafeFontCh.MatchString(v) {
		return false
	}
	lower := strings.ToLower(v)
	return !strings.Contains(lower, "url(") && !strings.Contains(lower, "image(") && !strings.Contains(lower, "src(")
}

func isSafeFontWeight(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "400", "500", "600", "700", "normal", "bold":
		return true
	}
	return false
}

func isSafeFontStyle(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "normal", "italic":
		return true
	}
	return false
}

func isSafeLetterSpacing(v string) bool {
	tok := strings.ToLower(strings.TrimSpace(v))
	if tok == "normal" {
		return true
	}
	if px, ok := parsePx(tok); ok {
		return px >= -1 && px <= 2
	}
	if m := reEm.FindStringSubmatch(tok); m != nil {
		n, err := strconv.ParseFloat(m[1], 64)
		return err == nil && n >= -0.05 && n <= 0.12
	}
	return false
}

func isSafeTextTransform(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "none", "capitalize", "uppercase", "lowercase":
		return true
	}
	return false
}

func isSafeTextDecoration(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "none", "underline":
		return true
	}
	return false
}

func isSafeUnderlineOffset(v string) bool {
	tok := strings.ToLower(strings.TrimSpace(v))
	if tok == "auto" {
		return true
	}
	px, ok := parsePx(tok)
	return ok && px >= 0 && px <= 6
}

func isSafeFontVariantNumeric(v string) bool {
	norm := strings.ToLower(strings.Join(strings.Fields(v), " "))
	switch norm {
	case "normal", "tabular-nums", "lining-nums", "tabular-nums lining-nums":
		return true
	}
	return false
}

func splitSpacesOutsideParens(s string) []string {
	var out []string
	parens := 0
	start := -1
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '(' {
			parens++
		} else if ch == ')' && parens > 0 {
			parens--
		}
		if parens == 0 && isCSSSpace(ch) {
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

func splitOutsideParens(s string, sep byte) ([]string, error) {
	var parts []string
	start := 0
	parens := 0
	brackets := 0
	inQuote := byte(0)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inQuote != 0 {
			if ch == '\n' || ch == '\r' {
				return nil, errors.New("CSS string literal must not span a line break")
			}
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			inQuote = ch
			continue
		}
		switch ch {
		case '(':
			parens++
		case ')':
			parens--
			if parens < 0 {
				return nil, errors.New("unmatched ')' in CSS")
			}
		case '[':
			brackets++
		case ']':
			brackets--
			if brackets < 0 {
				return nil, errors.New("unmatched ']' in CSS")
			}
		case sep:
			if parens == 0 && brackets == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	if parens != 0 || brackets != 0 || inQuote != 0 {
		return nil, errors.New("unbalanced delimiters in CSS")
	}
	parts = append(parts, s[start:])
	return parts, nil
}

func isCSSSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
