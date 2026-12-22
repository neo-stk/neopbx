package numbering

import (
	"slices"
	"strings"
)

// CodeClash reports whether a dial code clashes with the plan's emergency
// numbers or with the codes that hide or show the caller's number: it is
// a form of an emergency number; for a code that takes digits after it
// (pick-up, park, voicemail, listening in), the start of one, which the
// digits would complete ("*31#1" and extension 12); a code that hides or
// shows the caller's number, or starts with one ("#31#", "*31#5"); or the
// start of a code that hides it ("#3", "#31"), whatever the code takes,
// since a phone's digit map cannot tell a finished "#31" from the start
// of "#31#". North America's *67 counts as such a code before an
// emergency number (P158e (1)): a code that takes digits may not be its
// start ("*6", "*67"), and no code may start with it and go on ("*671").
// The plan's own codes for emergency numbers (the Dutch "*31*") are the same.
// The engine reads emergency numbers and these codes before any dial
// code, so such a code never runs as itself.
func (p *Plan) CodeClash(code string, takesDigits bool) bool {
	if code == "" {
		return false
	}
	if _, ok := p.Emergency(code); ok {
		return true
	}
	if takesDigits {
		for form := range p.EmergencyForms() {
			if strings.HasPrefix(form, code) || strings.HasPrefix(northAmericanHide+form, code) {
				return true
			}
		}
	}
	if rest, ok := strings.CutPrefix(code, northAmericanHide); ok && rest != "" {
		return true
	}
	for _, pre := range p.EmergencyPlan.Codes {
		// As *67: read before an emergency number (#2687)
		if rest, ok := strings.CutPrefix(code, pre); ok && (rest != "" || takesDigits) {
			return true
		}
	}
	for _, pre := range PlusPrefixes() {
		if strings.HasPrefix(code, pre) {
			return true
		}
	}
	for _, pre := range hidingCodes() {
		if strings.HasPrefix(pre, code) {
			return true
		}
	}
	return false
}

// hidingCodes are the codes that hide the caller's number for one call:
// 3GPP's #31# and every plan's anonymous prefixes.
func hidingCodes() []string {
	out := []string{"#31#"}
	for _, pre := range PlusPrefixes() {
		if !slices.Contains(clirCodes, pre) {
			out = append(out, pre)
		}
	}
	return out
}
