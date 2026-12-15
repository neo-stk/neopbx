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
// plan's forms worked out once, for checks that read many numbers.
func (p *Plan) EmergencyReading(lines []OutsideLine) func(dialled string) (string, bool) {
	forms := p.EmergencyForms()
	codes := p.presentationCodes()
	return func(dialled string) (string, bool) {
		key, ok := EmergencyKey(dialled)
		if !ok {
			return "", false
		}
		if n, ok := forms[key]; ok {
			return n, true
		}
		if len(lines) == 0 {
			return "", false
		}
		keys := []string{key}
		for _, pre := range codes {
			if rest, ok := strings.CutPrefix(key, pre); ok && rest != "" {
				keys = append(keys, rest)
			}
		}
		for _, k := range keys {
			for _, l := range lines {
				rest, ok := l.cut(k)
				if !ok {
					continue
				}
				if n, ok := forms[rest]; ok {
					return n, true
				}
				if l.Prepend != "" {
					if n, ok := forms[l.Prepend+rest]; ok {
						return n, true
					}
				}
			}
		}
		return "", false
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
