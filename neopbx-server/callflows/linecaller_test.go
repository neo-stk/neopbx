package callflows

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// caller.number and caller.name are the person on the line now, also after
// a transfer; caller.original is whoever started the call (P147). Alice
// calls Bob, or a number of the test plan through the fake provider, and
// transfers that party into the flow.
func TestTheCallerIsThePersonOnTheLine(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{name: "nobody transferred", want: "201|Alice|201"},
		{name: "a colleague transferred in", want: "202|Bob|201"},
		{name: "an outside party transferred in", want: "+493023125017||201"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newFlow().node("start", TypeStart, StartConfig{}).
				node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "{{caller.number}}|{{caller.name}}|{{caller.original}}", Body: "Hello"}).
				node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
				edge("start", "next", "mail").edge("mail", "sent", "a").edge("mail", "failed", "b")
			h := newHarness(t, d.Document)
			switch tc.name {
			case "nobody transferred":
				h.alice.Dial("700")
			case "a colleague transferred in":
				h.alice.Dial("202")
				h.settle()
				if !h.bob.Answer() {
					t.Fatal("Bob's phone did not ring")
				}
			default:
				tr := h.routing.Trunks["1"]
				tr.MainNumber, tr.Numbers, tr.CallerIDFormat, tr.DialFormat = "+493023125100", []string{"+493023125100"}, numbering.FormatE164, numbering.FormatE164
				h.routing.Trunks["1"] = tr
				h.routing.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}
				h.alice.Dial("+493023125017")
				h.settle()
				if !h.trunk.Answer() {
					t.Fatalf("the provider did not ring: %v", h.ast.Actions())
				}
			}
			h.settle()
			if tc.name != "nobody transferred" {
				if err := h.eng.Transfer(context.Background(), "c1", "alice", "700"); err != nil {
					t.Fatalf("transfer: %v", err)
				}
				h.settle()
			}
			if len(h.mailer.sent) != 1 || h.mailer.sent[0] != "office@fernhill.example|"+tc.want+"|Hello" {
				t.Fatalf("ports %s, sent %v, want the subject %s", h.ports(), h.mailer.sent, tc.want)
			}
			h.advance(5 * time.Second)
			h.clean()
		})
	}
}
