package asterisk

import "testing"

// The list after a connect may be older than what the events told since: a
// phone that was checked or signed out meanwhile stays so.
func TestAnEventIsNewerThanTheListOfContacts(t *testing.T) {
	uri := func(res string) string { return "sip:" + res + "@203.0.113.10:5060" }
	event := func(res string, st ContactStatus) ContactStatusChange {
		return ContactStatusChange{Endpoint: Endpoint{Resource: res}, Contact: Contact{URI: uri(res), Status: st}}
	}
	var c Contacts
	c.Note(event("gone", ContactUnreachable))
	c.Note(event("out", ContactRemoved))
	c.List([]ListedContact{
		{"gone", ContactKey(uri("gone")), ContactNonQualified},
		{"out", ContactKey(uri("out")), ContactNonQualified},
		{"there", ContactKey(uri("there")), ContactNonQualified},
	})
	if got := c.AllUnchecked(); len(got) != 1 || got[0] != "there" {
		t.Errorf("unchecked: %v", got)
	}
	c.Note(event("there", ContactUnreachable))
	if c.Unchecked("there") {
		t.Error("a phone that was measured as gone counts as unchecked")
	}
}
