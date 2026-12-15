package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// What the dial plan reads as an emergency number is placed as one before
// any rule can refuse or rewrite it (P152), after every outside-line
// prefix an outbound rule takes off: 0, 9, 8, a two-digit 99, and with
// no such rule only the plan's own forms. The emergency trunk gets the
// bare number, the record is an emergency call, also for an extension
// that may call internal numbers only. Fake Asterisk and the fake trunk,
// with the plan's emergency number 112.
func TestAnEmergencyNumberAfterAnOutsideLinePrefixIsAnEmergencyCall(t *testing.T) {
	for _, tc := range []struct {
		prefix   string
		dialled  []string
		ordinary []string
	}{
		{prefix: "0", dialled: []string{"0112", "00112"}},
		{prefix: "9", dialled: []string{"9112", "90112", "9+49112"}},
		{prefix: "8", dialled: []string{"8112", "80049112"}},
		{prefix: "99", dialled: []string{"99112", "990112"}},
		{prefix: "", dialled: []string{"112", "0112"}, ordinary: []string{"9112", "8112"}},
	} {
		t.Run("prefix "+tc.prefix, func(t *testing.T) {
			for _, dialled := range tc.dialled {
				s := newHelpLineHarness(t, "DE", func(r *Routing) {
					r.AreaCode = "30"
					if tc.prefix != "" {
						r.Outbound = []OutboundRule{{ID: "rx", Prefix: tc.prefix, StripDigits: len(tc.prefix), TrunkIDs: []string{"1"}}}
					}
				})
				u := s.alice
				u.OutboundCalls = OutboundInternal
				s.dir.AddExtension(u)
				s.carrier.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
				s.a1.Dial(dialled)
				s.advance(2 * time.Second)
				dials := s.carrier.Dials()
				s.a1.HangUp()
				s.settle()
				rec := s.call("c1")
				if len(dials) != 1 || dials[0].Number != "112" || !rec.Emergency || rec.Direction != DirectionEmergency {
					t.Errorf("dialled %s: trunk %+v, emergency %v, direction %s", dialled, dials, rec.Emergency, rec.Direction)
				}
			}
			for _, dialled := range tc.ordinary {
				s := newHelpLineHarness(t, "DE", func(r *Routing) { r.AreaCode = "30" })
				s.a1.Dial(dialled)
				s.advance(2 * time.Second)
				s.a1.HangUp()
				s.settle()
				if rec := s.call("c1"); rec.Emergency {
					t.Errorf("dialled %s without an outside-line rule: an emergency call", dialled)
				}
			}
		})
	}
}
