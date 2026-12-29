package asterisk

import (
	"slices"
	"testing"
)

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

// Without Asterisk's list an endpoint is unsure until an event tells of it, also
// when it told that the contact is gone, or until a list comes after all.
func TestContactsWithoutAList(t *testing.T) {
	var c Contacts
	note := func(resource string, st ContactStatus) {
		c.Note(ContactStatusChange{Endpoint: Endpoint{Tech: "PJSIP", Resource: resource}, Contact: Contact{URI: "sip:" + resource, Status: st}})
	}
	want := func(when string, unsure ...string) {
		t.Helper()
		for _, r := range []string{"early", "online", "gone", "later"} {
			if got := c.Unsure(r); got != slices.Contains(unsure, r) {
				t.Errorf("%s: %s is unsure: %v", when, r, got)
			}
		}
	}
	note("early", ContactRemoved)
	want("before the list")
	c.Fail([]ListedContact{{Resource: "online", Status: ContactReachable}})
	want("after it failed", "gone", "later")
	note("gone", ContactRemoved)
	want("after an event", "later")
	if c.Refused("early") || c.Refused("gone") {
		t.Error("a contact that is gone counts as refused")
	}
	c.List(nil)
	want("after a list")
	c.Forget()
	want("after a new connection")
}
