package widget

import (
	"fmt"
	"math"
	"regexp"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
)

const (
	defaultLightSurface = "#ffffff"
	defaultLightText    = "#1d2433"
	defaultDarkSurface  = "#1b2230"
	defaultDarkText     = "#e8ebf1"
	errorRedLight       = "#b3261e"
	errorRedDark        = "#f2b8b5"
)

var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// populateDerived returns a copy of th with readable muted, border, bubble,
// and error colours derived from the light and dark surfaces and text inks.
func (th *WidgetTheme) populateDerived() *WidgetTheme {
	if th == nil {
		return nil
	}
	out := *th
	if hexColorRe.MatchString(out.SurfaceLight) || hexColorRe.MatchString(out.TextLight) {
		bg := out.SurfaceLight
		if !hexColorRe.MatchString(bg) {
			bg = defaultLightSurface
		}
		fg := out.TextLight
		if !hexColorRe.MatchString(fg) {
			fg = defaultLightText
		}
		out.SurfaceLight = bg
		out.TextLight = fg
		out.MutedLight, out.BorderLight, out.BubbleLight, out.ErrorLight = deriveWidgetSurface(bg, fg)
	}
	if hexColorRe.MatchString(out.SurfaceDark) || hexColorRe.MatchString(out.TextDark) {
		bg := out.SurfaceDark
		if !hexColorRe.MatchString(bg) {
			bg = defaultDarkSurface
		}
		fg := out.TextDark
		if !hexColorRe.MatchString(fg) {
			fg = defaultDarkText
		}
		out.SurfaceDark = bg
		out.TextDark = fg
		out.MutedDark, out.BorderDark, out.BubbleDark, out.ErrorDark = deriveWidgetSurface(bg, fg)
	}
	return &out
}

func deriveWidgetSurface(bgHex, fgHex string) (muted, border, bubble, errCol string) {
	bg := parseHexRGB(bgHex)
	fg := parseHexRGB(fgHex)

	bubble = formatHexRGB(mixRGB(bg, fg, 0.07))
	if r, ok := branding.ContrastRatio(fgHex, bubble); !ok || r < 4.5 {
		bubble = bgHex
	}

	muted = fgHex
	for _, t := range []float64{0.72, 0.78, 0.85, 0.92, 1.0} {
		cand := formatHexRGB(mixRGB(bg, fg, t))
		rBG, okBG := branding.ContrastRatio(cand, bgHex)
		rBub, okBub := branding.ContrastRatio(cand, bubble)
		if okBG && okBub && rBG >= 4.5 && rBub >= 4.5 {
			muted = cand
			break
		}
	}

	border = formatHexRGB(mixRGB(bg, fg, 0.24))

	errCol = fgHex
	for _, cand := range []string{errorRedLight, errorRedDark} {
		rBG, okBG := branding.ContrastRatio(cand, bgHex)
		rBub, okBub := branding.ContrastRatio(cand, bubble)
		if okBG && okBub && rBG >= 4.5 && rBub >= 4.5 {
			errCol = cand
			break
		}
	}
	return muted, border, bubble, errCol
}

func parseHexRGB(h string) [3]float64 {
	r, _ := strconv.ParseUint(h[1:3], 16, 8)
	g, _ := strconv.ParseUint(h[3:5], 16, 8)
	b, _ := strconv.ParseUint(h[5:7], 16, 8)
	return [3]float64{float64(r), float64(g), float64(b)}
}

func mixRGB(a, b [3]float64, t float64) [3]float64 {
	return [3]float64{
		a[0] + (b[0]-a[0])*t,
		a[1] + (b[1]-a[1])*t,
		a[2] + (b[2]-a[2])*t,
	}
}

func formatHexRGB(c [3]float64) string {
	clamp := func(v float64) int {
		n := int(math.Round(v))
		if n < 0 {
			return 0
		}
		if n > 255 {
			return 255
		}
		return n
	}
	return fmt.Sprintf("#%02x%02x%02x", clamp(c[0]), clamp(c[1]), clamp(c[2]))
}
