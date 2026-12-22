package realnet

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// ErrNotListed refuses a number that is not exactly one of the listed
// numbers.
var ErrNotListed = errors.New("realnet: not one of the listed numbers")

// reListed is the one form a listed number has: E.164 with its plus, the
// country code and at least six more digits, nothing else.
var reListed = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// checkListed refuses a number that may not be on the list at all:
// another form than E.164, a number of another country, an emergency or
// other short number, or a number in a range the country refuses by
// default (premium rate, mass traffic, directory enquiry and the like).
func checkListed(plan *numbering.Plan, n string) error {
	if !reListed.MatchString(n) {
		return fmt.Errorf("%q must be written in E.164 with its plus and nothing else, such as +493023125000", numbering.Mask(n))
	}
	if !plan.Domestic(n) {
		return fmt.Errorf("%s is a number of another country; test calls stay in %s", numbering.Mask(n), plan.Country)
	}
	nsn := n[1+len(plan.CountryCode):]
	for _, form := range []string{n, nsn, plan.NationalPrefix + nsn} {
		if _, emergency := plan.Emergency(form); emergency {
			return fmt.Errorf("%s is an emergency number", numbering.Mask(n))
		}
	}
	if e, err := plan.Dialled(n, ""); err != nil || e != n {
		return fmt.Errorf("%s is no full number of %s", numbering.Mask(n), plan.Country)
	}
	for _, r := range plan.RefusedByDefault {
		if numbering.InRange(r.Prefix, n) {
			return fmt.Errorf("%s lies in a refused range (%s)", numbering.Mask(n), r.Note)
		}
	}
	return nil
}

// refusedClasses are the classes of the country data (numbering.Classes)
// an allowed number may not be in.
var refusedClasses = map[string]bool{numbering.ClassSharedCost: true, numbering.ClassPersonal: true}

// Guard decides what a run may dial: exactly one of the trunk's own
// numbers or the allowed numbers, as written in the list. Every other
// string is refused, also another way of writing a listed number.
type Guard struct {
	own, allowed map[string]bool
}

// NewGuard makes the guard of a list. A list entry that may not be listed
// fails it.
func NewGuard(plan *numbering.Plan, own, allowed []string) (*Guard, error) {
	g := &Guard{own: map[string]bool{}, allowed: map[string]bool{}}
	for _, n := range own {
		if err := checkListed(plan, n); err != nil {
			return nil, err
		}
		g.own[n] = true
	}
	for _, n := range allowed {
		if err := checkListed(plan, n); err != nil {
			return nil, err
		}
		// Shared-cost and personal numbers cost per minute, and a personal
		// number can end abroad; the trunk's own numbers are its DIDs and
		// never in such a range (#411, decided by the owner).
		if c := plan.Class(n); refusedClasses[c] {
			return nil, fmt.Errorf("%s is a %s number; test calls go to geographic, mobile, freephone or national numbers only", numbering.Mask(n), strings.ReplaceAll(c, "_", "-"))
		}
		g.allowed[n] = true
	}
	return g, nil
}

// Check returns nil only for a string that is exactly a listed number.
func (g *Guard) Check(dial string) error {
	if g == nil || !reListed.MatchString(dial) || !(g.own[dial] || g.allowed[dial]) {
		return fmt.Errorf("%w: %s", ErrNotListed, numbering.Mask(dial))
	}
	return nil
}

// Own reports whether a number is one of the trunk's own numbers.
func (g *Guard) Own(n string) bool { return g != nil && g.own[n] }
