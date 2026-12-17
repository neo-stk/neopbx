package numbering

import (
	"sort"
	"strings"
)

// OutsideLine is how an outbound rule rewrites what people dial before it
// goes out: it takes Prefix off the front (an outside-line 9) and then
// Digits more digits, whatever they are, and puts Prepend before the rest.
type OutsideLine struct {
	Prefix  string
	Digits  int
	Prepend string
}

// cut takes the line's digits off the front of a dialled key and returns
// the rest; ok is false when the key does not start with them.
func (l OutsideLine) cut(key string) (string, bool) {
	if l.Prefix == "" && l.Digits == 0 {
		return "", false
	}
	rest, ok := strings.CutPrefix(key, l.Prefix)
	if !ok || len(rest) <= l.Digits {
		return "", false
	}
	for _, c := range rest[:l.Digits] {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	return rest[l.Digits:], true
}

// EmergencyVia reports whether a dialled string is an emergency number of
// the plan, also once an outbound rule took its digits off the front
// (P152, P153): "9112" with a rule that takes an outside-line 9 off is
// 112, whatever the rule would add before the rest. It returns the number
// to send.
func (p *Plan) EmergencyVia(dialled string, lines []OutsideLine) (string, bool) {
	return p.EmergencyReading(lines)(dialled)
}

// EmergencyReading reads dialled strings as EmergencyVia does, with the
// plan's forms worked out once, for checks that read many numbers. The
// outside lines come first, as before P158; then a code that hides or
// shows the caller's number comes off and the rest is read again, lines
// and all, any number of times (P158, P158a). Inside the rest after a
// line codes come off too, but no second line. So a rule whose prefix
// runs into a code (365 and France's 3651) loses nothing: an emergency
// call always shows the number, and a phone or a person that adds a code
// too many still reaches the emergency services. An ordinary number takes
// one code only (StripPresentation).
func (p *Plan) EmergencyReading(lines []OutsideLine) func(dialled string) (string, bool) {
	return emergencyReading(p.EmergencyForms(), p.presentationCodes(), lines)
}

// EmergencyReadingOf reads dialled strings as the failsafe of a server
// with these plans does (asterisk/astconf): every plan's forms, the first
// plan's on a form two share, and the codes of every plan before them
// (PresentationCodesOf), each taken off as EmergencyReading does. With
// the device's country unknown the failsafe reads every country so; the
// engine's journal judges a call it hands to the failsafe with it.
func EmergencyReadingOf(plans []*Plan, lines []OutsideLine) func(dialled string) (string, bool) {
	forms := map[string]string{}
	for i := len(plans) - 1; i >= 0; i-- {
		for f, n := range plans[i].EmergencyForms() {
			forms[f] = n
		}
	}
	return emergencyReading(forms, PresentationCodesOf(plans), lines)
}

// PresentationCodesOf are the codes that hide or show the caller's
// number in any of the plans, longest first, without repeats: what the
// failsafe takes off before an emergency number on a server with these
// plans.
func PresentationCodesOf(plans []*Plan) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range plans {
		for _, code := range p.presentationCodes() {
			if !seen[code] {
				seen[code] = true
				out = append(out, code)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func emergencyReading(forms map[string]string, codes []string, lines []OutsideLine) func(dialled string) (string, bool) {
	// read reads a form, else at most one outside line, else takes a code
	// off and reads the rest; each code makes the string shorter, so it
	// ends.
	var read func(k string, lineTaken bool) (string, bool)
	read = func(k string, lineTaken bool) (string, bool) {
		if n, ok := forms[k]; ok {
			return n, true
		}
		if !lineTaken {
			for _, l := range lines {
				rest, ok := l.cut(k)
				if !ok {
					continue
				}
				if n, ok := read(rest, true); ok {
					return n, true
				}
				if l.Prepend != "" {
					if n, ok := read(l.Prepend+rest, true); ok {
						return n, true
					}
				}
			}
		}
		for _, pre := range codes {
			if rest, ok := strings.CutPrefix(k, pre); ok && rest != "" {
				if n, ok := read(rest, lineTaken); ok {
					return n, true
				}
			}
		}
		return "", false
	}
	return func(dialled string) (string, bool) {
		key, ok := EmergencyKey(dialled)
		if !ok {
			return "", false
		}
		return read(key, false)
	}
}

// presentationCodes are the codes that hide or show the caller's number
// for one call: 3GPP's, North America's *67 and the plan's own. *67 is
// read before an emergency number on every server, as the phone app reads
// it (P158c (4), #1916); an ordinary number takes only the plan's codes
// (StripPresentation). *82 is not one: elsewhere it is NeoPBX's barge
// code.
func (p *Plan) presentationCodes() []string {
	return append(append(append([]string(nil), clirCodes...), northAmericanHide), p.AnonymousPrefixes...)
}

// northAmericanHide is North America's code that hides the caller's
// number for one call. Before an emergency number it is read on every
// server (presentationCodes); before an ordinary number it is no code.
const northAmericanHide = "*67"

// PresentationCodes are the codes that hide or show the caller's number
// for one call that come before an emergency number: 3GPP's, North
// America's *67 and the plan's own (presentationCodes).
func (p *Plan) PresentationCodes() []string { return p.presentationCodes() }
