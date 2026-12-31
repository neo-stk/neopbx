package branding

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// rgba is a colour with its alpha from 0 to 1.
type rgba struct {
	r, g, b float64
	a       float64
}

var (
	reHex6 = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	reHex3 = regexp.MustCompile(`^#[0-9a-fA-F]{3}$`)
	reRGBA = regexp.MustCompile(`^rgba?\(\s*([0-9.]+)\s*[, ]\s*([0-9.]+)\s*[, ]\s*([0-9.]+)\s*(?:[,/]\s*([0-9.]+)\s*)?\)$`)
)

// IsHexColor reports a colour an admin may save: #rrggbb.
func IsHexColor(s string) bool { return reHex6.MatchString(s) }

// ContrastRatio returns the WCAG contrast ratio of two CSS colours.
func ContrastRatio(front, back string) (float64, bool) {
	f, ok1 := parseColor(front)
	b, ok2 := parseColor(back)
	if !ok1 || !ok2 {
		return 0, false
	}
	return ratio(f, b), true
}

// parseColor reads #rgb, #rrggbb and rgb()/rgba() with numbers, the forms
// the palettes file and the tokens use.
func parseColor(s string) (rgba, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case reHex6.MatchString(s):
		n, _ := strconv.ParseUint(s[1:], 16, 32)
		return rgba{float64(n >> 16 & 0xff), float64(n >> 8 & 0xff), float64(n & 0xff), 1}, true
	case reHex3.MatchString(s):
		return parseColor("#" + strings.Repeat(s[1:2], 2) + strings.Repeat(s[2:3], 2) + strings.Repeat(s[3:4], 2))
	}
	m := reRGBA.FindStringSubmatch(s)
	if m == nil {
		return rgba{}, false
	}
	c := rgba{a: 1}
	for i, p := range []*float64{&c.r, &c.g, &c.b} {
		v, err := strconv.ParseFloat(m[i+1], 64)
		if err != nil || v > 255 {
			return rgba{}, false
		}
		*p = v
	}
	if m[4] != "" {
		v, err := strconv.ParseFloat(m[4], 64)
		if err != nil || v > 1 {
			return rgba{}, false
		}
		c.a = v
	}
	return c, true
}

// hex writes an opaque colour as #rrggbb.
func (c rgba) hex() string {
	clamp := func(v float64) int { return int(math.Max(0, math.Min(255, math.Round(v)))) }
	return fmt.Sprintf("#%02x%02x%02x", clamp(c.r), clamp(c.g), clamp(c.b))
}

// over lays c over an opaque colour under.
func (c rgba) over(under rgba) rgba {
	return rgba{c.r*c.a + under.r*(1-c.a), c.g*c.a + under.g*(1-c.a), c.b*c.a + under.b*(1-c.a), 1}
}

// luminance is the relative luminance of WCAG 2.
func (c rgba) luminance() float64 {
	f := func(v float64) float64 {
		s := v / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.r) + 0.7152*f(c.g) + 0.0722*f(c.b)
}

// ratio is the contrast ratio of fg on bg. A translucent bg is laid over
// white first, a translucent fg over the result, as the console's
// contrast test does.
func ratio(fg, bg rgba) float64 {
	if bg.a < 1 {
		bg = bg.over(rgba{255, 255, 255, 1})
	}
	if fg.a < 1 {
		fg = fg.over(bg)
	}
	a, b := fg.luminance(), bg.luminance()
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

// mix moves an opaque colour toward black (0) or white (255) by share.
func mix(c rgba, toward, share float64) rgba {
	return rgba{c.r + (toward-c.r)*share, c.g + (toward-c.g)*share, c.b + (toward-c.b)*share, 1}
}

// muted is the colour at 15 % opacity, as the palettes write it.
func muted(c rgba) string {
	return fmt.Sprintf("rgba(%d, %d, %d, 0.15)", int(math.Round(c.r)), int(math.Round(c.g)), int(math.Round(c.b)))
}

// hover is the hover shade of a colour: darker on a light page, lighter
// on a dark one, as in the built-in palettes.
func hover(c rgba, dark bool) rgba {
	if dark {
		return mix(c, 255, 0.2)
	}
	return mix(c, 0, 0.15)
}
