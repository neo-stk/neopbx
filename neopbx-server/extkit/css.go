package extkit

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// allowedProps is the explicit allowlist of CSS properties allowed in a
// theme package's custom stylesheet. Visual styling only: no positioning,
// z-index, hiding, overlays, pointer hijacking, filters, or generated content.
var allowedProps = map[string]bool{
	"accent-color":               true,
	"background":                 true,
	"background-color":           true,
	"border":                     true,
	"border-block":               true,
	"border-block-color":         true,
	"border-block-end":           true,
	"border-block-end-color":     true,
	"border-block-start":         true,
	"border-block-start-color":   true,
	"border-bottom":              true,
	"border-bottom-color":        true,
	"border-bottom-left-radius":  true,
	"border-bottom-right-radius": true,
	"border-color":               true,
	"border-inline":              true,
	"border-inline-color":        true,
	"border-inline-end":          true,
	"border-inline-end-color":    true,
	"border-inline-start":        true,
	"border-inline-start-color":  true,
	"border-left":                true,
	"border-left-color":          true,
	"border-radius":              true,
	"border-right":               true,
	"border-right-color":         true,
	"border-style":               true,
	"border-top":                 true,
	"border-top-color":           true,
	"border-top-left-radius":     true,
	"border-top-right-radius":    true,
	"border-width":               true,
	"box-shadow":                 true,
	"caret-color":                true,
	"color":                      true,
	"column-gap":                 true,
	"fill":                       true,
	"font-family":                true,
	"font-size":                  true,
	"font-style":                 true,
	"font-variant-numeric":       true,
	"font-weight":                true,
	"gap":                        true,
	"letter-spacing":             true,
	"line-height":                true,
	"outline":                    true,
	"outline-color":              true,
	"outline-offset":             true,
	"outline-style":              true,
	"outline-width":              true,
	"padding":                    true,
	"padding-block":              true,
	"padding-block-end":          true,
	"padding-block-start":        true,
	"padding-bottom":             true,
	"padding-inline":             true,
	"padding-inline-end":         true,
	"padding-inline-start":       true,
	"padding-left":               true,
	"padding-right":              true,
	"padding-top":                true,
	"row-gap":                    true,
	"stroke":                     true,
	"text-decoration":            true,
	"text-decoration-color":      true,
	"text-transform":             true,
	"text-underline-offset":      true,
	"transition":                 true,
	"transition-duration":        true,
	"transition-property":        true,
	"transition-timing-function": true,
}

// allowedAttrSelectors are the exact normalized attribute selectors allowed
// in custom CSS. Everything else (especially [value...] and input selectors)
// is rejected so CSS cannot inspect typed secrets or UI state.
var allowedAttrSelectors = map[string]bool{
	"data-theme='light'":   true,
	"data-theme='dark'":    true,
	"aria-current='true'":  true,
	"aria-current='page'":  true,
	"aria-selected='true'": true,
	"aria-selected='false'": true,
	"aria-expanded='true'": true,
	"aria-expanded='false'": true,
	"dir='rtl'":            true,
	"dir='ltr'":            true,
}

// protectedSelectorTerms cannot appear anywhere in a custom CSS selector.
var protectedSelectorTerms = []string{
	"emergency",
	"viewing-as",
	"viewingas",
	"impersonat",
	"left-out",
	"leftout",
	"recording",
	"step-up",
	"stepup",
	"dialog",
	"alertdialog",
	"modal",
	"scrim",
	"backdrop",
	"a11y",
	"theme-protected",
	"theme-reset",
	"aria-modal",
	"call-control",
	"hangup",
	"password",
	"consent",
	"idle-warning",
	"session-over",
	"input",
	"textarea",
	"select",
	"form",
}

// forbiddenValueTerms are rejected anywhere in property values (case-insensitive).
var forbiddenValueTerms = []string{
	"url(",
	"expression(",
	"attr(",
	"image-set(",
	"-webkit-image-set(",
	"cross-fade(",
	"element(",
	"javascript:",
	"vbscript:",
	"data:",
	"behavior",
	"-moz-binding",
	"!important",
	"</style",
	"<script",
}

// forbiddenCustomPropPrefixes block overriding stacking layers or scrims.
var forbiddenCustomPropPrefixes = []string{
	"--layer-",
	"--np-scrim",
}

var (
	rePropName    = regexp.MustCompile(`^(?:--[a-z0-9-]+|[a-z-]+)$`)
	reMediaCond   = regexp.MustCompile(`^\(\s*(?:prefers-color-scheme\s*:\s*(?:light|dark)|prefers-reduced-motion\s*:\s*(?:no-preference|reduce)|prefers-contrast\s*:\s*(?:more|no-preference)|(?:min|max)-width\s*:\s*[0-9]+(?:\.[0-9]+)?px|pointer\s*:\s*(?:coarse|fine|none)|hover\s*:\s*(?:hover|none))\s*\)$`)
	reSelectorOK  = regexp.MustCompile(`^[a-zA-Z0-9\s.,#:>*+~_\-\[\]'="()]+$`)
	reFontSizeNum = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)(px|rem|em|%)?$`)
)

// SanitizeThemeCSS parses and strictly validates custom theme CSS using a
// structured lexer/block parser, rejecting any rule outside the safe styling
// allowlist, and emits normalized canonical CSS.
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
	if depth > 2 {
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
		normSel, err := validateSelectorList(prelude)
		if err != nil {
			return err
		}
		decls, err := validateDeclarations(body)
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

func validateSelectorList(prelude string) (string, error) {
	if prelude == "" {
		return "", errors.New("empty CSS selector")
	}
	rawParts, err := splitOutsideParens(prelude, ',')
	if err != nil {
		return "", err
	}
	out := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		sel, err := validateSelector(strings.TrimSpace(p))
		if err != nil {
			return "", err
		}
		out = append(out, sel)
	}
	return strings.Join(out, ", "), nil
}

func validateSelector(sel string) (string, error) {
	if sel == "" {
		return "", errors.New("empty CSS selector")
	}
	if !reSelectorOK.MatchString(sel) {
		return "", fmt.Errorf("selector %q contains unsupported characters", truncate(sel, 60))
	}
	lower := strings.ToLower(sel)
	if strings.Contains(lower, ":has(") || strings.Contains(lower, ":is(") || strings.Contains(lower, ":where(") || strings.Contains(lower, ":not(") {
		return "", fmt.Errorf("functional pseudo-class in selector %q is not allowed", truncate(sel, 60))
	}
	if strings.Contains(lower, "::before") || strings.Contains(lower, "::after") || strings.Contains(lower, ":before") || strings.Contains(lower, ":after") {
		return "", fmt.Errorf("generated content selector %q is not allowed", truncate(sel, 60))
	}
	// Check attribute selectors strictly against the allowlist.
	norm := sel
	var rebuilt strings.Builder
	for i := 0; i < len(norm); i++ {
		if norm[i] != '[' {
			rebuilt.WriteByte(norm[i])
			continue
		}
		end := strings.IndexByte(norm[i:], ']')
		if end < 0 {
			return "", fmt.Errorf("unclosed attribute selector in %q", truncate(sel, 60))
		}
		inner := strings.TrimSpace(norm[i+1 : i+end])
		inner = strings.ReplaceAll(inner, `"`, `'`)
		innerLower := strings.ToLower(strings.Join(strings.Fields(inner), " "))
		innerLower = strings.ReplaceAll(innerLower, " = ", "=")
		innerLower = strings.ReplaceAll(innerLower, " =", "=")
		innerLower = strings.ReplaceAll(innerLower, "= ", "=")
		if !allowedAttrSelectors[innerLower] {
			return "", fmt.Errorf("attribute selector [%s] is not allowed in theme CSS", truncate(inner, 40))
		}
		rebuilt.WriteByte('[')
		rebuilt.WriteString(innerLower)
		rebuilt.WriteByte(']')
		i += end
	}
	result := strings.Join(strings.Fields(rebuilt.String()), " ")
	check := strings.ToLower(result)
	// Reject universal selector and protected element terms.
	if strings.Contains(check, "*") {
		return "", fmt.Errorf("universal selector in %q is not allowed", truncate(sel, 60))
	}
	for _, term := range protectedSelectorTerms {
		if containsSelectorWord(check, term) {
			return "", fmt.Errorf("selector %q targets a protected element (%s)", truncate(sel, 60), term)
		}
	}
	return result, nil
}

// containsSelectorWord matches substrings for multi-character security terms
// while avoiding false positives on harmless class words like ".transform" for "form".
func containsSelectorWord(sel, term string) bool {
	if term == "input" || term == "textarea" || term == "select" || term == "form" {
		re := regexp.MustCompile(`(^|[\s>+~,(.:#])` + regexp.QuoteMeta(term) + `($|[\s>+~,).:#\[])`)
		return re.MatchString(sel)
	}
	return strings.Contains(sel, term)
}

type cssDecl struct {
	name, value string
}

func validateDeclarations(body string) ([]cssDecl, error) {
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
		if !rePropName.MatchString(name) {
			return nil, fmt.Errorf("invalid CSS property name %q", name)
		}
		if strings.HasPrefix(name, "--") {
			for _, bad := range forbiddenCustomPropPrefixes {
				if strings.HasPrefix(name, bad) {
					return nil, fmt.Errorf("custom property %q cannot be overridden", name)
				}
			}
		} else if !allowedProps[name] {
			return nil, fmt.Errorf("CSS property %q is not allowed in theme CSS", name)
		}
		if val == "" || strings.ContainsAny(val, "<>{};") {
			return nil, fmt.Errorf("invalid value for CSS property %q", name)
		}
		valLower := strings.ToLower(val)
		for _, term := range forbiddenValueTerms {
			if strings.Contains(valLower, term) {
				return nil, fmt.Errorf("CSS value for %q contains disallowed token %q", name, term)
			}
		}
		if name == "font-size" {
			if m := reFontSizeNum.FindStringSubmatch(valLower); m != nil {
				n, _ := strconv.ParseFloat(m[1], 64)
				if n == 0 {
					return nil, errors.New("font-size cannot be 0 in theme CSS")
				}
			}
		}
		out = append(out, cssDecl{name: name, value: val})
	}
	return out, nil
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
