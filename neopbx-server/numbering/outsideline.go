package numbering

import "strings"

// OutsideLine is how an outbound rule rewrites what people dial before it
// goes out: Strip are the dialled digits it takes off the front (an
// outside-line 9), Prepend what it puts before the rest.
type OutsideLine struct {
	Strip   string
	Prepend string
}

// EmergencyVia reports whether a dialled string is an emergency number of
// the plan, also once an outbound rule rewrote it (P152): "9112" with a
// rule that takes an outside-line 9 off is 112, whatever the rule would
// do with it otherwise. It returns the number to send.
func (p *Plan) EmergencyVia(dialled string, lines []OutsideLine) (string, bool) {
	if n, ok := p.Emergency(dialled); ok {
		return n, true
	}
	key, ok := EmergencyKey(dialled)
	if !ok {
		return "", false
	}
	forms := p.EmergencyForms()
	keys := []string{key}
	for _, pre := range p.presentationCodes() {
		if rest, ok := strings.CutPrefix(key, pre); ok && rest != "" {
			keys = append(keys, rest)
		}
	}
	for _, k := range keys {
		for _, l := range lines {
			if l.Strip == "" {
				continue
			}
			if rest, ok := strings.CutPrefix(k, l.Strip); ok && rest != "" {
				if n, ok := forms[l.Prepend+rest]; ok {
					return n, true
				}
			}
		}
	}
	return "", false
}

// presentationCodes are the codes that hide or show the caller's number
// for one call: 3GPP's and the plan's own.
func (p *Plan) presentationCodes() []string {
	return append(append([]string(nil), clirCodes...), p.AnonymousPrefixes...)
}

// EmergencyFormsVia is EmergencyForms with the forms that a rule's
// rewrite makes an emergency number of, for the failsafe dialplan: each
// form after each line's Strip, when the form starts with its Prepend. A
// form of the plan itself keeps its own reading. Each of these also comes
// after a code that hides or shows the caller's number ("#31#9112").
func (p *Plan) EmergencyFormsVia(lines []OutsideLine) map[string]string {
	forms := p.EmergencyForms()
	out := make(map[string]string, len(forms))
	for f, n := range forms {
		out[f] = n
	}
	for _, l := range lines {
		if l.Strip == "" {
			continue
		}
		for f, n := range forms {
			rest, ok := strings.CutPrefix(f, l.Prepend)
			if !ok || rest == "" {
				continue
			}
			for _, pre := range append([]string{""}, p.presentationCodes()...) {
				if _, own := out[pre+l.Strip+rest]; !own {
					out[pre+l.Strip+rest] = n
				}
			}
		}
	}
	return out
}
