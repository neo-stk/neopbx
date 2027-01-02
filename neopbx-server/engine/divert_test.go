package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/fake"
)

func TestDivertSendsARingingCallToAnotherExtension(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice")
	bob := h.user("bob", "202", "Bob")
	recep := h.user("recep", "200", "Reception")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{})
	r1 := h.device(recep, "r1", fake.Behaviour{})
	a1.Dial("202")
	h.settle()
	if !b1.Ringing() {
		t.Fatal("bob does not ring")
	}
	// The receptionist takes the call to their own extension.
	if err := h.eng.Divert(context.Background(), "c1", "200", "recep"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if b1.Ringing() || !r1.Ringing() {
		t.Fatalf("after the divert bob rings %v, the receptionist %v", b1.Ringing(), r1.Ringing())
	}
	r1.Answer()
	h.settle()
	if !a1.TalksTo(r1) {
		t.Fatal("the caller does not talk to the receptionist")
	}
	// An answered call is transferred, not diverted.
	if err := h.eng.Divert(context.Background(), "c1", "202", "recep"); !errors.Is(err, ErrNotWaiting) {
		t.Fatalf("divert of an answered call: %v", err)
	}
	a1.HangUp()
	h.settle()
	rec := h.call("c1")
	if rec.To.ExtensionID != "recep" || rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "recep" {
		t.Fatalf("record %+v", rec)
	}
	found := false
	for _, s := range rec.Segments {
		found = found || s.Result == "diverted"
	}
	if !found {
		t.Fatalf("no diverted segment: %+v", rec.Segments)
	}
	h.assertClean()
}

func TestDivertRefusesUnknownNumbersAndTheCallerItself(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice")
	bob := h.user("bob", "202", "Bob")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{})
	a1.Dial("202")
	h.settle()
	for _, n := range []string{"999", "201"} {
		if err := h.eng.Divert(context.Background(), "c1", n, "bob"); !errors.Is(err, ErrTransferRefused) {
			t.Fatalf("divert to %s: %v", n, err)
		}
	}
	if !b1.Ringing() {
		t.Fatal("a refused divert stopped the ringing")
	}
	if err := h.eng.Divert(context.Background(), "c9", "201", "bob"); !errors.Is(err, ErrCallNotFound) {
		t.Fatalf("divert of no call: %v", err)
	}
	a1.HangUp()
	h.advance(time.Second)
	h.assertClean()
}
