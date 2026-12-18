package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// addHarness: alice talks to bob; carol and dave can be added.
func addHarness(t *testing.T) (*harness, *fake.Phone, *fake.Phone, *fake.Phone) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice")
	bob := h.user("bob", "202", "Bob")
	carol := h.user("carol", "203", "Carol")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{})
	c1 := h.device(carol, "c1", fake.Behaviour{})
	a1.Dial("202")
	h.settle()
	b1.Answer()
	h.settle()
	if !a1.TalksTo(b1) {
		t.Fatal("alice and bob do not talk")
	}
	return h, a1, b1, c1
}

// Bob adds carol's number to his call with alice directly: carol rings
// while alice and bob go on talking without a tone, the call names the
// add while it rings, and once carol answers the three talk in one call
// (#283).
func TestAddingANumberRingsItAndJoinsTheAnswerToTheCall(t *testing.T) {
	h, a1, b1, c1 := addHarness(t)
	ctx := context.Background()
	id, err := h.eng.AddParty(ctx, "c1", "bob", "203")
	if err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !c1.Ringing() || !a1.TalksTo(b1) || a1.Hears() == "ringback" || b1.Hears() == "ringback" {
		t.Fatalf("carol rings %v, alice and bob talk %v", c1.Ringing(), a1.TalksTo(b1))
	}
	live := h.liveCalls()
	var first *CallSnapshot
	for i := range live {
		if live[i].ID == "c1" {
			first = &live[i]
		}
	}
	if first == nil || first.Adding == nil || first.Adding.CallID != id || first.Adding.By != "bob" || first.Adding.To.Number != "203" {
		t.Fatalf("the call does not name the add: %+v", first)
	}
	c1.Answer()
	h.settle()
	if !a1.TalksTo(c1) || !b1.TalksTo(c1) || !a1.TalksTo(b1) {
		t.Fatalf("the three do not talk: a-c %v b-c %v a-b %v", a1.TalksTo(c1), b1.TalksTo(c1), a1.TalksTo(b1))
	}
	live = h.liveCalls()
	if len(live) != 1 || len(live[0].Parties) != 3 || live[0].Adding != nil {
		t.Fatalf("live calls after the answer %+v", live)
	}
	a1.HangUp()
	b1.HangUp()
	h.settle()
	h.advance(10 * time.Second)
	h.assertClean()
}

// A ringing add can be cancelled; and adding is refused for an emergency
// number, on hold, in a call of three, and by someone not on the call.
func TestAddingANumberCanBeCancelledAndIsRefusedWhereItMayNot(t *testing.T) {
	h, a1, b1, c1 := addHarness(t)
	ctx := context.Background()
	if _, err := h.eng.AddParty(ctx, "c1", "bob", "203"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if _, err := h.eng.AddParty(ctx, "c1", "bob", "203"); !errors.Is(err, ErrNotPossibleForThisCall) {
		t.Errorf("a second add while one rings: %v", err)
	}
	if err := h.eng.CancelAdd(ctx, "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if c1.Ringing() || !a1.TalksTo(b1) {
		t.Fatalf("after the cancel carol rings %v, alice and bob talk %v", c1.Ringing(), a1.TalksTo(b1))
	}
	if live := h.liveCalls(); len(live) != 1 || live[0].Adding != nil {
		t.Fatalf("live calls after the cancel %+v", live)
	}
	for number, want := range map[string]error{"112": ErrTransferRefused, "*30#": ErrTransferRefused, "999": ErrTransferRefused} {
		if _, err := h.eng.AddParty(ctx, "c1", "bob", number); !errors.Is(err, want) {
			t.Errorf("adding %s: %v, want %v", number, err, want)
		}
	}
	if _, err := h.eng.AddParty(ctx, "c1", "carol", "203"); !errors.Is(err, ErrNotParty) {
		t.Errorf("adding by someone not on the call: %v", err)
	}
	if err := h.eng.Hold(ctx, "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if _, err := h.eng.AddParty(ctx, "c1", "bob", "203"); !errors.Is(err, ErrOnHold) {
		t.Errorf("adding on hold: %v", err)
	}
	if err := h.eng.Resume(ctx, "c1", "bob"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if _, err := h.eng.AddParty(ctx, "c1", "bob", "203"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	c1.Answer()
	h.settle()
	if _, err := h.eng.AddParty(ctx, "c1", "bob", "203"); !errors.Is(err, ErrNotTwoParties) {
		t.Errorf("adding in a call of three: %v", err)
	}
	a1.HangUp()
	b1.HangUp()
	h.settle()
	h.advance(10 * time.Second)
	h.assertClean()
}
