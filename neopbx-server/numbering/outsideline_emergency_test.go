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
// renderFailsafeDevices and renderOutsideLines), as failsafeReading says.
func failsafeReads(p *Plan, lines []OutsideLine, dialled string) (string, bool) {
	return failsafeReading(p, lines)(dialled)
}

// failsafeReading is failsafeReads with the plan's forms worked out once.
// As the dialplan does it (P158a): a form goes out; else the lines are
// tried in turn, each rest read again with its codes but no further line;
// else a code that hides or shows the number comes off and the rest is
// read again from the start, lines and all.
func failsafeReading(p *Plan, lines []OutsideLine) func(string) (string, bool) {
	forms := p.EmergencyForms()
	codes := p.PresentationCodes()
	var read func(k string, inLine bool) (string, bool)
	read = func(k string, inLine bool) (string, bool) {
		if n, ok := forms[k]; ok {
			return n, true
		}
		if inLine {
			// In the device context with a line's step pending: a code
			// comes off and the rest is read with the step kept
			for _, c := range codes {
				if rest, ok := strings.CutPrefix(k, c); ok && rest != "" {
					return read(rest, true)
				}
			}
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
		// The lines' last step: one code off, the rest from the start
		for _, c := range codes {
			if rest, ok := strings.CutPrefix(k, c); ok && rest != "" {
				return read(rest, false)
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
		// Lines whose digits run into a code (France's 3651, P158a): the
		// line is read first, so nothing is lost to the code.
		{{Prefix: "365"}},
		{{Digits: 3}},
		{{Prefix: "3", Digits: 2}},
		{{Digits: 5}},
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
	// No code, and each code that hides or shows the number before an emergency number: #31#, *31#,
	// *67 and the plan's own (France's 3651)
	pres := append([]string{""}, p.PresentationCodes()...)
	for _, lines := range ruleSets {
		engine, failsafe := p.EmergencyReading(lines), failsafeReading(p, lines)
		for f := range forms {
			for _, l := range lines {
				for _, digits := range lineDigits(p, l) {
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
	// Any number of codes that hide or show the number, before and after
	// the line, as the engine reads them (P158).
	n := p.EmergencyPlan.Numbers[0]
	for _, in := range []string{"#31#*31#9" + n, "#31##31#9" + n, "*31##31#9" + n, "9#31#*31#" + n, "#31#9#31#" + n} {
		e, eok := p.EmergencyVia(in, []OutsideLine{{Prefix: "9"}})
		f, fok := failsafeReads(p, []OutsideLine{{Prefix: "9"}}, in)
		if !eok || !fok || e != n || f != n {
			t.Errorf("%s: %q after codes: engine %q %v, failsafe %q %v", country, in, e, eok, f, fok)
		}
	}
	// Two lines stay refused in both
	if _, ok := failsafeReads(p, []OutsideLine{{Prefix: "9"}}, "99112"); ok {
		t.Errorf("%s: the failsafe takes two lines", country)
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

// lineDigits are the digits a line takes off in the strings the agreement
// test builds: 7s, and the digits that make the line run into a code of
// digits only (3651 after a prefix 3 and two digits is "65").
func lineDigits(p *Plan, l OutsideLine) []string {
	out := []string{strings.Repeat("7", l.Digits)}
	for _, c := range p.PresentationCodes() {
		if strings.Trim(c, "0123456789") != "" || !strings.HasPrefix(c+"7777777777", l.Prefix) {
			continue
		}
		d := (c + "7777777777")[len(l.Prefix):]
		if l.Digits <= len(d) && l.Digits > 0 {
			out = append(out, d[:l.Digits])
		}
	}
	return out
}

// On a server whose departments are in several countries the failsafe
// takes every country's codes off before any country's emergency number
// (asterisk/astconf, through PresentationCodesOf), and EmergencyReadingOf,
// with which the engine's journal judges a call the failsafe took, reads
// the same (#329): France's 3651 before Germany's 110, Germany's codes
// before France's 15, and the forms of every country with the first
// country's number where two share a form.
func TestASeveralCountriesReadingTakesEveryCountrysCodes(t *testing.T) {
	for _, pair := range [][2]string{{"DE", "FR"}, {"FR", "DE"}, {"CH", "FR"}, {"AT", "DE"}} {
		var plans []*Plan
		for _, c := range pair {
			p, err := Get(c)
			if err != nil {
				t.Fatal(err)
			}
			plans = append(plans, p)
		}
		read := EmergencyReadingOf(plans, []OutsideLine{{Prefix: "9"}})
		codes := PresentationCodesOf(plans)
		for i, p := range plans {
			for _, code := range append([]string{""}, codes...) {
				for _, n := range p.EmergencyPlan.Numbers {
					want := n
					if i > 0 {
						if first, ok := plans[0].EmergencyForms()[n]; ok {
							want = first
						}
					}
					for _, in := range []string{code + n, code + "9" + n} {
						if got, ok := read(in); !ok || got != want {
							t.Errorf("%v: %q reads as %q %v, want %q", pair, in, got, ok, want)
						}
					}
				}
			}
		}
		for _, p := range plans {
			for _, code := range p.PresentationCodes() {
				if !slices.Contains(codes, code) {
					t.Errorf("%v: %s's code %q is not among %v", pair, p.Country, code, codes)
				}
			}
		}
	}
}
