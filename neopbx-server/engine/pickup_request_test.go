package engine

import (
	"context"
	"errors"
	"testing"
	"time"
)

func (o *pickupOffice) pickUp(req PickupRequest) (string, error) {
	o.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p, err := o.eng.PickUp(ctx, req)
	o.settle()
	return p.ID, err
}

// #500: a request picks up a ringing call named by its id, by the extension
// it rings at, or the one that rang longest. The picker's own phone rings
// and shows the caller; once it answers they talk, and the colleague's
// phone stops.
func TestARequestPicksUpARingingCall(t *testing.T) {
	for name, req := range map[string]PickupRequest{
		"by call":           {ExtensionID: "carol", CallID: "c1"},
		"by extension":      {ExtensionID: "carol", TargetID: "bob"},
		"the longest":       {ExtensionID: "carol"},
		"on one own device": {ExtensionID: "carol", DeviceID: "c1", CallID: "c1"},
	} {
		t.Run(name, func(t *testing.T) {
			o := newPickupOffice(t)
			o.a1.Dial("202")
			o.advance(time.Second)
			id, err := o.pickUp(req)
			if err != nil {
				t.Fatal(err)
			}
			if !o.c1.Ringing() || !o.b1.Ringing() {
				t.Fatalf("carol rings %v, bob %v: both ring until carol answers", o.c1.Ringing(), o.b1.Ringing())
			}
			if got := o.c1.ShownCaller().Number; got != "201" {
				t.Errorf("carol's phone shows %q", got)
			}
			o.c1.Answer()
			o.settle()
			if !o.a1.TalksTo(o.c1) || o.b1.Calls() != 0 {
				t.Fatal("carol did not pick up the call")
			}
			rec := o.call("c1")
			if rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "carol" || rec.Segments[0].Result != "picked_up" {
				t.Errorf("answered by %+v, segments %+v", rec.AnsweredBy, rec.Segments)
			}
			if live := o.liveCalls(); len(live) != 1 {
				t.Errorf("live calls %+v", live)
			}
			if own := o.call(id); own.Outcome != OutcomeFeature {
				t.Errorf("the pickup's own record %+v", own)
			}
			o.a1.HangUp()
			o.settle()
			o.assertClean()
		})
	}
}

// Who may pick up is the rule of the pickup code: another department's
// extension takes nothing, whichever way it names the call, and no phone of
// theirs rings.
func TestARequestToPickUpFollowsTheRuleOfTheCode(t *testing.T) {
	o := newPickupOffice(t)
	o.a1.Dial("202")
	o.advance(time.Second)
	for _, tc := range []struct {
		req  PickupRequest
		want error
	}{
		{PickupRequest{ExtensionID: "erik", CallID: "c1"}, ErrPickupRefused},
		{PickupRequest{ExtensionID: "erik", TargetID: "bob"}, ErrPickupRefused},
		{PickupRequest{ExtensionID: "erik", TargetID: "dave"}, ErrPickupRefused},
		{PickupRequest{ExtensionID: "erik", TargetID: "nobody"}, ErrPickupRefused},
		{PickupRequest{ExtensionID: "erik"}, ErrNothingToPickUp},
		{PickupRequest{ExtensionID: "carol", TargetID: "dave"}, ErrNothingToPickUp},
		{PickupRequest{ExtensionID: "carol", CallID: "gone"}, ErrNothingToPickUp},
		{PickupRequest{ExtensionID: "alice", CallID: "c1"}, ErrNothingToPickUp},
		{PickupRequest{ExtensionID: "carol", DeviceID: "b1", CallID: "c1"}, ErrNoDevice},
	} {
		if _, err := o.pickUp(tc.req); !errors.Is(err, tc.want) {
			t.Errorf("%+v: %v, want %v", tc.req, err, tc.want)
		}
	}
	if o.e1.Calls() != 0 || o.c1.Calls() != 0 || !o.b1.Ringing() {
		t.Error("a refused request rang a phone or stopped bob's")
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

// Asking twice for one call rings the picker's phone once, and of two people
// who pick up the first to answer has the call.
func TestTwoRequestsForOneCall(t *testing.T) {
	o := newPickupOffice(t)
	o.a1.Dial("202")
	o.advance(time.Second)
	first, err := o.pickUp(PickupRequest{ExtensionID: "carol", CallID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	if again, err := o.pickUp(PickupRequest{ExtensionID: "carol", TargetID: "bob"}); err != nil || again != first || o.c1.Calls() != 1 {
		t.Errorf("asked again: %s %v, %d calls at carol", again, err, o.c1.Calls())
	}
	if _, err := o.pickUp(PickupRequest{ExtensionID: "dave", CallID: "c1"}); err != nil {
		t.Fatal(err)
	}
	o.d1.Answer()
	o.settle()
	if !o.a1.TalksTo(o.d1) || o.c1.Calls() != 0 || o.b1.Calls() != 0 {
		t.Error("dave does not have the call alone")
	}
	if _, err := o.pickUp(PickupRequest{ExtensionID: "carol", CallID: "c1"}); !errors.Is(err, ErrNothingToPickUp) {
		t.Errorf("a call that was answered: %v", err)
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

// A picker who declines or does not answer changes nothing: the call rings
// on where it rang.
func TestAPickupNobodyAnswersLeavesTheCallRinging(t *testing.T) {
	o := newPickupOffice(t)
	o.a1.Dial("202")
	o.advance(time.Second)
	id, err := o.pickUp(PickupRequest{ExtensionID: "carol", CallID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	o.c1.HangUp()
	o.settle()
	if !o.b1.Ringing() || o.a1.Calls() != 1 || o.call(id).Outcome != OutcomeNoAnswer {
		t.Errorf("bob rings %v, alice has %d calls, the pickup ended %s", o.b1.Ringing(), o.a1.Calls(), o.call(id).Outcome)
	}
	o.b1.Answer()
	o.settle()
	if !o.a1.TalksTo(o.b1) {
		t.Error("bob cannot answer any more")
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}

// The picker's phone stops when the call is over before they answer: the
// colleague answered, or the caller gave up.
func TestAPickupThatComesTooLateStopsRinging(t *testing.T) {
	for name, over := range map[string]func(o *pickupOffice){
		"the colleague answers": func(o *pickupOffice) { o.b1.Answer() },
		"the caller gives up":   func(o *pickupOffice) { o.a1.HangUp() },
	} {
		t.Run(name, func(t *testing.T) {
			o := newPickupOffice(t)
			o.a1.Dial("202")
			o.advance(time.Second)
			id, err := o.pickUp(PickupRequest{ExtensionID: "carol", CallID: "c1"})
			if err != nil {
				t.Fatal(err)
			}
			over(o)
			o.settle()
			if o.c1.Calls() != 0 {
				t.Error("carol's phone still rings")
			}
			if rec := o.call(id); rec.Outcome != OutcomeNothingToPickUp {
				t.Errorf("outcome %s", rec.Outcome)
			}
			o.a1.HangUp()
			o.settle()
			o.assertClean()
		})
	}
}

// A call that rang at the picker's own extension before they got it is of
// whoever had it (#2777): the API refuses it whichever way it is named, as
// the pickup code does. What rings there since is theirs.
func TestAPickupTakesNothingThatRangForThePersonBefore(t *testing.T) {
	o := newPickupOffice(t)
	bob, _ := o.dir.Extension(t.Context(), "bob")
	o.a1.Dial("202")
	o.advance(time.Second)
	o.handOver(bob)
	for _, req := range []PickupRequest{{ExtensionID: "bob", CallID: "c1"}, {ExtensionID: "bob", TargetID: "bob"}, {ExtensionID: "bob"}} {
		if _, err := o.pickUp(req); !errors.Is(err, ErrNothingToPickUp) {
			t.Errorf("%+v: %v", req, err)
		}
	}
	if o.b1.Calls() != 1 {
		t.Errorf("bob's phone has %d calls", o.b1.Calls())
	}
	o.b1.Dial("*20*202")
	o.settle()
	if o.a1.TalksTo(o.b1) {
		t.Error("the code takes it")
	}
	// A colleague may still pick it up there
	if _, err := o.pickUp(PickupRequest{ExtensionID: "carol", CallID: "c1"}); err != nil {
		t.Errorf("carol: %v", err)
	}
	o.a1.HangUp()
	o.settle()
	o.d1.Dial("202")
	o.advance(time.Second)
	live := o.liveCalls()
	if _, err := o.pickUp(PickupRequest{ExtensionID: "bob", CallID: live[len(live)-1].ID}); err != nil {
		t.Errorf("a call that came since: %v", err)
	}
	o.d1.HangUp()
	o.settle()
	o.assertClean()
}

// The picker's extension goes to someone else while its phone rings for a
// pickup: the next person did not ask for the call and does not get it, and
// their own request is one of its own.
func TestAPickupEndsWithThePersonWhoAskedForIt(t *testing.T) {
	o := newPickupOffice(t)
	carol, _ := o.dir.Extension(t.Context(), "carol")
	o.a1.Dial("202")
	o.advance(time.Second)
	id, err := o.pickUp(PickupRequest{ExtensionID: "carol", CallID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	o.handOver(carol)
	if own, err := o.pickUp(PickupRequest{ExtensionID: "carol", CallID: "c1"}); err != nil || own == id {
		t.Errorf("the next person's own request: %s %v", own, err)
	}
	o.c1.Answer() // the first one, from before
	o.settle()
	if o.a1.TalksTo(o.c1) || !o.b1.Ringing() || o.call(id).Outcome != OutcomeNothingToPickUp {
		t.Errorf("the next person has the call: %s", o.call(id).Outcome)
	}
	o.a1.HangUp()
	o.settle()
	o.assertClean()
}
