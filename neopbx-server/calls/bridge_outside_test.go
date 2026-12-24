//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Berlin has no line of its own: its outbound rule names the bridge, and
// Hamburg, which allows it, places the call over its line (#443). The
// outside phone sees the number Hamburg's own rule sets (#346), and both
// sides hear each other. A help line stays in Berlin.
func TestAnOutsideCallLeavesOverTheOtherServersLine(t *testing.T) {
	t.Parallel()
	hamburg, berlin := startBridgedAs(t, func(b *bridges.Bridge) { b.OutsideCalls = true },
		func(s *calls.Setup) {
			s.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}}
			own := s.Routing
			s.Routing = func(p *calls.PBX) *engine.Routing {
				r := calls.SimRouting(p, nil)
				r.AreaCode = "30"
				for id, t := range own(p).Trunks {
					r.Trunks[id] = t
				}
				line := r.Trunks[calls.TrunkAddress]
				line.Numbers = []string{carriersim.AddressDID(1), carriersim.AddressDID(2)}
				r.Trunks[calls.TrunkAddress] = line
				r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{calls.TrunkAddress}, Shown: engine.ShownNumber,
					CallerID: carriersim.AddressDID(2)}}
				return r
			}
		},
		func(s *calls.Setup) {
			own := s.Routing
			s.Routing = func(p *calls.PBX) *engine.Routing {
				r := own(p)
				r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"b1"}}}
				return r
			}
		})
	ctx := berlin.Context()
	outside, err := hamburg.Carrier.RegisterPhone(ctx, hamburg.Farm, "outside")
	must(t, err)
	number := hamburg.Carrier.Phones()[0].Number
	out, err := berlin.Phone("b1").Dial(ctx, carriersim.National(number))
	must(t, err)
	in, err := outside.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, outside.Tone()))
	must(t, in.HearsOnly(ctx, berlin.Phone("b1").Tone()))
	sim, err := hamburg.Carrier.WaitRecord(hamburg.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if sim.CallerNumber != carriersim.AddressDID(2) {
		t.Errorf("the outside phone's network saw %s, want %s", sim.CallerNumber, carriersim.AddressDID(2))
	}
	must(t, out.Hangup(ctx))
	recB, err := berlin.WaitEnded(ctx, "c1")
	must(t, err)
	recH, err := hamburg.WaitEnded(ctx, "c1")
	must(t, err)
	if recB.Direction != engine.DirectionOutbound || recB.TrunkID != "b1" || recB.OutboundRuleID != "r1" || recB.To.Number != number {
		t.Errorf("Berlin's record %+v", recB)
	}
	if recH.From.Number != "8301" || recH.To.Number != number || recH.OutsideFor != "bridge:b1" || recH.Outcome != engine.OutcomeAnswered {
		t.Errorf("Hamburg's record %+v", recH)
	}

	help, err := berlin.Phone("b1").Dial(ctx, "116117")
	must(t, err)
	if _, err := help.WaitFailed(ctx); err != nil {
		t.Errorf("the help line: %v", err)
	}
	recB, err = berlin.WaitEnded(ctx, "c2")
	must(t, err)
	if !recB.HelpLine || recB.Outcome != engine.OutcomeNoRoute {
		t.Errorf("Berlin's record of the help line %+v", recB)
	}
	quick, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if r, err := hamburg.WaitRecord(quick, "c2", func(engine.CallRecord) bool { return true }); err == nil {
		t.Errorf("the help line reached Hamburg: %+v", r)
	}
	hamburg.AssertIdle(ctx)
	berlin.AssertIdle(ctx)
}
