package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// An outbound rule that takes an outside-line 9 off the front turns
// "9 116 123" into the help line: the number that goes out decides, so the
// call keeps the number nowhere, as if 116 123 had been dialled.
func TestARuleThatRewritesToAHelpLineKeepsTheNumberNowhere(t *testing.T) {
	s := newHelpLineHarness(t, "DE", func(r *Routing) {
		r.AreaCode = "30"
		r.Outbound = []OutboundRule{{ID: "r9", Prefix: "9", StripDigits: 1, TrunkIDs: []string{"1"}}}
	})
	s.carrier.SetNumber("116123", fake.Behaviour{AnswerAfter: time.Second})
	s.a1.Dial("9116123")
	s.advance(2 * time.Second)
	if dials := s.carrier.Dials(); len(dials) != 1 || dials[0].Number != "116123" {
		t.Fatalf("the trunk was dialled with %+v, want 116123", dials)
	}
	s.a1.HangUp()
	s.settle()
	if rec := s.call("c1"); !rec.HelpLine || rec.To.Number != "" {
		t.Errorf("record %+v", rec)
	}
	s.noLeak("116123")
	s.assertClean()
}

// Joining a call with a call to a help line (an attended transfer, or a
// merge into a conference of three) moves the help line into the other
// call: that call then keeps no number either, its recording ends and
// nobody can listen in.
func TestJoiningACallToAHelpLineMarksTheCallItJoins(t *testing.T) {
	for _, merge := range []bool{false, true} {
		name := "join"
		if merge {
			name = "merge"
		}
		t.Run(name, func(t *testing.T) {
			s := newHelpLineHarness(t, "DE")
			s.carrier.SetNumber("116123", fake.Behaviour{AnswerAfter: time.Second})
			s.a1.Dial("202")
			s.advance(time.Second)
			if !s.a1.TalksTo(s.b1) || s.companions != 1 {
				t.Fatalf("alice and bob talk %v, %d companions", s.a1.TalksTo(s.b1), s.companions)
			}
			s.b1.Hold()
			s.b1.Dial("116123")
			s.advance(2 * time.Second)
			if !s.b1.TalksTo(s.carrier) {
				t.Fatal("bob does not talk to the help line")
			}
			ctx := context.Background()
			var err error
			if merge {
				err = s.eng.Merge(ctx, "c1", "c2", "bob")
			} else {
				err = s.eng.JoinCalls(ctx, "c1", "c2", "bob")
			}
			if err != nil {
				t.Fatal(err)
			}
			s.settle()
			if !s.a1.TalksTo(s.carrier) {
				t.Fatal("alice does not talk to the help line")
			}
			err = s.eng.WithCall(ctx, "c1", func(c *Call) error {
				if !c.HelpLine() {
					t.Error("the call the help line joined is no help-line call")
				}
				if c.Companion("test-recorder") != nil {
					t.Error("the recording companion stayed")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.eng.Target(ctx, "c1", "", "alice"); !errors.Is(err, ErrNotPossibleForThisCall) {
				t.Errorf("listening in on the joined call: %v", err)
			}
			s.a1.HangUp()
			if merge {
				s.b1.HangUp()
			}
			s.settle()
			s.noLeak("116123")
			s.assertClean()
		})
	}
}
