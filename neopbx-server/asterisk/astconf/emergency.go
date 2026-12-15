package astconf

import (
	"sort"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The emergency numbers of a country, and every form people and phones
// dial them in, come from its number plan (package numbering): the plan is
// the one list of them, for the engine and for the failsafe.

// emergencyPlan returns the number plan of a country, or nil when there is
// none.
func emergencyPlan(country string) *numbering.Plan {
	p, err := numbering.Get(country)
	if err != nil {
		return nil
	}
	return p
}

// EmergencyNumbersFor returns the emergency numbers of a country, or nil when
// the country has no number plan.
func EmergencyNumbersFor(country string) []string {
	p := emergencyPlan(country)
	if p == nil {
		return nil
	}
	return append([]string(nil), p.EmergencyPlan.Numbers...)
}

// emergencyNumberSet returns every emergency number of the config: the lists
// of its countries and its extra numbers, sorted and without repeats.
func emergencyNumberSet(e Emergency) []string {
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, c := range e.Countries {
		for _, n := range EmergencyNumbersFor(c) {
			add(n)
		}
	}
	for _, n := range e.Numbers {
		add(n)
	}
	sort.Strings(out)
	return out
}

// emergencyAliases returns the other forms of the emergency numbers that
// the failsafe takes: those of its countries' number plans ("0112",
// "+49112", "0049112", ...) and the config's own Aliases, which win.
func emergencyAliases(e Emergency) map[string]string {
	out := map[string]string{}
	for _, c := range e.Countries {
		if p := emergencyPlan(c); p != nil {
			for a, n := range p.EmergencyForms() {
				if a != n {
					out[a] = n
				}
			}
		}
	}
	for a, n := range e.Aliases {
		out[a] = n
	}
	return out
}

// viaExtension is a failsafe extension for an emergency form after an
// outside line: a literal one, or a pattern for the line's unnamed digits
// ("_9X112"). Prefix and Rest hold digits, "*", "#" and "+" only, which
// are literals in a pattern too.
type viaExtension struct {
	exten, number string
}

// emergencyVia returns the failsafe extensions for the emergency forms
// after the outside lines, sorted, without the literal forms the plain
// aliases already have.
func emergencyVia(countries []string, lines []numbering.OutsideLine, aliases map[string]string) []viaExtension {
	seen := map[string]bool{}
	var out []viaExtension
	for _, c := range countries {
		p := emergencyPlan(c)
		if p == nil {
			continue
		}
		for _, v := range p.EmergencyFormsVia(lines) {
			exten := v.Prefix + v.Rest
			if v.Digits > 0 {
				exten = "_" + v.Prefix + strings.Repeat("X", v.Digits) + v.Rest
			} else if _, plain := aliases[exten]; plain {
				continue
			}
			if !seen[exten] {
				seen[exten] = true
				out = append(out, viaExtension{exten: exten, number: v.Number})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].exten < out[j].exten })
	return out
}
