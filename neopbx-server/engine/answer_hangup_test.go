package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The emergency service answers in the same instant as the caller hangs
// up, before the engine has read the hang-up: the call is recorded as
// answered by the trunk and ended by the caller, never as failed, and
// nothing stays up.
func TestAnEmergencyCallAnsweredAsTheCallerHangsUpIsAnswered(t *testing.T) {
	r := &Routing{
		Plan:      germany(t),
		Trunks:    map[string]Trunk{"1": {ID: "1", Name: "Carrier A", Enabled: true, Outbound: true, MainNumber: "+493023125000"}},
		Outbound:  []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
	h := newHarness(t, func(c *Config) { c.Routing = StaticRouting{R: r} })
	a1 := h.device(h.user("alice", "201", "Alice"), "a1", fake.Behaviour{})
	h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("112")
	h.settle()
	next, ok := h.clk.Next()
	if !ok {
		t.Fatal("no answer due")
	}
	// The answer is due and the caller hangs up before the engine runs
	h.clk.Set(next)
	a1.HangUp()
	h.settle()
	h.advance(2 * time.Second)
	rec := h.call("c1")
	if !rec.Emergency || rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCaller || rec.AnsweredAt.IsZero() ||
		rec.AnsweredBy == nil || rec.AnsweredBy.TrunkID != "1" {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}

// The far end answers and hangs up in the same instant: Asterisk is asked
// which channel is gone, and the call is recorded as answered and ended
// by the callee, not by the caller and not as failed.
func TestACallWhoseFarEndHangsUpAsItAnswersIsEndedByTheCallee(t *testing.T) {
	r := &Routing{
		Plan:      germany(t),
		Trunks:    map[string]Trunk{"1": {ID: "1", Name: "Carrier A", Enabled: true, Outbound: true, MainNumber: "+493023125000"}},
		Outbound:  []OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		Emergency: EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
	h := newHarness(t, func(c *Config) { c.Routing = StaticRouting{R: r} })
	a1 := h.device(h.user("alice", "201", "Alice"), "a1", fake.Behaviour{})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	a1.Dial("112")
	h.settle()
	next, ok := h.clk.Next()
	if !ok {
		t.Fatal("no answer due")
	}
	// The answer is due and the far end hangs up before the engine runs
	h.clk.Set(next)
	carrier.HangUp()
	h.settle()
	h.advance(2 * time.Second)
	rec := h.call("c1")
	if !rec.Emergency || rec.Outcome != OutcomeAnswered || rec.EndedBy != EndedByCallee || rec.AnsweredAt.IsZero() {
		t.Fatalf("record %+v", rec)
	}
	h.assertClean()
}
