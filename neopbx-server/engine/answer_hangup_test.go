package engine

import (
	"context"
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

// leavesAsItEnters is an Asterisk where a channel leaves the application as it is put into
// the bridge: it is there for a moment more, and its events come after the refusal.
type leavesAsItEnters struct {
	asterisk.Port
	leaves func(id asterisk.ChannelID) bool
}

func (p leavesAsItEnters) AddToBridge(ctx context.Context, bridge asterisk.BridgeID, id asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	if p.leaves(id) {
		return &asterisk.Error{Op: "add channel to bridge", Kind: asterisk.ErrNotInApplication, Status: 422, Message: "Channel not in Stasis application"}
	}
	return p.Port.AddToBridge(ctx, bridge, id, opts)
}

// One of the two hangs up while they are being connected, and Asterisk says that the channel
// is not in the application instead of that it is gone. The call was answered and that party
// ended it, an emergency call as any other. Nobody who hung up: the call has failed.
func TestACallWhoseOnePartyHangsUpAsTheyAreConnectedIsAnswered(t *testing.T) {
	for _, number := range []string{"112", "03023125099", "202"} {
		for name, by := range map[string]EndedBy{"the caller": EndedByCaller, "the other side": EndedByCallee, "nobody": EndedBySystem} {
			t.Run(number+", "+name+" hangs up", func(t *testing.T) {
				h := newRoutingHarness(t)
				h.b1.SetBehaviour(fake.Behaviour{AnswerAfter: time.Second})
				far := h.carrierA
				if number == "202" {
					far = h.b1
				}
				who := h.a1
				if by == EndedByCallee {
					who = far
				}
				var left asterisk.ChannelID
				h.stopEngine()
				h.cfg.Asterisk = leavesAsItEnters{h.ast, func(id asterisk.ChannelID) bool {
					if left != "" || (id == dialler(h)) != (who == h.a1) {
						return id == left
					}
					if left = id; by != EndedBySystem {
						h.ast.HoldEvents(id)
						who.HangUp()
					}
					return true
				}}
				h.startEngine()
				h.settle()
				h.a1.Dial(number)
				h.advance(1100 * time.Millisecond)
				h.ast.ReleaseEvents(left)
				h.advance(2 * time.Second)
				rec := h.call("c1")
				want := map[bool]Outcome{true: OutcomeFailed, false: OutcomeAnswered}[by == EndedBySystem]
				if left == "" || rec.Outcome != want || rec.EndedBy != by || rec.AnsweredAt.IsZero() != (want == OutcomeFailed) {
					t.Errorf("channel %q left, outcome %s by %s, answered at %s", left, rec.Outcome, rec.EndedBy, rec.AnsweredAt)
				}
				h.advance(time.Minute)
				h.assertClean()
			})
		}
	}
}
