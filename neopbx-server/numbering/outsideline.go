package numbering

import "strings"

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
// plan's forms worked out once, for checks that read many numbers. Any
// number of codes that hide or show the caller's number may come before
// the number and before or after one outside line (P158): an emergency
// call always shows the number, and a phone or a person that adds a code
// too many still reaches the emergency services. An ordinary number takes
// one code only (StripPresentation).
func (p *Plan) EmergencyReading(lines []OutsideLine) func(dialled string) (string, bool) {
	forms := p.EmergencyForms()
	codes := p.presentationCodes()
	// read takes the codes off one at a time, and at most one outside
	// line; each step makes the string shorter, so it ends.
	var read func(k string, lineTaken bool) (string, bool)
	read = func(k string, lineTaken bool) (string, bool) {
		if n, ok := forms[k]; ok {
			return n, true
		}
		for _, pre := range codes {
			if rest, ok := strings.CutPrefix(k, pre); ok && rest != "" {
				if n, ok := read(rest, lineTaken); ok {
					return n, true
				}
			}
		}
		if lineTaken {
			return "", false
		}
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
// for one call: 3GPP's and the plan's own.
func (p *Plan) presentationCodes() []string {
	return append(append([]string(nil), clirCodes...), p.AnonymousPrefixes...)
}

// PresentationCodes are the codes that hide or show the caller's number
// for one call that come before a number: 3GPP's and the plan's own.
func (p *Plan) PresentationCodes() []string { return p.presentationCodes() }
