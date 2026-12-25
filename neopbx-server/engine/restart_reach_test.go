package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// After a restart Asterisk calls every phone offline until it has checked its
// registration, and says nothing of the registrations it kept (#3064). Such a
// phone rings, at once after the connect too; one Asterisk measured as gone
// does not.
func TestARegisteredPhoneRingsRightAfterARestartOfAsterisk(t *testing.T) {
	for _, listed := range []bool{false, true} {
		h := newHarness(t, func(c *Config) { c.ListsContacts = true })
		alice, bob := h.user("alice", "201", "Alice"), h.user("bob", "202", "Bob")
		a1 := h.device(alice, "a1", fake.Behaviour{})
		b1 := h.device(bob, "b1", fake.Behaviour{Unqualified: true, AnswerAfter: time.Second})
		b2 := h.device(bob, "b2", fake.Behaviour{Unqualified: true})
		h.settle()
		h.ast.Disconnect()
		h.ast.Reconnect()
		if listed {
			h.ast.Tell(asterisk.ContactsListed{Contacts: []asterisk.ListedContact{
				{Resource: "dev-b1", Key: "1", Status: asterisk.ContactNonQualified},
				{Resource: "dev-b2", Key: "2", Status: asterisk.ContactUnreachable},
			}})
		}
		h.settle()
		a1.Dial("202")
		h.settle()
		if !b1.Ringing() {
			t.Fatalf("listed %v: the phone does not ring: %v", listed, h.ast.Actions())
		}
		if listed && b2.Ringing() {
			t.Error("a phone measured as gone was dialled")
		}
		h.advance(time.Second)
		a1.HangUp()
		h.assertClean()
	}
}

// A phone that went away while Asterisk was down: the caller waits the ring
// time as for any phone that does not answer, and once Asterisk has measured
// it, not at all.
func TestAPhoneGoneSinceTheRestartKeepsNobodyWaiting(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.ListsContacts, c.RingTimeout = true, 20*time.Second })
	alice, bob := h.user("alice", "201", "Alice"), h.user("bob", "202", "Bob")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	h.device(bob, "b1", fake.Behaviour{Unqualified: true, Unreachable: true})
	contact := asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: "dev-b1"}, Contact: asterisk.Contact{URI: "sip:b1", Status: asterisk.ContactUnreachable}}
	h.settle()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.ast.Tell(asterisk.ContactsListed{Contacts: []asterisk.ListedContact{{Resource: "dev-b1", Key: asterisk.ContactKey("sip:b1"), Status: asterisk.ContactNonQualified}}})
	h.settle()
	a1.Dial("202")
	h.advance(20 * time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer {
		t.Errorf("before the check: outcome %s after the ring time", rec.Outcome)
	}
	h.ast.Tell(contact)
	h.settle()
	before := len(h.ast.Actions())
	a1.Dial("202")
	h.settle()
	if rec := h.call("c2"); rec.Outcome != OutcomeUnavailable {
		t.Errorf("after the check: outcome %s at once", rec.Outcome)
	}
	for _, a := range h.ast.Actions()[before:] {
		if strings.HasPrefix(a, "originate ") {
			t.Errorf("a phone measured as gone was dialled: %s", a)
		}
	}
	h.assertClean()
}

// While Asterisk's list of contacts keeps failing, the events decide: a phone
// that is offline is not dialled for good. A list that comes later counts.
func TestWithoutAListOfContactsAnOfflinePhoneIsNotDialled(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.ListsContacts = true })
	alice, bob := h.user("alice", "201", "Alice"), h.user("bob", "202", "Bob")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{Unqualified: true})
	h.settle()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.ast.Tell(asterisk.ContactsListed{Failed: true})
	h.settle()
	a1.Dial("202")
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeUnavailable || b1.Ringing() {
		t.Errorf("without a list: outcome %q, the phone rings %v", rec.Outcome, b1.Ringing())
	}
	h.ast.Tell(asterisk.ContactsListed{Contacts: []asterisk.ListedContact{{Resource: "dev-b1", Key: "1", Status: asterisk.ContactNonQualified}}})
	h.settle()
	a1.Dial("202")
	h.settle()
	if !b1.Ringing() {
		t.Error("the phone does not ring after the list came")
	}
	a1.HangUp()
	h.assertClean()
}
