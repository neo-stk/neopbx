package linktext

import "testing"

// A name holds a link only where a mail program makes one: a scheme,
// www., or a host followed by a path. Plain dotted names stay (P151b).
func TestANameHoldsALinkOnlyWhereAMailProgramMakesOne(t *testing.T) {
	for _, name := range []string{
		"Open https://elsewhere.example", "HTTP://203.0.113.7", "mailto:help", "tel:+4930123456", "javascript:alert(1)",
		"www.elsewhere.example", "Dialer WWW.elsewhere.example", "elsewhere.example/sign-in", "203.0.113.7/reset",
		"Sales pbx.fernhill-it.example/login", "elsewhere\u200b.example/x", "elsewhere\uFF0Eexample/x", "https\u200b://elsewhere",
	} {
		if !InName(name) {
			t.Errorf("no link found in %q", name)
		}
	}
	for _, name := range []string{
		"J.Robert", "Mia Weber", "nightly backup.sh", "Outlook.com add-in", "Dialer for pbx.fernhill-it.example",
		"mia.weber", "new-sign-in.elsewhere.example", "help@example.org", "Hotel: Berlin", "Big data: team", "v1.6.0", "",
	} {
		if InName(name) {
			t.Errorf("a link found in the name %q", name)
		}
	}
	if got := FreeName("www.elsewhere.example", "Someone"); got != "Someone" {
		t.Errorf("a stored name with a link: %q", got)
	}
	if got := FreeName("J.Robert", "Someone"); got != "J.Robert" {
		t.Errorf("a plain dotted name: %q", got)
	}
}
