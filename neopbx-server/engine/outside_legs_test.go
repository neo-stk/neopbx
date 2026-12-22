package engine

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// legsFor are who the outside legs that count by themselves count for.
func legsFor(rec CallRecord) []string {
	var out []string
	for _, l := range rec.Legs {
		if l.OutsideFor != "" {
			out = append(out, l.OutsideFor)
		}
	}
	return out
}

// numbers are the numbers of live outside calls, sorted.
func numbers(live []LiveOutside) []string {
	var out []string
	for _, l := range live {
		out = append(out, l.Number)
	}
	slices.Sort(out)
	return out
}

func outsideHarness(t *testing.T, g *testGuard) *routingHarness {
	h := newRoutingHarness(t, func(r *Routing) {
		r.Guard = g
		r.Outbound = []OutboundRule{{ID: "a", Prefix: "030", TrunkIDs: []string{"1"}}, {ID: "b", TrunkIDs: []string{"2"}}}
	})
	h.carrierA.SetNumber("+493023125010", fake.Behaviour{AnswerAfter: time.Second})
	h.carrierB.SetNumber("04066969101", fake.Behaviour{AnswerAfter: time.Second})
	return h
}

// Alice adds a second outside number to her outside call: both count
// against her calls at once and both use up her minutes, the added one from
// when it joined until it left. When the first leaves, only the added one
// counts on (#2669).
func TestAnAddedOutsideNumberCountsBesideTheCallsOwn(t *testing.T) {
	g := &testGuard{maxCalls: 2}
	h := outsideHarness(t, g)
	h.a1.Dial("030 23125010")
	h.advance(time.Minute)
	if err := h.eng.AddParty(context.Background(), "c1", "alice", "04066969101"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Minute)
	rec := h.call("c1")
	if rec.OutsideNumber != "+493023125010" || !slices.Equal(legsFor(rec), []string{"alice"}) || rec.Legs[2].OutsideNumber != "+494066969101" {
		t.Fatalf("record %+v", rec)
	}
	h.a2.Dial("030 23125012")
	h.settle()
	if rec := h.call("c2"); rec.Outcome != OutcomeLimited || !slices.Equal(numbers(g.live), []string{"+493023125010", "+494066969101"}) {
		t.Errorf("a third outside number at once: %q, the guard got %+v", rec.Outcome, g.live)
	}
	h.a2.HangUp()

	// The first number leaves; the added one stays with Alice
	h.carrierA.HangUp()
	h.settle()
	h.a2.Dial("030 23125012")
	h.settle()
	if rec := h.call("c3"); rec.Outcome == OutcomeLimited || !slices.Equal(numbers(g.live), []string{"+494066969101"}) {
		t.Errorf("a second outside number at once: %q, the guard got %+v", rec.Outcome, g.live)
	}
	h.a2.HangUp()
	// The first one's minutes are the guard's at once, as it had them (#2699)
	if e := g.ended["alice"]; len(e) == 0 || e[0].Number != "+493023125010" || e[0].Talk < 118*time.Second || e[0].Talk > 121*time.Second {
		t.Errorf("once the first number left the guard has %+v", e)
	}
	h.advance(time.Minute)
	h.a1.HangUp()
	h.settle()
	rec = h.call("c1")
	if d := rec.Legs[1].OutsideTime; d < 118*time.Second || d > 121*time.Second || rec.OutsideFor != "" || rec.To.Number != "+493023125010" {
		t.Errorf("the first number was in the call for %s, want two minutes; the call counts for %q, to %q", d, rec.OutsideFor, rec.To.Number)
	}
	if d := rec.Legs[2].OutsideTime; d < 118*time.Second || d > 121*time.Second {
		t.Errorf("the added number was in the call for %s, want two minutes", d)
	}
	var ended []LiveOutside
	for _, e := range g.ended["alice"] {
		if e.Talk > 0 {
			ended = append(ended, e)
		}
	}
	if !slices.Equal(numbers(ended), []string{"+493023125010", "+494066969101"}) {
		t.Errorf("the guard heard the end of %+v", ended)
	}
	h.assertClean()
}

// A merge of Alice's outside call with one Bob made and handed to her
// counts each number for whom it went out, and Bob's call before the merge
// and his part of the merged call add up to its talk (#2669).
func TestMergedOutsideCallsCountForWhomEachWentOut(t *testing.T) {
	g := &testGuard{}
	h := outsideHarness(t, g)
	h.b1.Dial("04066969101")
	h.advance(time.Minute)
	if err := h.eng.Transfer(context.Background(), "c1", "bob", "201"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.a1.Answer()
	h.settle()
	h.a1.Hold()
	h.a1.Dial("030 23125010")
	h.advance(time.Minute)
	if err := h.eng.Merge(context.Background(), "c2", "c1", "alice"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	rec := h.call("c2")
	if rec.OutsideFor != "alice" || rec.OutsideNumber != "+493023125010" || !slices.Equal(legsFor(rec), []string{"bob"}) {
		t.Fatalf("the merged call counts for %q, its legs for %v", rec.OutsideFor, legsFor(rec))
	}
	h.advance(time.Minute)
	h.b1.Dial("04066969102")
	h.settle()
	if !slices.Equal(numbers(g.live), []string{"+494066969101"}) || g.live[0].Talk < 59*time.Second || g.live[0].Talk > 61*time.Second {
		t.Errorf("of Bob's outside calls the guard got %+v", g.live)
	}
	h.b1.HangUp()
	h.settle()
	h.carrierB.HangUp()
	h.settle()
	h.b1.Dial("04066969102")
	h.settle()
	if len(g.live) != 0 {
		t.Errorf("a number that left still counts for Bob: %+v", g.live)
	}
	h.b1.HangUp()
	var talk time.Duration
	for _, e := range g.ended["bob"] {
		if e.Number == "+494066969101" {
			talk += e.Talk
		}
	}
	if talk < 178*time.Second || talk > 182*time.Second {
		t.Errorf("Bob's number talked for %s, want three minutes", talk)
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}

// A call to which someone adds a help line stays what it was until the help
// line joins: its number stays in the log when nobody answers there, and the
// help line's own is nowhere, also while it rings (#2670, P86).
func TestAnAddedHelpLineMarksTheCallOnlyOnceItJoins(t *testing.T) {
	for _, answers := range []bool{false, true} {
		s := newHelpLineHarness(t, "DE")
		s.carrier.SetNumber("03023125010", fake.Behaviour{AnswerAfter: time.Second})
		s.carrier.SetNumber("116123", fake.Behaviour{AnswerAfter: map[bool]time.Duration{true: 5 * time.Second}[answers]})
		s.a1.Dial("030 23125010")
		s.advance(2 * time.Second)
		if err := s.eng.AddParty(context.Background(), "c1", "alice", "116123"); err != nil {
			t.Fatal(err)
		}
		s.advance(time.Second)
		live := s.liveCalls()[0]
		if live.HelpLine || live.To.Number != "+493023125010" || live.Adding == nil || live.Adding.Party != (Party{}) {
			t.Errorf("while the help line rings: %+v adding %+v", live, live.Adding)
		}
		if answers {
			s.advance(5 * time.Second)
		} else {
			s.advance(2 * time.Minute)
		}
		rec := s.call("c1")
		if rec.HelpLine != answers || (rec.To.Number == "") != answers || (rec.OutsideNumber == "") != answers {
			t.Errorf("answers %v: help line %v, to %q, outside %q", answers, rec.HelpLine, rec.To.Number, rec.OutsideNumber)
		}
		if len(rec.Legs) != 3 || rec.Legs[2].Number != "" || rec.Legs[2].OutsideNumber != "" || (rec.Legs[2].OutsideFor != "") != answers {
			t.Errorf("answers %v: legs %+v", answers, rec.Legs)
		}
		// Whoever is left with the help line goes on talking to it
		if err := s.eng.HangUp(context.Background(), "c1"); err != nil {
			t.Fatal(err)
		}
		s.settle()
		s.noLeak("116123", "116 123")
		s.assertClean()
	}
}

// An added outside number goes on counting for whoever added it after the
// server restarted under the call (#2669).
func TestAnAddedOutsideNumberCountsOnAcrossARestart(t *testing.T) {
	g := &testGuard{}
	h := outsideHarness(t, g)
	h.a1.Dial("030 23125010")
	h.advance(time.Minute)
	if err := h.eng.AddParty(context.Background(), "c1", "alice", "04066969101"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Minute)
	h.carrierA.HangUp()
	h.settle()
	h.stopEngine()
	h.startEngine()
	h.ast.Disconnect()
	h.ast.Reconnect()
	h.settle()
	h.advance(time.Minute)
	if !h.a1.TalksTo(h.carrierB) {
		t.Fatalf("the call did not survive the restart: %v", h.ast.Leftovers())
	}
	h.a2.Dial("030 23125012")
	h.settle()
	if !slices.Equal(numbers(g.live), []string{"+494066969101"}) || g.live[0].Talk < 118*time.Second {
		t.Errorf("after the restart the guard got %+v", g.live)
	}
	h.a2.HangUp()
	h.a1.HangUp()
	h.settle()
	rec := h.call("c1")
	if d := rec.Legs[2].OutsideTime; d < 118*time.Second || d > 121*time.Second || rec.Legs[2].OutsideNumber != "+494066969101" {
		t.Errorf("the added number was in the call for %s: %+v", d, rec.Legs[2])
	}
	h.assertClean()
}

// Alice merges a call that may be the emergency service calling back into
// one whose only outside number was added to it: the longest outside call
// still ends it, as it does where the number is the call's own.
func TestAMergedCallBackLeavesAnAddedNumbersLongestDuration(t *testing.T) {
	g := &testGuard{max: time.Hour}
	h := outsideHarness(t, g)
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
	h.a2.Dial("112")
	h.advance(2 * time.Second)
	h.a2.HangUp()
	h.settle()
	h.a1.Dial("030 23125010")
	h.advance(time.Minute)
	ctx := context.Background()
	if err := h.eng.AddParty(ctx, "c2", "alice", "04066969101"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Minute)
	h.carrierA.HangUp()
	h.settle()
	if rec := h.call("c2"); rec.OutsideFor != "" || !slices.Contains(legsFor(rec), "alice") {
		t.Fatalf("the call's own number still counts: %+v", rec)
	}
	h.a1.Hold()
	h.carrierA.CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
	h.settle()
	if live := h.liveCalls(); len(live) != 2 || !live[1].CallBack {
		t.Fatalf("live calls %+v", live)
	}
	h.a2.Answer()
	h.settle()
	if err := h.eng.Merge(ctx, "c2", "c3", "alice"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Hour)
	if n := len(h.liveCalls()); n != 0 {
		t.Errorf("%d calls after the longest outside call", n)
	}
	h.settle()
	h.assertClean()
}

// A blind transfer splits the minutes (#2709): the first outside number has
// the talk before it, and only the talk after it is the second one's. The
// same holds for a caller from outside and a colleague, whose talk before the
// transfer is no outside number's.
func TestABlindTransferCountsTheSecondNumberFromItsAnswerOn(t *testing.T) {
	about := func(d, want time.Duration) bool { return d > want-3*time.Second && d < want+3*time.Second }
	talk := func(g *testGuard, number string) (sum time.Duration) {
		for _, e := range g.ended["alice"] {
			if e.Number == number {
				sum += e.Talk
			}
		}
		return sum
	}
	for _, c := range []struct {
		name  string
		start func(h *routingHarness)
		first string
	}{
		{"an outside number she called", func(h *routingHarness) { h.a1.Dial("030 23125010") }, "+493023125010"},
		{"a caller from outside", func(h *routingHarness) {
			h.carrierA.CallIn("+493023125001", asterisk.Party{Number: "03023125999"}, nil)
			h.settle()
			h.a1.Answer()
		}, ""},
		{"a colleague", func(h *routingHarness) { h.b1.Dial("201"); h.settle(); h.a1.Answer() }, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := &testGuard{maxCalls: 1}
			h := outsideHarness(t, g)
			c.start(h)
			h.advance(10 * time.Minute)
			if err := h.eng.Transfer(context.Background(), "c1", "alice", "04066969101"); err != nil {
				t.Fatal(err)
			}
			h.advance(2 * time.Minute)
			h.a2.Dial("030 23125012")
			h.settle()
			if rec := h.call("c2"); rec.Outcome != OutcomeLimited {
				t.Errorf("a further outside call at once: %q", rec.Outcome)
			}
			h.a2.HangUp()
			h.carrierB.HangUp()
			h.settle()
			rec := h.call("c1")
			if d := talk(g, "+494066969101"); !about(d, 2*time.Minute) {
				t.Errorf("the second number counts %s, want two minutes", d)
			}
			if c.first != "" {
				if d := talk(g, c.first); !about(d, 12*time.Minute) || rec.OutsideNumber != c.first || rec.OutsideFor != "alice" {
					t.Errorf("the first number counts %s, the call %q for %q", d, rec.OutsideNumber, rec.OutsideFor)
				}
			} else if rec.OutsideFor != "" || len(g.ended["alice"]) != 1 {
				t.Errorf("the talk before the transfer counts: %+v, the call for %q", g.ended, rec.OutsideFor)
			}
			h.assertClean()
		})
	}
}
