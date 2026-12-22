package numbering

import (
	"slices"
	"strings"
	"testing"
)

// The countries of #1858: how ordinary numbers are read from every form a
// person dials, what the caller ID looks like towards a provider, the
// emergency numbers and look-alikes, and the ranges that are refused. The
// numbers are the regulators' numbers for drama or lie in ranges nobody
// can have (examplenumbers/numbers.json).
func TestNumbersOfTheCountriesOfIssue1858(t *testing.T) {
	zeros := strings.Repeat("0", 6)
	type dialled struct{ in, area, want string }
	for _, tc := range []struct {
		country   string
		numbers   []dialled
		refused   []string // no number of the outside world
		national  [2]string
		emergency []string
		forms     map[string]string
		none      []string // reads like an emergency number and is none
		premium   []string // refused by default on a new server
		mobile    []string
	}{
		{"GB", []dialled{
			{"020 7946 0123", "", "+442079460123"},
			{"0044 20 7946 0123", "", "+442079460123"}, {"7946 0123", "20", "+442079460123"},
			{"07700 900123", "", "+447700900123"}, {"101", "20", "+44101"}, {"0800 1111", "20", "+448001111"},
		}, []string{"118500", "1471", "0207946"}, [2]string{"+442079460123", "02079460123"},
			[]string{"999", "112", "18000"},
			map[string]string{"18000": "18000", "+44 18000": "18000", "999": "999", "0999": "999", "+44 999": "999", "0044 (0) 112": "112", "141 999": "999", "141112": "112", "141+44999": "999"},
			[]string{"9990", "99", "110", "911", "111", "101", "+353999"}, []string{"+449"}, []string{"+447700900123"}},
		{"IE", []dialled{
			{"020 912 3456", "", "+353209123456"}, {"+353 20 912 3456", "", "+353209123456"}, {"00353209123456", "", "+353209123456"},
			{"912 3456", "20", "+353209123456"}, {"089 011 0123", "", "+353890110123"}, {"1800" + zeros, "1", "+3531800" + zeros},
		}, []string{"11850"},
			[2]string{"+353209123456", "0209123456"}, []string{"112", "999"},
			map[string]string{"999": "999", "0112": "112", "+353999": "999", "00353 0 112": "112", "141 999": "999"},
			[]string{"9999", "110", "911", "116000", "+44999"}, nil, []string{"+353890110123"}},
		{"NL", []dialled{
			{"089 123 4567", "", "+31891234567"}, {"003189 1234567", "", "+31891234567"},
			{"123 4567", "89", "+31891234567"}, {"144", "20", "+31144"}, {"14020", "20", "+3114020"}, {"113", "20", "+31113"},
		}, []string{"1233", "0123"}, [2]string{"+31891234567", "0891234567"}, []string{"112"},
			map[string]string{"112": "112", "0112": "112", "+31112": "112", "0031 0112": "112"},
			[]string{"113", "144", "1120", "999", "011212", "+32112"}, []string{"+31900", "+31906", "+31909"}, []string{"+3161"}},
		{"BE", []dialled{
			{"079 70 00 00", "", "+3279700000"}, {"+32 79 70 00 00", "", "+3279700000"}, {"0032 79700000", "", "+3279700000"},
			{"70 00 00", "79", "+3279700000"}, {"105", "2", "+32105"}, {"1722", "2", "+321722"}, {"1733", "2", "+321733"}, {"070 245 245", "", "+3270245245"},
		}, []string{"1207", "0797"}, [2]string{"+3279700000", "079700000"},
			[]string{"112", "100", "101", "102", "103", "104", "106", "107", "108", "110", "1813", "1712"},
			map[string]string{"100": "100", "0101": "101", "+32 112": "112", "0032 0 100": "100", "1813": "1813"},
			[]string{"105", "1000", "111", "999", "116000", "0032116000", "+31112"}, []string{"+3290"}, []string{"+3247", "+3245"}},
		{"LI", []dialled{
			{"400 12 34", "", "+4234001234"}, {"+423 400 12 34", "", "+4234001234"}, {"00423 4001234", "", "+4234001234"},
			// 0 is the short way to Switzerland
			{"051 012 34 56", "", "+41510123456"}, {"0041 51 012 34 56", "", "+41510123456"},
		}, []string{"0112", "400123", "051 012", "0400123"}, [2]string{"+4234001234", "4001234"},
			[]string{"112", "117", "118", "143", "144", "145", "147", "1414"},
			map[string]string{"1414": "1414", "117": "117", "0144": "144", "+423112": "112", "00423118": "118"},
			[]string{"110", "1415", "1170", "+4230112", "+41117"}, []string{"+423900", "+423901", "+423906", "+41900", "+41901", "+41906"}, []string{"+4236", "+4237"}},
		{"DK", []dialled{
			{"20 01 23 45", "", "+4520012345"}, {"+45 20 01 23 45", "", "+4520012345"}, {"0045 20012345", "", "+4520012345"},
			{"114", "", "+45114"}, {"1813", "", "+451813"},
		}, []string{"2001234", "200123456", "0112"}, [2]string{"+4520012345", "20012345"}, []string{"112"},
			map[string]string{"112": "112", "0112": "112", "+45112": "112", "0045112": "112"},
			[]string{"114", "1813", "1120", "999", "+450112"}, []string{"+4590"}, nil},
		{"PL", []dialled{
			{"90 123 45 67", "", "+48901234567"}, {"+48 90 123 45 67", "", "+48901234567"}, {"0048901234567", "", "+48901234567"},
			{"989", "", "+48989"}, {"19115", "", "+4819115"},
		}, []string{"9012345", "19000"}, [2]string{"+48901234567", "901234567"},
			[]string{"112", "984", "985", "986", "987", "991", "992", "993", "994", "995", "996", "997", "998", "999"},
			map[string]string{"997": "997", "0998": "998", "+48999": "999", "0048112": "112"},
			[]string{"989", "9970", "110", "911", "+480999", "+44999"}, []string{"+48700", "+48701", "+48703", "+48704", "+48708", "+48118"}, []string{"+4850", "+4888"}},
		{"CZ", []dialled{
			{"780 123 456", "", "+420780123456"}, {"+420 780 123 456", "", "+420780123456"}, {"00420780123456", "", "+420780123456"},
			{"1188", "", "+4201188"}, {"1239", "", "+4201239"}, {"14000", "", "+420" + "14000"}, {"199", "", "+420199"},
		}, []string{"78012345", "1300"}, [2]string{"+420780123456", "780123456"},
			[]string{"112", "150", "155", "156", "158"},
			map[string]string{"150": "150", "0155": "155", "+420158": "158", "00420112": "112"},
			[]string{"151", "152", "1500", "110", "999", "+4200112"}, []string{"+420900", "+420905", "+420906", "+420908", "+420909", "+420976", "+420118"}, []string{"+420601", "+420777"}},
		{"ES", []dialled{
			{"4" + zeros + "00", "", "+344" + zeros + "00"}, {"0034 4" + zeros + "00", "", "+344" + zeros + "00"},
			{"012", "", "+34012"}, {"060", "", "+34060"}, {"011", "", "+34011"}, {"016", "", "+34016"}, {"11888", "", "+3411888"}},
			[]string{"0123", "1234", "60012345"}, [2]string{"+344" + zeros + "00", "4" + zeros + "00"},
			[]string{"112", "061", "062", "080", "085", "088", "091", "092", "1006"},
			map[string]string{"112": "112", "091": "091", "0091": "091", "+34 061": "061", "0034 062": "062", "067 112": "112", "067091": "091", "1006": "1006"},
			[]string{"61", "91", "060", "067", "0610", "110", "999", "+33061"}, []string{"+34803", "+34806", "+34807", "+34905", "+34907", "+34118"}, []string{"+346", "+3471", "+3474"}},
		{"US", []dialled{
			{"1 212 555 0123", "", "+12125550123"}, {"(212) 555-0123", "", "+12125550123"}, {"+1 212 555 0123", "", "+12125550123"},
			{"555-0123", "212", "+12125550123"}, {"011 44 20 7946 0123", "", "+442079460123"}, {"211", "212", "+1211"},
		}, []string{"555-0123", "212 555 012"}, [2]string{"+12125550123", "12125550123"},
			[]string{"911", "988"},
			map[string]string{"911": "911", "9911": "911", "1911": "911", "+1911": "911", "011 1 911": "911", "0911": "911", "*67911": "911", "9 988": "988"},
			[]string{"9111", "112", "999", "411", "00911", "912", "+44911"}, []string{"+1900", "+1411", "+1876", "+1809"}, nil},
	} {
		t.Run(tc.country, func(t *testing.T) {
			p := plan(t, tc.country)
			for _, d := range tc.numbers {
				if got, err := p.Dialled(d.in, d.area); err != nil || got != d.want {
					t.Errorf("Dialled(%q, %q) = %q, %v; want %s", d.in, d.area, got, err, d.want)
				}
			}
			for _, in := range tc.refused {
				if got, err := p.Dialled(in, ""); err == nil {
					t.Errorf("Dialled(%q) = %q, want no number", in, got)
				}
			}
			e164, national := tc.national[0], tc.national[1]
			if got := p.Format(e164, FormatNational); got != national {
				t.Errorf("national form of %s is %q, want %s", e164, got, national)
			}
			if got := p.Format(e164, FormatInternational00); got != p.InternationalPrefix+e164[1:] {
				t.Errorf("international form of %s is %q", e164, got)
			}
			for _, as := range []string{e164, national, p.InternationalPrefix + e164[1:]} {
				if got, ok := p.Received(as, FormatE164); !ok || got != e164 {
					t.Errorf("Received(%q) = %q, %v; want %s", as, got, ok, e164)
				}
			}
			if !slices.Equal(p.EmergencyPlan.Numbers, tc.emergency) {
				t.Errorf("emergency numbers %v, want %v", p.EmergencyPlan.Numbers, tc.emergency)
			}
			for in, want := range tc.forms {
				if got, ok := p.Emergency(in); !ok || got != want {
					t.Errorf("Emergency(%q) = %q, %v; want %s", in, got, ok, want)
				}
			}
			for _, in := range tc.none {
				if got, ok := p.Emergency(in); ok {
					t.Errorf("Emergency(%q) = %q, want none", in, got)
				}
			}
			for _, r := range tc.premium {
				if !slices.ContainsFunc(p.RefusedByDefault, func(x Range) bool { return x.Prefix == r }) {
					t.Errorf("%s is not refused by default", r)
				}
				for _, d := range tc.numbers {
					if strings.HasPrefix(d.want, r) && r != "+34118" && r != "+420118" {
						t.Errorf("the refused range %s holds the ordinary number %s", r, d.want)
					}
				}
			}
			for _, m := range tc.mobile {
				if !p.Mobile(m) {
					t.Errorf("%s is no mobile number", m)
				}
			}
		})
	}
}

// Ireland's 15XX numbers cost extra, and their digits also start Dublin's
// 01 5 numbers: only the ten-digit ones are no number, in every form.
func TestIrelandsPremiumNumbersDoNotTakeDublinsAway(t *testing.T) {
	p := plan(t, "IE")
	dublin := "01" + "5" + strings.Repeat("0", 6)
	if got, err := p.Dialled(dublin, ""); err != nil || got != "+3531"+dublin[2:] {
		t.Errorf("Dialled(%s) = %q, %v", dublin, got, err)
	}
	for _, code := range []string{"1512", "1520", "1550", "1599"} {
		n := code + strings.Repeat("0", 6)
		for _, in := range []string{n, "0" + n, "+353" + n, "00353" + n} {
			if got, err := p.Dialled(in, "1"); err == nil {
				t.Errorf("Dialled(%s) = %q, want no number", in, got)
			}
		}
	}
}

// On a server in Liechtenstein 0 and a Swiss number reaches Switzerland, so
// Switzerland's paid numbers are refused there like the country's own.
func TestLiechtensteinRefusesSwissPaidNumbers(t *testing.T) {
	p := plan(t, "LI")
	for _, code := range []string{"900", "901", "906"} {
		e, err := p.Dialled("0"+code+strings.Repeat("0", 6), "")
		if err != nil || !strings.HasPrefix(e, "+41"+code) {
			t.Fatalf("Dialled(0%s...) = %q, %v", code, e, err)
		}
		if !slices.ContainsFunc(p.RefusedByDefault, func(r Range) bool { return strings.HasPrefix(e, r.Prefix) }) {
			t.Errorf("%s is not refused by default", e)
		}
	}
}

// 18000, the text relay's emergency code, is no local number: with an area
// code of four digits it had the length of one.
func TestBritainsTextRelayEmergencyCodeIsNoLocalNumber(t *testing.T) {
	if n, ok := plan(t, "GB").Emergency("18000"); !ok || n != "18000" {
		t.Fatalf("Emergency(18000) = %q, %v", n, ok)
	}
}
