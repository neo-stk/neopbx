package astconf

import (
	"sort"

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

// presentationCodes are the codes that hide or show the caller's number
// in the countries' plans, longest first, without repeats.
func presentationCodes(countries []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range countries {
		if p := emergencyPlan(c); p != nil {
			for _, code := range p.PresentationCodes() {
				if !seen[code] {
					seen[code] = true
					out = append(out, code)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}
