package callflows

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// lineCallerCases are the ways a caller reaches a flow: nobody
// transferred; a colleague, or a number of the test plan Alice called
// through the fake provider (whose dial format is national), transferred
// in by Alice; an outside caller, with their number or with it hidden,
// who reached Alice, joined with her call to Bob, and transferred in by
// Bob; and a caller with a hidden number who called the flow.
var lineCallerCases = []string{"nobody transferred", "a colleague transferred in", "an outside party transferred in",
	"a known caller joined in", "a withheld caller joined in", "a withheld caller called"}

// reachFlow brings a caller to the flow at 700 as the case says.
func reachFlow(t *testing.T, h *harness, how string) {
	t.Helper()
	ctx := context.Background()
	joined := func(caller asterisk.Party) {
		did := h.routing.DIDs["+493023125100"]
		did.Destination = engine.Ref{Kind: engine.DestinationExtension, ID: "alice"}
		h.routing.DIDs["+493023125100"] = did
		h.trunk.CallIn("+493023125100", caller, nil)
		h.settle()
		if !h.alice.Answer() {
			t.Fatalf("Alice's phone did not ring: %v", h.ast.Actions())
		}
		h.settle()
		h.alice.Hold()
		h.alice.Dial("202")
		h.settle()
		if !h.bob.Answer() {
			t.Fatal("Bob's phone did not ring")
		}
		h.settle()
		if err := h.eng.JoinCalls(ctx, "c2", "c1", "alice"); err != nil {
			t.Fatalf("join: %v", err)
		}
		h.settle()
		if err := h.eng.Transfer(ctx, "c2", "bob", "700"); err != nil {
			t.Fatalf("transfer: %v", err)
		}
	}
	switch how {
	case "nobody transferred":
		h.alice.Dial("700")
	case "a colleague transferred in":
		h.alice.Dial("202")
		h.settle()
		if !h.bob.Answer() {
			t.Fatal("Bob's phone did not ring")
		}
		h.settle()
		if err := h.eng.Transfer(ctx, "c1", "alice", "700"); err != nil {
			t.Fatalf("transfer: %v", err)
		}
	case "an outside party transferred in":
		tr := h.routing.Trunks["1"]
		tr.MainNumber, tr.Numbers, tr.CallerIDFormat, tr.DialFormat = "+493023125100", []string{"+493023125100"}, numbering.FormatE164, numbering.FormatNational
		h.routing.Trunks["1"] = tr
		h.routing.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}}
		h.alice.Dial("+493023125017")
		h.settle()
		if !h.trunk.Answer() {
			t.Fatalf("the provider did not ring: %v", h.ast.Actions())
		}
		h.settle()
		if err := h.eng.Transfer(ctx, "c1", "alice", "700"); err != nil {
			t.Fatalf("transfer: %v", err)
		}
	case "a known caller joined in":
		joined(asterisk.Party{Number: "+493023125017", Name: "Caller Example"})
	case "a withheld caller joined in":
		joined(asterisk.Party{Number: "anonymous", Name: "Withheld Name Example"})
	case "a withheld caller called":
		h.trunk.CallIn("+493023125100", asterisk.Party{Number: "anonymous", Name: "Withheld Name Example"}, nil)
	default:
		t.Fatalf("no case %q", how)
	}
	h.settle()
}

// caller.number and caller.name are the person on the line now, also after
// a transfer or a join; caller.original is whoever started the call
// (P147). A party from outside is named in E.164, a hidden caller by no
// number and no name, however they reached the flow.
func TestTheCallerIsThePersonOnTheLine(t *testing.T) {
	want := map[string]string{
		"nobody transferred":              "201|Alice|201",
		"a colleague transferred in":      "202|Bob|201",
		"an outside party transferred in": "+493023125017||201",
		"a known caller joined in":        "+493023125017|Caller Example|201",
		"a withheld caller joined in":     "||201",
		"a withheld caller called":        "||",
	}
	for _, how := range lineCallerCases {
		t.Run(how, func(t *testing.T) {
			d := newFlow().node("start", TypeStart, StartConfig{}).
				node("mail", TypeEmail, EmailConfig{To: "office@fernhill.example", Subject: "{{caller.number}}|{{caller.name}}|{{caller.original}}", Body: "Hello"}).
				node("a", TypeDisconnect, DisconnectConfig{}).node("b", TypeDisconnect, DisconnectConfig{}).
				edge("start", "next", "mail").edge("mail", "sent", "a").edge("mail", "failed", "b")
			h := newHarness(t, d.Document)
			reachFlow(t, h, how)
			if len(h.mailer.sent) != 1 || h.mailer.sent[0] != "office@fernhill.example|"+want[how]+"|Hello" {
				t.Fatalf("ports %s, sent %v, want the subject %s", h.ports(), h.mailer.sent, want[how])
			}
			h.advance(5 * time.Second)
			h.clean()
		})
	}
}

// A webhook event names the person on the line as the flow does: in
// E.164 from outside, an extension's number for a colleague, and no
// number and no name for a hidden caller.
func TestAWebhookEventNamesThePersonOnTheLine(t *testing.T) {
	want := map[string][2]string{
		"nobody transferred":              {"201", "Alice"},
		"a colleague transferred in":      {"202", "Bob"},
		"an outside party transferred in": {"+493023125017", ""},
		"a known caller joined in":        {"+493023125017", "Caller Example"},
		"a withheld caller joined in":     {"", ""},
		"a withheld caller called":        {"", ""},
	}
	for _, how := range lineCallerCases {
		t.Run(how, func(t *testing.T) {
			d := newFlow().node("start", TypeStart, StartConfig{}).
				node("hook", TypeWebhook, WebhookConfig{Event: "caller_seen"}).
				node("a", TypeDisconnect, DisconnectConfig{}).
				edge("start", "next", "hook").edge("hook", "next", "a")
			h := newHarness(t, d.Document)
			m := &fakeMessages{}
			h.rt.Messages = m
			reachFlow(t, h, how)
			h.rt.Wait()
			m.mu.Lock()
			events := m.events
			m.mu.Unlock()
			if len(events) != 1 || events[0].CallerNumber != want[how][0] || events[0].CallerName != want[how][1] {
				t.Fatalf("ports %s, events %+v, want %q %q", h.ports(), events, want[how][0], want[how][1])
			}
			h.advance(5 * time.Second)
			h.clean()
		})
	}
}
