package engine

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The country's international forms of its emergency numbers are
// emergency calls (#1183): Decide takes the emergency path for them, past
// barring and block lists, and the number that goes out is the bare one.
func TestInternationalFormsOfAnEmergencyNumberAreEmergencyCalls(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Blocked = []Block{{Pattern: "*", Direction: "outbound"}}
	})
	alice := h.alice
	alice.OutboundCalls = OutboundInternal
	h.dir.AddExtension(alice)
	ctx := context.Background()
	for in, want := range map[string]string{
		"+49112": "112", "0049112": "112", "+490112": "112", "+49 (0) 110": "110", "+112": "112",
		"#31#+49112": "112", "*31#112": "112", "#31# 0049 110": "110",
		// Tones after the number, URI parameters and a phone's send key
		// (#1234).
		"112,1": "112", "112,,5": "112", "112x5": "112", "112;phone-context=+49": "112", "112#": "112", "*31#110#": "110",
		// A run of # too (P157b).
		"112##": "112", "112###": "112", "#31#112##": "112", "0112##": "112", "112" + strings.Repeat("#", 20): "112",
		// A pause or "ext" after it, any number of codes before it (P158)
		"112p4": "112", "112 ext 5": "112", "#31#*31#112": "112", "#31##31#110": "110",
		// The emergency reading comes before the check of the tones:
		// tones no phone can send still make an emergency call.
		"112,p": "112", "112x5p": "112", "112,zz": "112",
	} {
		d, err := h.eng.Route(ctx, "alice", "a1", in, false)
		if err != nil || d.Kind != DecideEmergency || d.Number != want || len(d.Trunks) == 0 || d.Anonymous || d.Tones != "" {
			t.Errorf("Route(%q) = %s %q anonymous %v tones %q %v, want the emergency path to %s", in, d.Kind, d.Number, d.Anonymous, d.Tones, err, want)
		}
	}
	for _, in := range []string{"+491120", "1120", "+43112", "49112", "11x2", "11,2", "112a", "11##2", "11p2", "1125"} {
		if d, _ := h.eng.Route(ctx, "alice", "a1", in, false); d.Kind == DecideEmergency {
			t.Errorf("Route(%q) took the emergency path", in)
		}
	}
	h.assertClean()
}

// With an area code, 49112 is a local number, not 112 in E.164 without
// its plus: it goes out as the local number it is.
func TestALocalNumberLikeTheCountryCodeAndAnEmergencyNumberIsLocal(t *testing.T) {
	h := newRoutingHarness(t, func(r *Routing) { r.AreaCode = "30" })
	ctx := context.Background()
	for in, want := range map[string]string{"49112": "+493049112", "490110": "+4930490110"} {
		d, err := h.eng.Route(ctx, "bob", "b1", in, false)
		if err != nil || d.Kind != DecideOutbound || d.Number != want {
			t.Errorf("Route(%q) = %s %q %v, want the local number %s", in, d.Kind, d.Number, err, want)
		}
	}
	h.assertClean()
}

// A server in another country than Germany takes every form of its
// country's emergency numbers for an emergency call and sends the bare
// number, and only those: a form with one more digit, other countries'
// numbers and another country's code before one of its numbers are
// ordinary calls. Austria and Switzerland have numbers that start alike
// (14x) and four-digit ones (1414, 1415); France two-digit ones (15, 17,
// 18), 3651 before a number to hide the caller's number, and 115 that
// ends like 15; Italy and Luxembourg no national prefix. No form of one
// may stand for another or for a longer number.
func TestEveryFormOfACountrysEmergencyNumberIsAnEmergencyCall(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		country string
		numbers []string
		others  []string
	}{
		{"AT", []string{"112", "122", "128", "133", "140", "141", "142", "144", "147"},
			[]string{"110", "117", "118", "143", "145", "1414", "1415", "+41144", "0041144", "+49112", "1450", "1330", "+431330"}},
		{"CH", []string{"112", "117", "118", "142", "143", "144", "145", "147", "1414", "1415"},
			[]string{"110", "122", "128", "133", "140", "141", "1410", "1416", "14140", "+43133", "0043144", "+49110", "1170", "+411180"}},
		// France's two-digit numbers and 3651, which hides the number.
		{"FR", []string{"112", "15", "17", "18", "114", "115", "119", "191", "196", "197", "116000", "116117"},
			[]string{"110", "113", "144", "150", "1700", "016", "116111", "3651", "36510199001234", "+4915", "0199001234"}},
		// Italy and Luxembourg have no national prefix.
		{"IT", []string{"112", "113", "114", "115", "118", "1530"},
			[]string{"117", "1515", "1522", "15300", "0111234567", "+390113", "+3315", "110"}},
		{"LU", []string{"112", "113"},
			[]string{"15", "17", "110", "1130", "+3520113", "+33112", "47961234"}},
		{"BE", []string{"112", "100", "101", "102", "103", "104", "106", "107", "108", "110", "1813", "1712"},
			[]string{"105", "111", "999", "1000", "18130", "116000", "+31112", "079700000"}},
		{"CZ", []string{"112", "150", "155", "156", "158"},
			[]string{"110", "151", "1500", "1188", "+4200112", "+48112", "780123456"}},
		{"DK", []string{"112"},
			[]string{"114", "1813", "1120", "999", "+450112", "+46112", "20012345"}},
		// Spain's short emergency numbers begin with a 0 of their own.
		{"ES", []string{"112", "061", "062", "080", "085", "088", "091", "092", "1006"},
			[]string{"61", "91", "016", "024", "060", "0610", "10060", "067", "+33061", "+340112"}},
		// 141 hides the caller's number before a number in both.
		{"GB", []string{"999", "112", "18000"},
			[]string{"111", "101", "99", "9990", "911", "110", "141", "+353999", "02079460123"}},
		{"IE", []string{"112", "999"},
			[]string{"110", "911", "9990", "116000", "141", "+44999", "0209123456"}},
		{"LI", []string{"112", "117", "118", "143", "144", "145", "147", "1414"},
			[]string{"110", "1415", "1170", "+4230112", "+41117", "4001234", "0510123456"}},
		{"NL", []string{"112"},
			[]string{"113", "144", "1120", "110", "999", "+32112", "0891234567"}},
		{"PL", []string{"112", "984", "985", "986", "987", "991", "992", "993", "994", "995", "996", "997", "998", "999"},
			[]string{"110", "911", "989", "9970", "+480999", "+44999", "901234567"}},
		// North America dials 011 and 1, and 9 for an outside line.
		{"US", []string{"911", "988"},
			[]string{"112", "999", "110", "411", "611", "9110", "00911", "+44911", "12125550123", "2125550123"}},
	} {
		t.Run(tc.country, func(t *testing.T) {
			plan, err := numbering.Get(tc.country)
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Sorted(slices.Values(plan.EmergencyPlan.Numbers)); !slices.Equal(got, slices.Sorted(slices.Values(tc.numbers))) {
				t.Fatalf("the plan's emergency numbers are %v, want %v", got, tc.numbers)
			}
			h := newRoutingHarness(t, func(r *Routing) {
				r.Plan = plan
				r.Blocked = []Block{{Pattern: "*", Direction: "outbound"}}
			})
			alice := h.alice
			alice.OutboundCalls = OutboundInternal
			h.dir.AddExtension(alice)
			forms := plan.EmergencyForms()
			cc := plan.CountryCode
			for _, n := range tc.numbers {
				ip := plan.InternationalPrefix
				want := []string{n, "0" + n, "+" + cc + n, ip + cc + n, "+" + n, ip + n, "#31#" + n, "*31#+" + cc + n}
				for _, pre := range plan.EmergencyPlan.DialledPrefixes {
					want = append(want, pre+n)
				}
				if plan.NationalPrefix != "" {
					want = append(want, "+"+cc+plan.NationalPrefix+n)
				}
				for _, pre := range plan.AnonymousPrefixes {
					want = append(want, pre+n, pre+ip+cc+n)
				}
				for _, f := range want {
					if forms[f] != n {
						t.Errorf("EmergencyForms()[%q] = %q, want %s", f, forms[f], n)
					}
				}
			}
			for f, n := range forms {
				if !slices.Contains(tc.numbers, n) {
					t.Errorf("%q stands for %q, which is no emergency number of %s", f, n, tc.country)
				}
				if m, ok := forms[n]; !ok || m != n {
					t.Errorf("%s is %q in the forms, want itself", n, m)
				}
				d, err := h.eng.Route(ctx, "alice", "a1", f, false)
				if err != nil || d.Kind != DecideEmergency || d.Number != n || len(d.Trunks) == 0 {
					t.Errorf("Route(%q) = %s %q %v, want the emergency path to %s", f, d.Kind, d.Number, err, n)
				}
				// One more digit is another number, unless it is a form of
				// a longer emergency number (Switzerland's 1414 after 141
				// would be one, but 141 is none there).
				for _, digit := range "0123456789" {
					longer := f + string(digit)
					if m, ok := forms[longer]; ok {
						if len(m) <= len(n) || !strings.HasPrefix(m, n) {
							t.Errorf("%q is a form of %s, %q of %s", f, n, longer, m)
						}
						continue
					}
					if _, ok := plan.Emergency(longer); ok {
						t.Errorf("Emergency(%q) is true: %s swallows a longer number", longer, n)
					}
				}
			}
			for _, in := range tc.others {
				if d, _ := h.eng.Route(ctx, "alice", "a1", in, false); d.Kind == DecideEmergency {
					t.Errorf("Route(%q) took the emergency path to %q", in, d.Number)
				}
			}
			h.assertClean()
		})
	}
}

// France hides the caller's number with 3651 before the number, digits
// that can also begin an internal number. An internal number that starts
// with 3651 stays internal; 3651 before an outside number hides the
// caller's number; 3651 before an emergency number is an emergency call,
// which always shows the number.
func TestFrancesAnonymousPrefixLeavesInternalNumbersAlone(t *testing.T) {
	plan, err := numbering.Get("FR")
	if err != nil {
		t.Fatal(err)
	}
	h := newRoutingHarness(t, func(r *Routing) { r.Plan = plan })
	carol := Extension{ID: "carol", Number: "36510", Name: "Carol", DepartmentID: "d1"}
	h.dir.AddExtension(carol)
	ctx := context.Background()
	if d, err := h.eng.Route(ctx, "alice", "a1", "36510", false); err != nil || d.Kind != DecideInternal || d.Anonymous || d.Number != "36510" {
		t.Errorf("Route(36510) = %s %q anonymous %v %v, want carol", d.Kind, d.Number, d.Anonymous, err)
	}
	if d, err := h.eng.Route(ctx, "alice", "a1", "36510199001234", false); err != nil || d.Kind != DecideOutbound || !d.Anonymous || d.Number != "+33199001234" {
		t.Errorf("Route(3651 0199001234) = %s %q anonymous %v %v, want +33199001234 hidden", d.Kind, d.Number, d.Anonymous, err)
	}
	if d, err := h.eng.Route(ctx, "alice", "a1", "365115", false); err != nil || d.Kind != DecideEmergency || d.Anonymous || d.Number != "15" {
		t.Errorf("Route(365115) = %s %q anonymous %v %v, want the emergency path to 15", d.Kind, d.Number, d.Anonymous, err)
	}
	h.assertClean()
}
