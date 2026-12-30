package calling

import "testing"

// Every easybell line names its SIP user name in From, whichever variant it has:
// the one it signs in with, not the number it registers as. A line saved by 1.0.0
// too (#3220).
func TestEasybellLinesNameTheirSignInNameInFrom(t *testing.T) {
	for _, tc := range []struct{ template, variant, transport, saved string }{
		{"easybell-sip-trunk", "registration", "udp", ""},
		{"easybell-sip-trunk", "separate-auth", "udp", ""},
		{"easybell-sip-trunk", "separate-auth", "udp", "00493023125000"},
		{"easybell-telefonanschluss", "registration", "udp", ""},
		{"easybell-telefonanschluss", "encrypted", "tls", ""},
	} {
		at, _, err := TrunkConfig(Trunk{ID: 5, TemplateID: tc.template, Variant: tc.variant, Transport: tc.transport, MainNumber: "+493023125000",
			Inputs: TrunkInputs{Login: "K12345678", RegistrationUser: tc.saved}}, "a-sip-password", []string{"+493023125000"})
		if err != nil {
			t.Fatalf("%+v: %v", tc, err)
		}
		if !at.LineInFrom || at.LineUser() != "K12345678" {
			t.Errorf("%+v names %q in From (%v)", tc, at.LineUser(), at.LineInFrom)
		}
	}
}
