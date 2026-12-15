package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// testGuard allows countries by prefix, limits live calls and answers a
// fixed refusal for numbers it is told.
type testGuard struct {
	allowed  []string
	maxCalls int
	spent    map[string]bool
	max      time.Duration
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

func (g *testGuard) Admit(u Extension, e164 string, live int) string {
	if g.maxCalls > 0 && live >= g.maxCalls {
		return GuardTooManyCalls
	}
	if g.spent[e164] {
		return GuardDailyMinutes
	}
	return ""
}

func (g *testGuard) MaxDuration(Extension) time.Duration { return g.max }

func TestTheCallGuardRefusesCountriesBeforeAnyTrunk(t *testing.T) {
	g := &testGuard{allowed: []string{"+43"}}
	h := newRoutingHarness(t, func(r *Routing) { r.Guard = g })
	h.a1.Dial("0033 1 23125000")
	h.settle()
	h.a1.Dial("0043 1 23125000")
	h.advance(time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeBlocked || rec.Direction != DirectionOutbound {
		t.Fatalf("France: %+v", rec)
	}
	dials := h.carrierA.Dials()
	if len(dials) != 1 || dials[0].Number != "+43123125000" {
		t.Fatalf("carrier A got %+v", dials)
	}
	d, err := Decide(t.Context(), h.dir, h.r, h.alice, Device{ID: "a1"}, "0033123125000", false)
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
