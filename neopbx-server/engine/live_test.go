package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// lastSnapshot is the call in the newest live event of a type.
func lastSnapshot(t *testing.T, s *MemorySink, typ LiveEventType) CallSnapshot {
	t.Helper()
	evs := s.Events()
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == typ && evs[i].Call != nil {
			return *evs[i].Call
		}
	}
	t.Fatalf("no live event %s", typ)
	return CallSnapshot{}
}

func TestHoldAndResumeArePublishedWithTheCall(t *testing.T) {
	s := newTwoUsers(t, fake.Behaviour{AnswerAfter: time.Second}, fake.Behaviour{})
	s.a1.Dial("202")
	s.advance(2 * time.Second)
	if !s.b1.Hold() {
		t.Fatal("no call to hold")
	}
	s.settle()
	held := lastSnapshot(t, s.sink, LiveCallHeld)
	if !held.Held || held.State != CallTalking {
		t.Errorf("held snapshot %+v", held)
	}
	calls, err := s.eng.Calls(t.Context())
	if err != nil || len(calls) != 1 || !calls[0].Held {
		t.Fatalf("live calls while held: %+v %v", calls, err)
	}
	// A second hold of the same leg says nothing new.
	s.b1.Hold()
	s.settle()
	if !s.b1.Resume() {
		t.Fatal("nothing to resume")
	}
	s.settle()
	if resumed := lastSnapshot(t, s.sink, LiveCallResumed); resumed.Held {
		t.Errorf("resumed snapshot still on hold: %+v", resumed)
	}
	s.a1.HangUp()
	s.settle()
	got := slices.Compact(s.sink.Types("c1"))
	want := []LiveEventType{LiveCallStarted, LiveCallRinging, LiveCallAnswered, LiveCallHeld, LiveCallResumed, LiveCallEnded}
	if !slices.Equal(got, want) {
		t.Errorf("live events %v, want %v", got, want)
	}
	if ended := lastSnapshot(t, s.sink, LiveCallEnded); ended.EndedBy != EndedByCaller || ended.Held {
		t.Errorf("ended snapshot %+v", ended)
	}
	s.assertClean()
}

// A phone's blind transfer is carried out by the engine: the live state
// says the parties changed and the target rings, and the call goes on.
func TestATransferIsPublishedAndTheCallGoesOn(t *testing.T) {
	h := newHarness(t)
	alice := h.user("alice", "201", "Alice Example")
	bob := h.user("bob", "202", "Bob Example")
	carol := h.user("carol", "203", "Carol Example")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	c1 := h.device(carol, "c1", fake.Behaviour{})
	a1.Dial("202")
	h.advance(2 * time.Second)
	if !b1.Transfer("203") {
		t.Fatal("no call to transfer")
	}
	h.settle()
	got := slices.Compact(h.sink.Types("c1"))
	want := []LiveEventType{LiveCallStarted, LiveCallRinging, LiveCallAnswered, LiveCallChanged, LiveCallRinging}
	if !slices.Equal(got, want) {
		t.Errorf("live events %v, want %v", got, want)
	}
	if !c1.Ringing() {
		t.Fatal("the transfer target does not ring")
	}
	a1.HangUp()
	h.settle()
	h.advance(5 * time.Second)
	h.assertClean()
}

// A call keeps the department it started in, also when a transfer takes
// it to an extension of another department: every live event of it (which
// the webhooks' call events carry) and its journal record (the call log
// and call.record) name the same one (#1888).
func TestACallTransferredToAnotherDepartmentKeepsItsDepartmentEverywhere(t *testing.T) {
	h := newHarness(t)
	alice := Extension{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "1"}
	bob := Extension{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "1"}
	carol := Extension{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "2"}
	for _, u := range []Extension{alice, bob, carol} {
		h.dir.AddExtension(u)
	}
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{AnswerAfter: time.Second})
	c1 := h.device(carol, "c1", fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("202")
	h.advance(2 * time.Second)
	if !b1.Transfer("203") {
		t.Fatal("no call to transfer")
	}
	h.advance(2 * time.Second)
	if !a1.TalksTo(c1) {
		t.Fatal("the caller does not talk to the transfer target")
	}
	a1.HangUp()
	h.settle()
	h.advance(5 * time.Second)
	var id string
	for _, ev := range h.sink.Events() {
		if ev.Call == nil {
			continue
		}
		if id == "" {
			id = ev.Call.ID
		}
		if ev.Call.ID == id && ev.Call.DepartmentID != "1" {
			t.Errorf("live event %s of the call names department %q, want 1", ev.Type, ev.Call.DepartmentID)
		}
	}
	if rec := h.call(id); rec.DepartmentID != "1" {
		t.Errorf("the journal names department %q, want 1, the department the call started in", rec.DepartmentID)
	}
	h.assertClean()
}
