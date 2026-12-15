package numbering

import "strings"

// CodeClash reports whether a dial code clashes with the plan's emergency
// numbers: it is a form of an emergency number; for a code that
// takes digits after it (pick-up, park, voicemail, listening in), the
// start of one, which the digits would complete ("*31#1" and extension
// 12); or a code that hides or shows the caller's number, or starts with
// one ("#31#", "*31#5"). The engine reads emergency numbers and these
// codes before any dial code, so such a code never runs as itself.
func (p *Plan) CodeClash(code string, takesDigits bool) bool {
	if code == "" {
		return false
	}
	if _, ok := p.Emergency(code); ok {
		return true
	}
	if takesDigits {
		for form := range p.EmergencyForms() {
			if strings.HasPrefix(form, code) {
				return true
			}
		}
	}
	for _, pre := range PlusPrefixes() {
		if strings.HasPrefix(code, pre) {
			return true
		}
	}
	return false
}
