package numbering

import (
	"strings"
	"testing"
)

// An emergency number after the digits an outbound rule takes off is an
// emergency number (P152, P153): "9112" with an outside-line 9, "8 0049
// 112" with an 8, "99112" with a two-digit prefix, "12112" with a rule
// that takes two digits of any value, and "9112" with a rule that adds
// digits before the rest. Without such a rule it is none.
func TestEmergencyAfterAnOutsideLine(t *testing.T) {
	p, err := Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	lines := []OutsideLine{{Prefix: "9"}, {Prefix: "8"}, {Prefix: "99"}, {Prefix: "7", Prepend: "0"},
		{Prefix: "6", Prepend: "030"}, {Prefix: "5", Prepend: "01013"}, {Digits: 2}, {Prefix: "4", Digits: 3}}
	for in, want := range map[string]string{
		"112": "112", "0112": "112", "9112": "112", "9 110": "110", "90112": "112", "9+49112": "112",
		"8 0049 112": "112", "99112": "112", "#31#9112": "112", "*31# 9 112": "112", "7112": "112", "9#31#112": "112",
		"6112": "112", "5112": "112", "5110": "110", "12112": "112", "#31#12112": "112", "4000112": "112", "4987110": "110",
		"1x112": "", "3112": "", "4x0112": "",
	} {
		got, ok := p.EmergencyVia(in, lines)
		if want == "" {
			if ok {
				t.Errorf("EmergencyVia(%q) = %q, want none", in, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("EmergencyVia(%q) = %q %v, want %s", in, got, ok, want)
		}
	}
	for _, in := range []string{"9112", "99112", "8112", "12112"} {
		if n, ok := p.EmergencyVia(in, nil); ok {
			t.Errorf("without a rule %q is %s", in, n)
		}
	}
}

// failsafe reads a dialled string as the failsafe dialplan does: the
// plan's own forms as literal extensions first, then the literal forms
// after the outside lines, then the patterns for unnamed digits.
type failsafe struct {
	forms    map[string]string
	literal  map[string]string
	patterns map[OutsideLine]map[string]string
}

func newFailsafe(p *Plan, via []ViaForm) failsafe {
	f := failsafe{forms: p.EmergencyForms(), literal: map[string]string{}, patterns: map[OutsideLine]map[string]string{}}
	for _, v := range via {
		if v.Digits == 0 {
			f.literal[v.Prefix+v.Rest] = v.Number
			continue
		}
		l := OutsideLine{Prefix: v.Prefix, Digits: v.Digits}
		if f.patterns[l] == nil {
			f.patterns[l] = map[string]string{}
		}
		f.patterns[l][v.Rest] = v.Number
	}
	return f
}

func (f failsafe) reads(dialled string) (string, bool) {
	key, ok := EmergencyKey(dialled)
	if !ok {
		return "", false
	}
	if n, ok := f.forms[key]; ok {
		return n, true
	}
	if n, ok := f.literal[key]; ok {
		return n, true
	}
	for l, rests := range f.patterns {
		if rest, ok := l.cut(key); ok {
			if n, ok := rests[rest]; ok {
				return n, true
			}
		}
	}
	return "", false
}

// The engine and the failsafe read the same strings as the same emergency
// numbers, both ways, in every country with a plan and for every kind of
// rule: generated strings of each number's forms after the lines (unnamed
// digits filled in), after the codes that hide or show the number, and
// every failsafe form with its digits filled in.
func TestTheEngineAndTheFailsafeReadTheSameEmergencyNumbersAfterAnOutsideLine(t *testing.T) {
	ruleSets := [][]OutsideLine{
		{{Prefix: "9"}},
		{{Prefix: "0"}},
		{{Prefix: "99"}},
		{{Prefix: "9", Prepend: "0"}},
		{{Prefix: "9", Prepend: "030"}},
		{{Prefix: "9", Prepend: "+49"}},
		{{Digits: 1}},
		{{Digits: 2}},
		{{Prefix: "9", Digits: 2}},
		{{Prefix: "8"}, {Prefix: "9", Prepend: "0"}},
		{{Prefix: "*"}},
	}
	for _, country := range Countries() {
		t.Run(country, func(t *testing.T) {
			t.Parallel()
			readBothWays(t, country, ruleSets)
		})
	}
}

func readBothWays(t *testing.T, country string, ruleSets [][]OutsideLine) {
	fill := func(n int) []string {
		if n == 0 {
			return []string{""}
		}
		return []string{strings.Repeat("7", n)}
	}
	p, err := Get(country)
	if err != nil {
		t.Fatal(err)
	}
	forms := p.EmergencyForms()
	for _, lines := range ruleSets {
		via := p.EmergencyFormsVia(lines)
		fs := newFailsafe(p, via)
		// Engine to failsafe
		for f := range forms {
			for _, l := range lines {
				for _, digits := range fill(l.Digits) {
					for _, pre := range []string{"", "#31#"} {
						rests := []string{f}
						if r, ok := strings.CutPrefix(f, l.Prepend); ok && l.Prepend != "" && r != "" {
							rests = append(rests, r)
						}
						for _, rest := range rests {
							in := pre + l.Prefix + digits + rest
							n, ok := p.EmergencyVia(in, lines)
							if !ok {
								t.Fatalf("%s %+v: the engine does not read %q", country, lines, in)
							}
							if got, ok := fs.reads(in); !ok || got != n {
								t.Fatalf("%s %+v: %q is %s in the engine, %q %v in the failsafe", country, lines, in, n, got, ok)
							}
						}
					}
				}
			}
		}
		// Failsafe to engine
		for _, v := range via {
			for _, digits := range fill(v.Digits) {
				in := v.Prefix + digits + v.Rest
				if got, ok := p.EmergencyVia(in, lines); !ok || got != v.Number {
					t.Fatalf("%s %+v: %q is %s in the failsafe, %q %v in the engine", country, lines, in, v.Number, got, ok)
				}
			}
		}
	}
}
