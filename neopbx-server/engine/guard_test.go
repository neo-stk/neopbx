package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// testGuard allows countries by prefix, limits live calls and answers a
// fixed refusal for numbers it is told.
type testGuard struct {
	allowed  []string
	maxCalls int
	spent    map[string]bool
	max      time.Duration
	internal time.Duration
	// live is what the last Admit got.
	live []LiveOutside
	// ended are the calls OutsideEnded got, by who they counted for.
	ended map[string][]LiveOutside
}

func (g *testGuard) OutsideEnded(_, key string, call LiveOutside) {
	if g.ended == nil {
		g.ended = map[string][]LiveOutside{}
	}
	g.ended[key] = append(g.ended[key], call)
}

func (g *testGuard) CountryAllowed(u Extension, e164 string) bool {
	if strings.HasPrefix(e164, "+49") || len(g.allowed) == 0 {
		return true
	}
	for _, p := range g.allowed {
		if strings.HasPrefix(e164, p) {
			return true
		}
	}
	return false
}

func (g *testGuard) Admit(u Extension, e164 string, live []LiveOutside) string {
	g.live = live
	if g.maxCalls > 0 && len(live) >= g.maxCalls {
		return GuardTooManyCalls
	}
	if g.spent[e164] {
		return GuardDailyMinutes
	}
	return ""
}

func (g *testGuard) MaxDuration(Extension) time.Duration { return g.max }

func (g *testGuard) MaxInternalDuration(Extension) time.Duration { return g.internal }

func TestTheCallGuardRefusesCountriesBeforeAnyTrunk(t *testing.T) {
	g := &testGuard{allowed: []string{"+43"}}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.a1.Dial("0033 1 99005000")
	h.settle()
	h.a1.Dial("0043 1 03125000")
	h.advance(time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeBlocked || rec.Direction != DirectionOutbound {
		t.Fatalf("France: %+v", rec)
	}
	dials := h.carrierA.Dials()
	if len(dials) != 1 || dials[0].Number != "+43103125000" {
		t.Fatalf("carrier A got %+v", dials)
	}
	d, err := Decide(t.Context(), h.dir, h.r, h.alice, Device{ID: "a1"}, "0033199005000", false)
	if err != nil || d.Kind != DecideCountry {
		t.Fatalf("the dry run says %v %v", d.Kind, err)
	}
}

func TestTheCallGuardLimitsCallsAtOnceAndDailyMinutes(t *testing.T) {
	g := &testGuard{maxCalls: 1, spent: map[string]bool{"+494066969999": true}}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.carrierA.SetNumber("+494066969100", fake.Behaviour{})
	h.a1.Dial("040 66969100")
	h.advance(time.Second)
	// The second outside call of Alice while the first rings is refused;
	// Bob may still call out.
	h.a2.Dial("040 66969101")
	h.settle()
	h.b1.Dial("040 66969102")
	h.advance(time.Second)
	if rec := h.call("c2"); rec.Outcome != OutcomeLimited || rec.Cause != asterisk.CauseRejected {
		t.Fatalf("second call: %+v", rec)
	}
	if rec := h.call("c3"); rec.TrunkID == "" {
		t.Fatalf("Bob's call: %+v", rec)
	}
	h.b1.HangUp()
	h.a1.HangUp()
	h.advance(time.Second)
	h.b1.Dial("040 66969999")
	h.settle()
	if rec := h.call("c4"); rec.Outcome != OutcomeLimited {
		t.Fatalf("a number of a spent class: %+v", rec)
	}
	h.assertClean()
}

func TestTheCallGuardEndsAnOutsideCallAtItsMaximumDuration(t *testing.T) {
	g := &testGuard{max: 90 * time.Second}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.a1.Dial("040 66969123")
	h.advance(time.Second) // the carrier answers after a second
	h.advance(80 * time.Second)
	if h.a1.Calls() != 1 {
		t.Fatal("the call ended before its maximum duration")
	}
	h.advance(15 * time.Second)
	if h.a1.Calls() != 0 {
		t.Fatal("the call outlived its maximum duration")
	}
	rec := h.call("c1")
	if rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedBySystem {
		t.Fatalf("record %+v", rec)
	}
	last := rec.Segments[len(rec.Segments)-1]
	if last.Result != SegmentMaxDuration {
		t.Errorf("last segment %+v", last)
	}
	h.assertClean()
}

func TestEmergencyCallsPassTheCallGuard(t *testing.T) {
	g := &testGuard{allowed: []string{"+43"}, maxCalls: 1, max: time.Second}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.carrierA.SetNumber("+494066969100", fake.Behaviour{})
	h.a1.Dial("040 66969100")
	h.advance(time.Second)
	h.a2.Dial("112")
	h.advance(5 * time.Second)
	rec := h.call("c2")
	if !rec.Emergency || rec.AnsweredAt.IsZero() || !rec.EndedAt.IsZero() {
		t.Fatalf("emergency call: %+v", rec)
	}
}

// No limit holds back an emergency number of any country a server can be
// in: with the calls at once used up, every outgoing number blocked and
// the phone barred from outside calls, each of them is placed.
func TestEveryCountrysEmergencyNumbersPassTheLimits(t *testing.T) {
	for _, country := range numbering.Countries() {
		plan, err := numbering.Get(country)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range plan.EmergencyPlan.Numbers {
			t.Run(country+" "+n, func(t *testing.T) {
				g := &testGuard{allowed: []string{"+43"}, maxCalls: 1, max: time.Second}
				h := newRoutingHarness(t, func(r *Routing) { r.Guard, r.Plan = g, plan })
				h.carrierA.SetNumber("+494066969100", fake.Behaviour{})
				h.a1.Dial("+494066969100")
				h.advance(time.Second)
				h.r.Blocked = []Block{{Pattern: "*", Direction: "outbound"}}
				alice := h.alice
				alice.OutboundCalls = OutboundInternal
				h.dir.AddExtension(alice)
				h.a2.Dial(n)
				h.advance(5 * time.Second)
				rec := h.call("c2")
				if !rec.Emergency || rec.AnsweredAt.IsZero() || !rec.EndedAt.IsZero() {
					t.Fatalf("emergency call: %+v", rec)
				}
				if d := h.carrierA.Dials(); len(d) != 2 || d[1].Number != n {
					t.Fatalf("the line got %+v, want %s", d, n)
				}
			})
		}
	}
}

// An outside call that became an emergency call does not count against
// the calls at once of whom it went out for: while the emergency service
// is on it, the same person's next outside call goes out.
func TestAnEmergencyCallDoesNotCountAgainstTheCallsAtOnce(t *testing.T) {
	g := &testGuard{maxCalls: 1}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.carrierA.SetNumber("+493023125010", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("030 23125010")
	h.advance(2 * time.Second)
	if rec := h.call("c1"); rec.OutsideFor != "alice" {
		t.Fatalf("the outside call counts for %q", rec.OutsideFor)
	}
	if err := h.eng.Transfer(context.Background(), "c1", "alice", "112"); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	if rec := h.call("c1"); !rec.Emergency {
		t.Fatalf("the call sent to 112 is no emergency call: %+v", rec)
	}
	h.a2.Dial("030 23125011")
	h.advance(2 * time.Second)
	if rec := h.call("c2"); rec.Outcome == OutcomeLimited {
		t.Fatal("the emergency call counted against Alice's calls at once")
	}
	dials := h.carrierA.Dials()
	if len(dials) != 3 || dials[1].Number != "112" || dials[2].Number != "+493023125011" {
		t.Fatalf("dials %+v", dials)
	}
	h.a2.HangUp()
	h.settle()
	h.carrierA.HangUp()
	h.assertClean()
}

// A merge with an emergency call makes the outside call one while the
// emergency service is on it; once the service leaves and Alice and the
// outside party stay, the call counts again against Alice's calls at once
// and its maximum duration runs from that moment, in either order of the
// merge. The talk with the service is the record's EmergencyTime. Outside
// calls go out on trunk 2, the emergency call on trunk 1, so the service
// can leave alone.
func TestAMergedOutsideCallCountsAgainOnceTheServiceLeaves(t *testing.T) {
	for _, tc := range []struct {
		order     string
		emergency time.Duration // c1's talk with the service
	}{
		{"outside call first", time.Second},       // from the merge on
		{"emergency call first", 4 * time.Second}, // from its answer on
	} {
		t.Run(tc.order, func(t *testing.T) {
			g := &testGuard{maxCalls: 1, max: 90 * time.Second}
			h := newRoutingHarness(t, func(r *Routing) {
				r.Guard = g
				r.Outbound = []OutboundRule{{ID: "r1", TrunkIDs: []string{"2"}}}
			})
			h.carrierB.SetNumber("03023125010", fake.Behaviour{AnswerAfter: time.Second})
			first, second := "030 23125010", "112"
			if tc.order == "emergency call first" {
				first, second = second, first
			}
			h.a1.Dial(first)
			h.advance(2 * time.Second)
			h.a1.Hold()
			h.a1.Dial(second)
			h.advance(2 * time.Second)
			if err := h.eng.Merge(context.Background(), "c1", "c2", "alice"); err != nil {
				t.Fatal(err)
			}
			h.advance(time.Second)
			rec := h.call("c1")
			// The call's own number, or the one the merge brought in
			counts := append([]string{rec.OutsideFor}, legsFor(rec)...)
			if !rec.Emergency || !slices.Contains(counts, "alice") {
				t.Fatalf("after the merge: %+v", rec)
			}
			h.carrierA.HangUp()
			h.advance(time.Second)
			rec = h.call("c1")
			if rec.Emergency || !rec.EndedAt.IsZero() || rec.EmergencyTime != tc.emergency {
				t.Fatalf("after the service left: emergency %v, ended %v, emergency time %s", rec.Emergency, rec.EndedAt, rec.EmergencyTime)
			}
			h.a2.Dial("030 23125011")
			h.advance(2 * time.Second)
			if rec := h.call("c3"); rec.Outcome != OutcomeLimited {
				t.Errorf("Alice's next outside call: %q, want limited", rec.Outcome)
			}
			h.a2.HangUp()
			// The service left at 5 s; the call may last until 95 s.
			h.advance(86 * time.Second)
			if rec := h.call("c1"); !rec.EndedAt.IsZero() {
				t.Fatalf("the call ended before its maximum duration from the service leaving: %s after start, %+v", rec.EndedAt.Sub(rec.StartedAt), rec)
			}
			h.advance(2 * time.Second)
			if rec := h.call("c1"); rec.EndedAt.IsZero() || rec.EmergencyTime != tc.emergency {
				t.Fatalf("at its maximum duration: %+v", rec)
			}
			h.settle()
			h.assertClean()
		})
	}
}

// An attended transfer that hands Alice's outside call to Bob keeps it
// one of Alice's outside calls: it counts against her calls at once, and
// its maximum duration runs from the transfer.
func TestATransferredOutsideCallKeepsCountingForWhomItWentOut(t *testing.T) {
	g := &testGuard{maxCalls: 1, max: 90 * time.Second}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.carrierA.SetNumber("+493023125010", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("202")
	h.settle()
	h.b1.Answer()
	h.settle()
	h.a1.Hold()
	h.a1.Dial("030 23125010")
	h.advance(2 * time.Second)
	if err := h.eng.JoinCalls(context.Background(), "c1", "c2", "alice"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	if rec := h.call("c1"); rec.OutsideFor != "alice" || !rec.EndedAt.IsZero() || !h.b1.TalksTo(h.carrierA) {
		t.Fatalf("after the transfer: %+v", rec)
	}
	h.a2.Dial("030 23125011")
	h.advance(2 * time.Second)
	if rec := h.call("c3"); rec.Outcome != OutcomeLimited {
		t.Errorf("Alice's next outside call: %q, want limited", rec.Outcome)
	}
	h.a2.HangUp()
	h.advance(86 * time.Second)
	if rec := h.call("c1"); !rec.EndedAt.IsZero() {
		t.Fatalf("ended early: %+v", rec)
	}
	h.advance(2 * time.Second)
	if rec := h.call("c1"); rec.EndedAt.IsZero() {
		t.Fatal("the transferred call outlived its maximum duration")
	}
	h.settle()
	h.assertClean()
}

// The guard gets the talk so far of the extension's live outside calls, so
// a long call that is still up counts against the minutes of the day
// (#407).
func TestTheCallGuardSeesTheTalkOfLiveCalls(t *testing.T) {
	g := &testGuard{}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.carrierA.SetNumber("+494066969100", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("040 66969100")
	h.advance(10 * time.Minute)
	h.a2.Dial("040 66969101")
	h.settle()
	if len(g.live) != 1 || g.live[0].Number != "+494066969100" || g.live[0].Talk < 9*time.Minute || g.live[0].Talk > 10*time.Minute {
		t.Fatalf("the guard got %+v", g.live)
	}
}

// The guard hears of an answered outside call the moment it ends, so its
// minutes count before the journal is read again (#2582). A call nobody
// answered and an emergency call are not among them.
func TestTheCallGuardHearsOfAnOutsideCallThatEnded(t *testing.T) {
	g := &testGuard{}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.carrierA.SetNumber("+494066969100", fake.Behaviour{AnswerAfter: time.Second})
	h.a1.Dial("040 66969100")
	h.advance(6 * time.Minute)
	if len(g.ended) != 0 {
		t.Fatalf("while the call is up the guard got %+v", g.ended)
	}
	h.a1.HangUp()
	h.settle()
	h.a1.Dial("112")
	h.advance(time.Minute)
	h.a1.HangUp()
	h.settle()
	got := g.ended[h.alice.ID]
	if len(g.ended) != 1 || len(got) != 1 || got[0].Number != "+494066969100" || got[0].StartedAt.IsZero() ||
		got[0].Talk < 5*time.Minute || got[0].Talk > 6*time.Minute {
		t.Fatalf("the guard got %+v", g.ended)
	}
}

// Internal calls and calls that come in from a trunk end at the guard's
// longest internal call; an outside call keeps its own limit, and an
// emergency call has none (#406).
func TestTheCallGuardEndsInternalAndIncomingCallsAtTheirMaximumDuration(t *testing.T) {
	g := &testGuard{max: time.Hour, internal: 2 * time.Minute}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.a1.Dial("202")
	h.settle()
	h.b1.Answer()
	h.advance(110 * time.Second)
	if h.b1.Calls() != 1 {
		t.Fatal("the internal call ended before its maximum duration")
	}
	h.advance(15 * time.Second)
	if h.b1.Calls() != 0 {
		t.Fatal("the internal call outlived its maximum duration")
	}
	if rec := h.call("c1"); rec.EndedBy != EndedBySystem || rec.Segments[len(rec.Segments)-1].Result != SegmentMaxDuration {
		t.Fatalf("internal call %+v", rec)
	}

	h.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123"}, nil)
	h.settle()
	h.b1.Answer()
	h.advance(3 * time.Minute)
	if h.b1.Calls() != 0 || h.call("c2").EndedBy != EndedBySystem {
		t.Fatalf("the incoming call outlived its maximum duration: %+v", h.call("c2"))
	}

	// An outside call has the outside call's limit.
	h.a1.Dial("040 66969123")
	h.advance(5 * time.Minute)
	if h.a1.Calls() != 1 {
		t.Fatal("an outside call ended at the internal limit")
	}
	h.a1.HangUp()
	h.settle()

	// An emergency call has no limit.
	h.a1.Dial("112")
	h.advance(2 * time.Hour)
	if rec := h.call("c4"); !rec.Emergency || !rec.EndedAt.IsZero() || h.a1.Calls() != 1 {
		t.Fatalf("emergency call %+v", rec)
	}
	h.a1.HangUp()
	h.settle()

	// Without a limit of outside calls, an outside call and a call to a
	// help line have none: the internal one is not theirs.
	g.max = 0
	for i, number := range []string{"040 66969123", "08001110111"} {
		h.a1.Dial(number)
		h.advance(5 * time.Minute)
		if rec := h.call(fmt.Sprintf("c%d", 5+i)); h.a1.Calls() != 1 || !rec.EndedAt.IsZero() {
			t.Fatalf("%s ended at the internal limit: %+v", number, rec)
		}
		h.a1.HangUp()
		h.settle()
	}
}
