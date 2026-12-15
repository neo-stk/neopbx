package numbering

import (
	"slices"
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
		"1x112": "", "3112": "", "4x0112": "", "1p112": "",
		// Any number of codes, before and after the line (P158)
		"#31#*31#9112": "112", "#31##31#9112": "112", "9#31#*31#112": "112", "*31##31#9#31#110": "110",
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

// failsafeReads models the failsafe dialplan (asterisk/astconf,
// renderOutsideLines): the plain forms; else each line in the rules'
// order, the rest alone, then the rest after the line's prepend, as a
// plain form; else the first code that hides or shows the number (the
// longest first) taken off, and the lines again, once.
func failsafeReads(p *Plan, lines []OutsideLine, dialled string) (string, bool) {
	return failsafeReading(p, lines)(dialled)
}

// failsafeReading is failsafeReads with the plan's forms worked out once.
func failsafeReading(p *Plan, lines []OutsideLine) func(string) (string, bool) {
	forms := p.EmergencyForms()
	codes := slices.Clone(p.PresentationCodes())
	slices.SortStableFunc(codes, func(a, b string) int { return len(b) - len(a) })
	var viaLines func(k string, coded bool) (string, bool)
	viaLines = func(k string, coded bool) (string, bool) {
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
		if coded {
			return "", false
		}
		for _, c := range codes {
			if rest, ok := strings.CutPrefix(k, c); ok && rest != "" {
				return viaLines(rest, true)
			}
		}
		return "", false
	}
	return func(dialled string) (string, bool) {
		key, ok := EmergencyKey(dialled)
		if !ok {
			return "", false
		}
		if n, ok := forms[key]; ok {
			return n, true
		}
		return viaLines(key, false)
	}
}

// The engine and the failsafe read the same strings as the same emergency
// numbers for the same lines, in every country with a plan and for every
// kind of rule, overlapping rules included: generated strings of each
// number's forms after the lines (unnamed digits filled in), after the
// codes that hide or show the number. And the failsafe, which reads the
// lines of every company, reads everything the engine reads with only
// some of them (P153a).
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
		// Overlapping lines: the first in the rules' order wins in both.
		{{Digits: 2}, {Prefix: "9"}},
		{{Prefix: "9"}, {Digits: 2}},
		{{Prefix: "9", Digits: 2}, {Prefix: "9", Digits: 1}},
	}
	for _, country := range Countries() {
		t.Run(country, func(t *testing.T) {
			t.Parallel()
			readBothWays(t, country, ruleSets)
		})
	}
}

func readBothWays(t *testing.T, country string, ruleSets [][]OutsideLine) {
	p, err := Get(country)
	if err != nil {
		t.Fatal(err)
	}
	forms := p.EmergencyForms()
	var all []OutsideLine
	for _, lines := range ruleSets {
		all = append(all, lines...)
	}
	wide := failsafeReading(p, all)
	pres := []string{"", "#31#"}
	if codes := p.PresentationCodes(); len(codes) > 2 {
		pres = append(pres, codes[2])
	}
	for _, lines := range ruleSets {
		engine, failsafe := p.EmergencyReading(lines), failsafeReading(p, lines)
		for f := range forms {
			for _, l := range lines {
				for _, digits := range []string{strings.Repeat("7", l.Digits)} {
					for _, pre := range pres {
						rests := []string{f}
						if r, ok := strings.CutPrefix(f, l.Prepend); ok && l.Prepend != "" && r != "" {
							rests = append(rests, r)
						}
						for _, rest := range rests {
							in := pre + l.Prefix + digits + rest
							n, ok := engine(in)
							if !ok {
								t.Fatalf("%s %+v: the engine does not read %q", country, lines, in)
							}
							if got, ok := failsafe(in); !ok || got != n {
								t.Fatalf("%s %+v: %q is %s in the engine, %q %v in the failsafe", country, lines, in, n, got, ok)
							}
							if _, ok := wide(in); !ok {
								t.Fatalf("%s: the failsafe with every company's lines does not read %q", country, in)
							}
						}
					}
				}
			}
		}
	}
	// One code that hides or shows the number, as the engine reads it.
	for _, in := range []string{"#31#*31#9112", "#31##31#9112", "*31##31#9112"} {
		if n, ok := failsafeReads(p, []OutsideLine{{Prefix: "9"}}, in); ok {
			t.Errorf("%s: the failsafe reads %q after two codes", country, in+" as "+n)
		}
	}
	// One precedence: with a line that takes two digits before a 9,
	// France's 9115 is 15 in both; the other way round 115 in both.
	if country == "FR" {
		for _, c := range []struct {
			lines []OutsideLine
			want  string
		}{{[]OutsideLine{{Digits: 2}, {Prefix: "9"}}, "15"}, {[]OutsideLine{{Prefix: "9"}, {Digits: 2}}, "115"}} {
			e, _ := p.EmergencyVia("9115", c.lines)
			f, _ := failsafeReads(p, c.lines, "9115")
			if e != c.want || f != c.want {
				t.Errorf("9115 with %+v: engine %q, failsafe %q, want %s", c.lines, e, f, c.want)
			}
		}
	}
}
