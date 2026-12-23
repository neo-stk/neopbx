package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// handOver gives an extension to another person now and answers the person
// before and the one after.
func (h *harness) handOver(x Extension) (before, after Person) {
	h.advance(time.Second)
	x.HandedAt = h.clk.Now()
	h.dir.AddExtension(x)
	h.advance(time.Second)
	return Person{{ExtensionID: x.ID, Until: x.HandedAt}}, Person{{ExtensionID: x.ID, Since: x.HandedAt}}
}

// Bob's extension goes to someone else while he talks (#2777): the call
// stays his for every request, also after a restart, and the next person
// has no part in it, not from another phone of the extension either.
func TestACallStaysWithThePersonOnItWhenTheExtensionIsHandedOver(t *testing.T) {
	for _, restart := range []bool{false, true} {
		name := map[bool]string{false: "running", true: "after a restart"}[restart]
		t.Run(name, func(t *testing.T) {
			s := newTakeHarness(t)
			s.talkingOn()
			bob, next := s.handOver(s.bob)
			if restart {
				s.stopEngine()
				s.startEngine()
				s.ast.Disconnect()
				s.ast.Reconnect()
				s.settle()
			}
			ctx := context.Background()
			if err := s.eng.Hold(ctx, "c1", "bob", As(next)); !errors.Is(err, ErrNotParty) {
				t.Errorf("the next person holds: %v", err)
			}
			if err := s.eng.Transfer(ctx, "c1", "bob", "201", As(next)); !errors.Is(err, ErrNotParty) {
				t.Errorf("the next person transfers: %v", err)
			}
			if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2", Take: true, Person: next}); !errors.Is(err, ErrNotParty) {
				t.Errorf("the next person takes it: %v", err)
			}
			if _, err := s.move(MoveRequest{ExtensionID: "bob", DeviceID: "b2", Person: bob}); !errors.Is(err, ErrNotMovable) {
				t.Errorf("Bob moves it to a phone that is not his any more: %v", err)
			}
			s.b2.Dial("*88")
			s.settle()
			if !s.a1.TalksTo(s.b1) {
				t.Fatal("the take code brought the call over")
			}
			if list, _ := s.eng.OwnCalls(ctx, next); len(list) != 0 {
				t.Errorf("the next person's calls %+v", list)
			}
			if list, _ := s.eng.OwnCalls(ctx, bob); len(list) != 1 || list[0].DeviceID != "b1" || list[0].ExtensionID != "bob" || list[0].Movable {
				t.Errorf("Bob's calls %+v", list)
			}
			c := s.liveCalls()[0]
			if c.PartOf(bob) != "bob" || c.PresentAs(bob) != "bob" || c.PartOf(next) != "" || c.PresentAs(next) != "" {
				t.Errorf("the call is Bob's %q, the next person's %q", c.PartOf(bob), c.PartOf(next))
			}
			// Someone with a right for the extension acts for it as before
			if err := s.eng.Hold(ctx, "c1", "bob", ForAnother()); err != nil {
				t.Errorf("hold for the extension: %v", err)
			}
			if err := s.eng.Resume(ctx, "c1", "bob", As(bob)); err != nil {
				t.Errorf("Bob resumes: %v", err)
			}
			s.b1.HangUp()
			s.settle()
		})
	}
}

// A call that rings while the extension changes hands rings for who had
// it: the next person does not pick it up as their own, and the one that
// comes after the change is theirs alone.
func TestACallThatRingsWhenTheExtensionIsHandedOverIsNotTheNextPersons(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Pickup = Pickup{Code: "*20*", Allowed: func(context.Context, Extension, Extension) bool { return false }}
	})
	alice, bob := h.user("alice", "201", "Alice Example"), h.user("bob", "202", "Bob Example")
	a1, b1 := h.device(alice, "a1", fake.Behaviour{}), h.device(bob, "b1", fake.Behaviour{})
	ctx := context.Background()
	a1.Dial("202")
	h.settle()
	before, next := h.handOver(bob)
	if err := h.eng.HangUpRinging(ctx, "c1", "bob", As(next)); !errors.Is(err, ErrNotParty) {
		t.Errorf("the next person declines: %v", err)
	}
	if c := h.liveCalls()[0]; c.RingsForAs(before) != "bob" || c.PartOf(next) != "" {
		t.Errorf("it rings for %q, for the next person %q", c.RingsForAs(before), c.PartOf(next))
	}
	b2 := h.device(bob, "b2", fake.Behaviour{})
	b2.Dial("*20*202")
	h.settle()
	if a1.TalksTo(b2) || !b1.Ringing() {
		t.Error("the pickup code took the call")
	}
	a1.HangUp()
	h.settle()
	a1.Dial("202")
	h.settle()
	c := h.liveCalls()[0]
	if c.PartOf(before) != "" || c.RingsForAs(next) != "bob" {
		t.Errorf("a new call rings for %q, for who had the extension %q", c.RingsForAs(next), c.PartOf(before))
	}
	b1.Answer()
	h.settle()
	if err := h.eng.Hold(ctx, c.ID, "bob", As(next)); err != nil {
		t.Errorf("the next person holds their own call: %v", err)
	}
	a1.HangUp()
	h.settle()
}

// Whoever logs out of a shared phone during a call keeps the call, also
// when someone else logs in there and the server restarts.
func TestASharedPhonesCallStaysWithWhoWasLoggedIn(t *testing.T) {
	s := newTakeHarness(t)
	s.talkingOn()
	kim := s.user("kim", "203", "Kim Example")
	s.dir.AddDevice(Device{ID: "b1", ExtensionID: kim.ID})
	for _, restart := range []bool{false, true} {
		if restart {
			s.stopEngine()
			s.startEngine()
			s.ast.Disconnect()
			s.ast.Reconnect()
			s.settle()
		}
		c := s.liveCalls()[0]
		if bob, kim := (Person{{ExtensionID: "bob"}}), (Person{{ExtensionID: "kim"}}); c.PartOf(bob) != "bob" || c.PartOf(kim) != "" {
			t.Errorf("restarted %v: the call is Bob's %q, Kim's %q", restart, c.PartOf(bob), c.PartOf(kim))
		}
	}
	s.b1.HangUp()
	s.settle()
	if rec := s.call("c1"); rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "bob" {
		t.Errorf("answered by %+v", rec.AnsweredBy)
	}
}

// A phone that rang at the change and is answered after it: whoever has the
// extension now talks there, so the call is theirs from the answer on, and
// the person before, for whom it rang, has no part in it any more. A call
// the person before placed stays theirs, whenever it is answered.
func TestACallAnsweredAfterTheHandOverIsOfWhoAnswered(t *testing.T) {
	h := newHarness(t)
	alice, bob := h.user("alice", "201", "Alice Example"), h.user("bob", "202", "Bob Example")
	a1, b1 := h.device(alice, "a1", fake.Behaviour{}), h.device(bob, "b1", fake.Behaviour{})
	ctx := context.Background()
	a1.Dial("202")
	h.settle()
	bobBefore, bobNext := h.handOver(bob)
	aliceBefore, aliceNext := h.handOver(alice)
	b1.Answer()
	h.settle()
	c := h.liveCalls()[0]
	if c.PartOf(bobNext) != "bob" || c.PresentAs(bobNext) != "bob" || c.PartOf(bobBefore) != "" || c.PresentAs(bobBefore) != "" {
		t.Errorf("the answered call is of who has the extension %q, of who had it %q", c.PartOf(bobNext), c.PartOf(bobBefore))
	}
	if c.PartOf(aliceBefore) != "alice" || c.PartOf(aliceNext) != "" {
		t.Errorf("the placed call is of who placed it %q, of who has the extension %q", c.PartOf(aliceBefore), c.PartOf(aliceNext))
	}
	if err := h.eng.Hold(ctx, "c1", "bob", As(bobBefore)); !errors.Is(err, ErrNotParty) {
		t.Errorf("who had the extension holds: %v", err)
	}
	if err := h.eng.Hold(ctx, "c1", "bob", As(bobNext)); err != nil {
		t.Errorf("who answered holds: %v", err)
	}
	if list, _ := h.eng.OwnCalls(ctx, bobBefore); len(list) != 0 {
		t.Errorf("own calls of who had the extension %+v", list)
	}
	if list, _ := h.eng.OwnCalls(ctx, bobNext); len(list) != 1 || list[0].DeviceID != "b1" {
		t.Errorf("own calls of who answered %+v", list)
	}
	a1.HangUp()
	h.settle()
}
