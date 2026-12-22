package engine

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// The server stopped after it had made the call's bridge, before the
// caller or either side had entered: the call goes on after the restart, to a colleague,
// from outside and from a caller who hears the ringing tone inside the call
// (#2652).
func TestACallHalfInItsBridgeAtARestartIsConnected(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name          string
		answered      asterisk.ChannelID // bob's channel
		start         func(h *routingHarness)
		caller, other func(h *routingHarness) *fake.Phone
	}{
		{"to a colleague", "c1-1", func(h *routingHarness) { h.a1.Dial("202") },
			func(h *routingHarness) *fake.Phone { return h.a1 }, func(h *routingHarness) *fake.Phone { return h.b1 }},
		{"placed by the API", "c1-2", func(h *routingHarness) {
			if _, err := h.eng.MakeCall(ctx, CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "202"}); err != nil {
				t.Fatal(err)
			}
			h.settle()
			h.a1.Answer()
		}, func(h *routingHarness) *fake.Phone { return h.a1 }, func(h *routingHarness) *fake.Phone { return h.b1 }},
		{"from outside", "c1-1", func(h *routingHarness) { h.carrierA.CallIn("03023125002", asterisk.Party{Number: "03023125999"}, nil) },
			func(h *routingHarness) *fake.Phone { return h.carrierA }, func(h *routingHarness) *fake.Phone { return h.b1 }},
	} {
		for _, entered := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, answered side in the bridge %v", c.name, entered), func(t *testing.T) {
				h := newRoutingHarness(t)
				c.start(h)
				h.settle()
				h.advance(time.Second)
				ringing := snapshots(h)
				if !h.b1.Ringing() || len(ringing) == 0 {
					t.Fatalf("bob does not ring: %v", h.ast.Leftovers())
				}
				h.b1.Answer()
				h.settle()
				h.restart(func() {
					putSnapshots(h, ringing)
					br, err := h.ast.Bridge(ctx, "c1")
					if err != nil || len(br.Channels) != 2 || !slices.Contains(br.Channels, c.answered) {
						t.Fatalf("bridge %+v %v", br, err)
					}
					for _, id := range br.Channels {
						if id == c.answered && entered {
							continue
						}
						if err := h.ast.RemoveFromBridge(ctx, "c1", id); err != nil {
							t.Fatal(err)
						}
					}
				})
				h.advance(time.Minute)
				if !c.caller(h).TalksTo(c.other(h)) {
					t.Fatalf("the two do not talk after the restart: %v", h.ast.Leftovers())
				}
				if live := h.liveCalls(); len(live) != 1 || live[0].State != CallTalking {
					t.Errorf("live calls %+v", live)
				}
				c.caller(h).HangUp()
				h.settle()
				h.assertClean()
			})
		}
	}
}
