package providers

import "testing"

func TestFromUserForAServerName(t *testing.T) {
	for host, want := range map[string]struct {
		provider, number, header string
		portal                   bool
	}{
		"voip.easybell.de":        {"easybell", "", HeaderPAI, true},
		"Secure.SIP.easybell.com": {"easybell", "", HeaderPAI, true},
		"tel.voip.inexio.net.":    {"inexio", "+493023125000", "", false},
		"fpbx.de":                 {"Placetel", "", HeaderPPI, false},
		// Its templates ask for none
		"sip.telekom.example": {},
		"tel.t-online.de":     {},
		"sip.2prov.net":       {},
		"":                    {},
	} {
		got, ok := FromUserFor(host)
		if ok != (want.provider != "") {
			t.Errorf("%s: %+v %v", host, got, ok)
			continue
		}
		number := ""
		if got.Number != nil {
			number = got.Number("+493023125000")
		}
		if got.Provider != want.provider || number != want.number || got.Portal != want.portal {
			t.Errorf("%s: %+v, number %q; want %+v", host, got, number, want)
		}
		if want.header != "" && got.Header != want.header {
			t.Errorf("%s: header %q, want %q", host, got.Header, want.header)
		}
	}
}
