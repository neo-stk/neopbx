package linktext

import "testing"

// A name holds a link only where a mail program makes one: a scheme,
// www., or a host followed by a path. Plain dotted names stay (P151b).
func TestANameHoldsALinkOnlyWhereAMailProgramMakesOne(t *testing.T) {
	for _, name := range []string{
		"Open https://elsewhere.example", "HTTP://203.0.113.7", "mailto:help", "tel:+493023125456", "javascript:alert(1)",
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

func TestAMailLeavesOutANameWithAnythingAMailProgramMayLink(t *testing.T) {
	for _, name := range []string{"ops@fernhill", "backup.sh", "fernhill-it.example:8080", "pbx.example/x?y#z",
		"Ben <ben.schulz>", "<ben>@x", "[2001:db8::1]", "[10.0.0.1]", "Wallboard v1.2", "203.0.113.9", "https://x", "www.x",
		"mailto:ben", "J.Robert", "elsewhere​.example"} {
		if !InMail(name) {
			t.Errorf("%q stays in a mail", name)
		}
	}
	for _, name := range []string{"Wallboard", "Laptop of Ben", "Click to call: Firefox", "Büro 2", "Ноутбук", "v2", "J. Robert"} {
		if InMail(name) {
			t.Errorf("%q is left out of a mail", name)
		}
	}
}
