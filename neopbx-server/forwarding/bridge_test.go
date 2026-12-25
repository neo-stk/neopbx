package forwarding_test

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A call that came in over a bridge and is forwarded to an outside number
// leaves over this server's line, also when the rule names another bridge
// first (#2641).
func TestAForwardOfACallOverABridgeTakesNoOtherBridge(t *testing.T) {
	h := newHarness(t, func(r *engine.Routing) {
		for id, prefix := range map[string]string{"b7": "8", "b8": "7"} {
			r.Trunks[id] = engine.Trunk{ID: id, Name: id, Enabled: true, Inbound: true, Outbound: true,
				Bridge: &engine.BridgeLink{Prefix: prefix, Exposed: "200-209", LocalID: "here"}}
		}
		r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"b8", "1"}}}
	})
	from := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{})
	second := h.ast.AddPhone("trk-b8", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	forwardOutside(h, outsideNum)
	from.CallIn("201", asterisk.Party{Number: "301"}, nil)
	h.settle()
	if a, b := len(second.Dials()), len(h.carrier.Dials()); a != 0 || b != 1 {
		t.Errorf("the other bridge was dialled %d times and our line %d times, want 0 and 1", a, b)
	}
	from.HangUp()
	h.settle()
	// A call from here may leave over it
	h.c1.Dial("201")
	h.settle()
	if n := len(second.Dials()); n != 1 {
		t.Errorf("a call from here reached the bridge %d times, want 1", n)
	}
}
