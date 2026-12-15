package numbering

import "testing"

// A short service number that is no emergency number and no help line
// goes out as dialled, never after the area code, and is no longer refused
// for being short (#1283). Emergency numbers are untouched: they are never
// a short number.
func TestShortServiceNumbersGoOutAsDialled(t *testing.T) {
	for _, tc := range []struct{ country, dialled, area, want string }{
		{"DE", "115", "30", "+49115"},
		{"DE", "11833", "30", "+4911833"},
		{"DE", "118000", "30", "+49118000"},
		{"DE", "116117", "30", "+49116117"},
		{"DE", "2312500", "30", "+49302312500"},
		{"FR", "118712", "", "+33118712"},
		{"FR", "3949", "", "+333949"},
		{"IT", "117", "", "+39117"},
		{"IT", "187", "", "+39187"},
		{"IT", "1515", "", "+391515"},
	} {
		p := plan(t, tc.country)
		if e, err := p.Dialled(tc.dialled, tc.area); err != nil || e != tc.want {
			t.Errorf("%s %s (area %q): %q %v, want %s", tc.country, tc.dialled, tc.area, e, err, tc.want)
		}
	}
	for _, tc := range []struct{ country, dialled string }{
		{"DE", "112"}, {"DE", "110"}, {"IT", "112"}, {"IT", "113"}, {"IT", "115"}, {"IT", "118"}, {"FR", "112"}, {"FR", "115"},
	} {
		p := plan(t, tc.country)
		if p.ShortNumber(tc.dialled) {
			t.Errorf("%s %s, an emergency number, reads as a short service number", tc.country, tc.dialled)
		}
		if _, ok := p.Emergency(tc.dialled); !ok {
			t.Errorf("%s %s is no emergency number any more", tc.country, tc.dialled)
		}
	}
}

// In the national dial format a short service number goes out bare, as a
// help line's short code does: "115", not "0115".
func TestShortServiceNumbersKeepTheNationalFormBare(t *testing.T) {
	for _, tc := range []struct{ country, e164, want string }{
		{"DE", "+49115", "115"}, {"DE", "+4911833", "11833"}, {"FR", "+33118712", "118712"}, {"IT", "+39117", "117"},
		{"DE", "+49302312500", "0302312500"},
	} {
		if got := plan(t, tc.country).Format(tc.e164, FormatNational); got != tc.want {
			t.Errorf("%s %s: %q, want %q", tc.country, tc.e164, got, tc.want)
		}
	}
}
