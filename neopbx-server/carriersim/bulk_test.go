package carriersim

import (
	"strings"
	"testing"
)

func TestBulkRegisterTakesOnlyTheRFCsForm(t *testing.T) {
	good := strings.Join([]string{
		"REGISTER sip:provider.invalid SIP/2.0",
		"From: <sip:block@provider.invalid>;tag=1",
		"To: <sip:block@provider.invalid>",
		"Contact: <sip:192.0.2.10:5060;transport=tcp;line=abc;bnc>",
		"Proxy-Require: gin",
		"Require: gin",
		"Supported: timer, path",
		"Content-Length: 0", "", "",
	}, "\r\n")
	if p := BulkRegisterProblem(good); p != "" {
		t.Fatalf("the RFC's form is refused: %s", p)
	}
	for _, tc := range []struct{ old, new, want string }{
		{";bnc>", ">", "no bnc parameter"},
		{"<sip:192.0.2.10", "<sip:s@192.0.2.10", "has a user next to bnc"},
		{";bnc>", ";user=phone;bnc>", "a user parameter"},
		{"\r\nRequire: gin", "", "Require does not name gin"},
		{"Proxy-Require: gin\r\n", "", "Proxy-Require does not name gin"},
		{", path", "", "Supported does not name path"},
		{"<sip:192.0.2.10:5060;transport=tcp;line=abc;bnc>", "*", "no SIP address"},
	} {
		msg := strings.Replace(good, tc.old, tc.new, 1)
		if p := BulkRegisterProblem(msg); !strings.Contains(p, tc.want) {
			t.Errorf("without %q: %q, want %q", tc.old, p, tc.want)
		}
	}
}

func TestTheContactOfOneNumberOfABlock(t *testing.T) {
	got := calledContact("sip:192.0.2.10:5060;transport=tcp;bnc;line=abc", RegistrationDID(7))
	if want := "sip:" + RegistrationDID(7) + "@192.0.2.10:5060;transport=tcp;line=abc"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
