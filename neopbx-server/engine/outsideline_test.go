package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// An outbound rule that takes a 9 or a 0 off is applied before the number
// is judged, in every country (#2691): the prefix and a whole national or
// international number is that number, the prefix and an emergency number
// that emergency call, and what is refused without the prefix is refused
// with it.
func TestAnOutsideLineBeforeEveryKindOfNumber(t *testing.T) {
	const abroad, germany = "+442079460123", "+493023125000"
	zeros := func(n int) string { return strings.Repeat("0", n) }
	for _, tc := range []struct {
		country, area    string
		national, number string
		premium          string // national form
	}{
		{"AT", "1", "0" + "1" + zeros(6), "+43" + "1" + zeros(6), "0900" + zeros(6)},
		{"BE", "2", "079700000", "+3279700000", "090" + zeros(6)},
		{"CH", "44", "0510123456", "+41510123456", "0900" + zeros(6)},
		{"CZ", "", "780123456", "+420780123456", "900" + zeros(6)},
		{"DE", "30", "03023125000", "+493023125000", "0900" + zeros(7)},
		{"DK", "", "20012345", "+4520012345", "90" + zeros(6)},
		{"ES", "", "4" + zeros(8), "+344" + zeros(8), "803" + zeros(6)},
		{"FR", "1", "0199001234", "+33199001234", "081" + zeros(7)},
		{"GB", "20", "02079460123", "+442079460123", "09098790000"},
		{"IE", "1", "0209123456", "+353209123456", "00882" + zeros(8)},
		{"IT", "", "0612345678", "+390612345678", "892" + zeros(3)},
		{"LI", "", "4001234", "+4234001234", "900" + zeros(4)},
		{"LU", "", "47961234", "+35247961234", "900" + zeros(5)},
		{"NL", "20", "0891234567", "+31891234567", "0900" + zeros(4)},
		{"PL", "", "901234567", "+48901234567", "700" + zeros(6)},
		{"US", "202", "2125550123", "+12125550123", "1900" + zeros(7)},
	} {
		plan, err := numbering.Get(tc.country)
		if err != nil {
			t.Fatal(err)
		}
		other := germany
		if tc.country == "DE" {
			other = abroad
		}
		for _, area := range []string{"", tc.area} {
			for _, line := range []string{"9", "0"} {
				h := newRoutingHarness(t, func(r *Routing) {
					r.Plan, r.AreaCode = plan, area
					r.Outbound = []OutboundRule{{ID: "line", Prefix: line, StripDigits: 1, TrunkIDs: []string{"1"}}}
					r.Refused = nil
					for _, x := range plan.RefusedByDefault {
						r.Refused = append(r.Refused, x.Prefix)
					}
				})
				check := func(what, dialled string, kind DecisionKind, number string) {
					t.Helper()
					d, err := h.eng.Route(t.Context(), "alice", "a1", dialled, false)
					if err != nil || d.Kind != kind || number != "" && d.Number != number || d.Anonymous || d.HelpLine && kind != DecideEmergency {
						t.Errorf("%s, area code %q, %s: %s is %s %q (hidden %v, help line %v) %v, want %s %q",
							tc.country, area, what, dialled, d.Kind, d.Number, d.Anonymous, d.HelpLine, err, kind, number)
					}
				}
				check("national", line+tc.national, DecideOutbound, tc.number)
				check("international", line+plan.InternationalPrefix+other[1:], DecideOutbound, other)
				check("premium", line+tc.premium, DecideRefused, "")
				check("premium by satellite", line+plan.InternationalPrefix+"882"+zeros(8), DecideRefused, "")
				for _, n := range plan.EmergencyPlan.Numbers {
					check("emergency", line+n, DecideEmergency, n)
				}
				h.assertClean()
			}
		}
	}
}

// The codes that hide the caller's number and the help lines keep their
// meaning next to an outside line: Spain's 067 hides the number wherever
// what follows is one, and 0 and a mobile number that starts with 67 is
// that number. In Belgium 0 and 03 211 60 00 reaches that number, not
// 116 000, and its record says "Help line" all the same: the digits are
// also 116 000 in its international form (P86).
func TestAnOutsideLineAndTheCodesAndHelpLinesItRunsInto(t *testing.T) {
	line := OutboundRule{ID: "line", Prefix: "0", StripDigits: 1, TrunkIDs: []string{"1"}}
	all := OutboundRule{ID: "all", TrunkIDs: []string{"1"}}
	fixed, mobile := "4"+strings.Repeat("0", 8), "67"+strings.Repeat("0", 7)
	antwerp := "032" + "116000"
	for _, tc := range []struct {
		country, dialled string
		rules            []OutboundRule
		kind             DecisionKind
		number           string
		hidden, helpLine bool
	}{
		{"ES", "0" + mobile, []OutboundRule{line}, DecideOutbound, "+34" + mobile, false, false},
		{"ES", "0" + mobile, []OutboundRule{line, all}, DecideOutbound, "+34" + mobile, false, false},
		{"ES", "067" + fixed, []OutboundRule{line, all}, DecideOutbound, "+34" + fixed, true, false},
		{"ES", "067" + mobile, []OutboundRule{line, all}, DecideOutbound, "+34" + mobile, true, false},
		{"ES", "0670" + mobile, []OutboundRule{line}, DecideOutbound, "+34" + mobile, true, false},
		{"ES", "067" + mobile, []OutboundRule{all}, DecideOutbound, "+34" + mobile, true, false},
		{"ES", "0" + mobile, []OutboundRule{all}, DecideUnknown, "", true, false},
		{"BE", "0" + antwerp, []OutboundRule{line}, DecideOutbound, "+32" + antwerp[1:], false, true},
		{"BE", "0" + antwerp, []OutboundRule{all}, DecideOutbound, "+32116000", false, true},
		{"BE", "0116000", []OutboundRule{line}, DecideOutbound, "+32116000", false, true},
		{"BE", "0" + "0" + "0" + antwerp[1:], []OutboundRule{line}, DecideOutbound, "+32116000", false, true},
		// Without the outside line first the help line is what they meant
		{"DE", "08001110111", []OutboundRule{line}, DecideNoRoute, "", false, true},
	} {
		plan, err := numbering.Get(tc.country)
		if err != nil {
			t.Fatal(err)
		}
		h := newRoutingHarness(t, func(r *Routing) { r.Plan, r.AreaCode, r.Outbound = plan, "", tc.rules })
		d, err := h.eng.Route(t.Context(), "alice", "a1", tc.dialled, false)
		if err != nil || d.Kind != tc.kind || tc.number != "" && d.Number != tc.number || d.Anonymous != tc.hidden || d.HelpLine != tc.helpLine {
			t.Errorf("%s with %d rules: %s is %s %q (hidden %v, help line %v) %v, want %s %q (%v, %v)", tc.country, len(tc.rules), tc.dialled,
				d.Kind, d.Number, d.Anonymous, d.HelpLine, err, tc.kind, tc.number, tc.hidden, tc.helpLine)
		}
		h.a1.Dial(tc.dialled)
		h.settle()
		if rec := h.call("c1"); rec.HelpLine != tc.helpLine || tc.helpLine == (rec.To.Number != "") {
			t.Errorf("%s: the record of %s has help line %v and the number %q, want %v", tc.country, tc.dialled, rec.HelpLine, rec.To.Number, tc.helpLine)
		}
		h.a1.HangUp()
		h.settle()
	}
}

// What a help line keeps next to an outside line (P86, #2691): the number
// of one of the site's country stays hidden after the prefix too, so does
// one the call goes on to because the outside line's trunk is off, and a
// code that hides the caller's number works after the prefix as before it.
func TestAHelpLineStaysHiddenNextToAnOutsideLine(t *testing.T) {
	belgium, err := numbering.Get("BE")
	if err != nil {
		t.Fatal(err)
	}
	h := newRoutingHarness(t, func(r *Routing) {
		r.Outbound = []OutboundRule{{ID: "line", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}}}
	})
	decide := func(h *routingHarness, dev Device, dialled string) Decision {
		t.Helper()
		d, err := Decide(t.Context(), h.dir, h.r, h.alice, dev, dialled, false)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	// 0561 777447 is a poison centre in France and a Kassel number here
	if d := decide(h, Device{ID: "a1", Country: "FR"}, "90561777447"); d.Number != "+49"+"561777447" || !d.HelpLine {
		t.Errorf("a help line of the site's country after the 9: %q, help line %v", d.Number, d.HelpLine)
	}
	if d := decide(h, Device{ID: "a1"}, "9#31#116123"); d.Kind != DecideOutbound || d.Number != "+49116123" || !d.HelpLine || !d.Anonymous {
		t.Errorf("the code after the 9: %s %q, help line %v, hidden %v", d.Kind, d.Number, d.HelpLine, d.Anonymous)
	}
	if d := decide(h, Device{ID: "a1"}, "9116123"); d.Anonymous {
		t.Error("9116123 hides the number without a code")
	}
	h = newRoutingHarness(t, func(r *Routing) {
		off := r.Trunks["2"]
		off.Enabled = false
		r.Plan, r.Trunks["2"] = belgium, off
		r.Outbound = []OutboundRule{{ID: "line", Prefix: "0", StripDigits: 1, TrunkIDs: []string{"2"}}, {ID: "all", TrunkIDs: []string{"1"}}}
	})
	if d := decide(h, Device{ID: "a1"}, "0032116000"); d.Number != "+32116000" || !d.HelpLine {
		t.Errorf("past a line that is off: %q, help line %v", d.Number, d.HelpLine)
	}
}

// Digits that read as a help line stay hidden in everything the call keeps
// also when a rule that takes a digit off makes another whole number of
// them, which the call then reaches (P86, #2691): the forms after 00 and
// the country code behind an outside-line 0, Italy's national numbers that
// start with 0, and any help line of Luxembourg and Italy with a rule that
// takes a digit off without naming one.
func TestDigitsOfAHelpLineStayHiddenWhereARuleMakesAnotherNumberOfThem(t *testing.T) {
	zero := OutboundRule{ID: "line", Prefix: "0", StripDigits: 1, TrunkIDs: []string{"1"}}
	any := OutboundRule{ID: "line", StripDigits: 1, TrunkIDs: []string{"1"}}
	international := func(p *numbering.Plan, number string) []string {
		start, rest := p.InternationalPrefix+p.CountryCode, strings.TrimPrefix(number, p.NationalPrefix)
		return []string{start + rest, start + p.NationalPrefix + rest}
	}
	national := func(_ *numbering.Plan, number string) []string { return []string{number} }
	type table struct {
		country, what string
		rule          OutboundRule
		forms         func(*numbering.Plan, string) []string
		others        int // the least number of strings that reach another number
	}
	tables := []table{
		{"IT", "national", zero, national, 7},
		{"IT", "national", any, national, 16},
		{"LU", "national", any, national, 10},
	}
	for _, country := range []string{"AT", "BE", "CH", "DE", "FR", "GB", "IE", "IT", "LI", "NL"} {
		tables = append(tables, table{country, "international", zero, international, 6})
	}
	for _, tc := range tables {
		t.Run(tc.country+" "+tc.what+" "+tc.rule.Prefix, func(t *testing.T) {
			plan, err := numbering.Get(tc.country)
			if err != nil {
				t.Fatal(err)
			}
			h := newRoutingHarness(t, func(r *Routing) { r.Plan, r.Outbound = plan, []OutboundRule{tc.rule} })
			seen, others := map[string]bool{}, 0
			for _, line := range plan.HelpLines {
				for _, dialled := range tc.forms(plan, line.Number) {
					d, err := Decide(t.Context(), h.dir, h.r, h.alice, Device{ID: "a1"}, dialled, false)
					if err != nil {
						t.Fatal(err)
					}
					if seen[dialled] || d.Kind == DecideEmergency {
						continue
					}
					seen[dialled] = true
					if !d.HelpLine {
						t.Errorf("%s is %s %q and not hidden", dialled, d.Kind, d.Number)
					}
					if _, itself := plan.HelpLine(d.Number); itself || d.Kind != DecideOutbound {
						continue
					}
					others++
					h.a1.Dial(dialled)
					h.settle()
					live, err := h.eng.Calls(t.Context())
					if err != nil || len(live) != 1 {
						t.Fatalf("%s: live %+v %v", dialled, live, err)
					}
					id := live[0].ID
					h.advance(2 * time.Second)
					h.a1.HangUp()
					h.settle()
					rec := h.call(id)
					if !rec.HelpLine || rec.Outcome != OutcomeAnswered {
						t.Errorf("%s: help line %v, %s", dialled, rec.HelpLine, rec.Outcome)
					}
					for what, kept := range map[string]string{"the live call": fmt.Sprintf("%+v", live[0]), "the record": fmt.Sprintf("%+v %+v", rec, rec.AnsweredBy)} {
						if strings.Contains(kept, dialled) || strings.Contains(kept, d.Number) {
							t.Errorf("%s: %s names it: %s", dialled, what, kept)
						}
					}
				}
			}
			if others < tc.others {
				t.Errorf("%d strings reach another number, want at least %d", others, tc.others)
			}
			h.assertClean()
		})
	}
}

// Spain's 067 before a number across a bridge hides the caller's number,
// also where 0 and the digits after it make a mobile number.
func TestTheHideCodeBeforeANumberAcrossABridgeStaysACode(t *testing.T) {
	spain, err := numbering.Get("ES")
	if err != nil {
		t.Fatal(err)
	}
	h := newRoutingHarness(t, func(r *Routing) {
		r.Plan = spain
		r.Trunks["b"] = Trunk{ID: "b", Enabled: true, Outbound: true, Bridge: &BridgeLink{Prefix: "88"}}
		r.Outbound = []OutboundRule{{ID: "line", Prefix: "0", StripDigits: 1, TrunkIDs: []string{"1"}}}
	})
	d, err := Decide(t.Context(), h.dir, h.r, h.alice, Device{ID: "a1"}, "067"+"8820100", false)
	if err != nil || d.Number != "20100" || !d.Anonymous {
		t.Errorf("067 and 88 20100: %s %q, hidden %v, %v", d.Kind, d.Number, d.Anonymous, err)
	}
}
