package callflows

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

func agentLoginFlow(cfg AgentLoginConfig) Document {
	return newFlow().node("start", TypeStart, StartConfig{}).node("login", TypeAgentLogin, cfg).
		node("ok", TypeDisconnect, DisconnectConfig{Prompts: prompt("ivr.welcome")}).
		node("no", TypeDisconnect, DisconnectConfig{Prompts: prompt("general.goodbye")}).
		edge("start", "next", "login").edge("login", "done", "ok").edge("login", "not_agent", "no").Document
}

// The agent login step logs the calling extension in to a queue or out of
// it, or of all its queues, as the agents' codes do (#544): only an
// extension that is an agent there, only a queue in the flow's reach, and
// a try in the designer changes no login.
func TestAgentLoginLogsTheCallerInAndOut(t *testing.T) {
	type asked struct {
		ext, queue string
		in         bool
	}
	for _, tc := range []struct {
		name    string
		cfg     AgentLoginConfig
		outside bool
		agent   bool
		reach   bool
		dry     bool
		port    string
		want    []asked
	}{
		{name: "in to one queue", cfg: AgentLoginConfig{Action: "login", QueueID: "q1"}, agent: true, port: "done",
			want: []asked{{"alice", "q1", true}}},
		{name: "out of all queues", cfg: AgentLoginConfig{Action: "logout"}, agent: true, port: "done",
			want: []asked{{"alice", "", false}}},
		{name: "no agent there", cfg: AgentLoginConfig{Action: "login", QueueID: "q1"}, port: "not_agent",
			want: []asked{{"alice", "q1", true}}},
		{name: "a call from outside", cfg: AgentLoginConfig{Action: "login", QueueID: "q1"}, outside: true, agent: true, port: "not_agent"},
		{name: "a queue of another company", cfg: AgentLoginConfig{Action: "login", QueueID: "q2"}, agent: true, reach: true, port: "not_agent"},
		{name: "a try in the designer", cfg: AgentLoginConfig{Action: "login", QueueID: "q1"}, agent: true, dry: true, port: "done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, agentLoginFlow(tc.cfg))
			var got []asked
			h.rt.AgentLogin = func(ext, queue string, in bool, flow, call string) bool {
				got = append(got, asked{ext, queue, in})
				return tc.agent
			}
			h.rt.DryCalls = tc.dry
			if tc.reach {
				h.companies()
				h.routing.Departments[engine.Ref{Kind: "queue", ID: "q2"}] = "2"
				h.routing.DepartmentKinds["queue"] = true
			}
			if tc.outside {
				h.callIn()
			} else {
				h.alice.Dial("700")
				h.settle()
			}
			if want := "start.next login." + tc.port; h.ports() != want {
				t.Errorf("ports %s, want %s", h.ports(), want)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("logins %+v, want %+v", got, tc.want)
			}
			h.advance(5 * time.Second)
			h.clean()
		})
	}
}

// The step's action is login or logout, and a queue it names must exist in
// the flow's reach, as for a queue check.
func TestAgentLoginIsCheckedAtTheStep(t *testing.T) {
	_, findings := Check(agentLoginFlow(AgentLoginConfig{Action: "pause", QueueID: "q9"}),
		Env{Queue: func(id string) bool { return id == "q1" }})
	if !hasFinding(findings, FindChoice, "login", "action") || !hasFinding(findings, FindQueue, "login", "queue_id") {
		t.Errorf("findings %v", findings)
	}
	_, findings = Check(agentLoginFlow(AgentLoginConfig{Action: "logout"}), Env{Queue: func(string) bool { return false }})
	if HasErrors(findings) {
		t.Errorf("all queues needs no queue: %v", findings)
	}
}

// The step acts only for the extension whose own phone dialled the flow,
// on a call that came there directly (P147a): Bob dialling it himself logs
// Bob out. Nobody is logged in or out when someone else put the call
// there: Bob transferred in by Alice who called him, the person outside
// Alice called and transfers in, Alice transferred back by Bob whom she
// called, and Alice's ringing call that Bob diverts to the flow.
func TestAgentLoginActsOnlyForWhoDialledTheFlow(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		want []string
		port string
		act  func(t *testing.T, h *harness)
	}{
		{name: "dialled directly", want: []string{"bob"}, port: "done", act: func(t *testing.T, h *harness) {
			h.bob.Dial("700")
		}},
		{name: "a colleague transferred in", port: "not_agent", act: func(t *testing.T, h *harness) {
			h.alice.Dial("202")
			h.settle()
			if !h.bob.Answer() {
				t.Fatal("Bob's phone did not ring")
			}
			h.settle()
			if err := h.eng.Transfer(ctx, "c1", "alice", "700"); err != nil {
				t.Fatalf("transfer: %v", err)
			}
		}},
		{name: "an outside party transferred in", port: "not_agent", act: func(t *testing.T, h *harness) {
			// Alice calls a number of the test plan through the fake
			// provider
			tr := h.routing.Trunks["1"]
			tr.MainNumber, tr.Numbers, tr.CallerIDFormat, tr.DialFormat = "+493023125100", []string{"+493023125100"}, numbering.FormatE164, numbering.FormatE164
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
		}},
		{name: "the one who dialled transferred back", port: "not_agent", act: func(t *testing.T, h *harness) {
			h.bob.Dial("201")
			h.settle()
			if !h.alice.Answer() {
				t.Fatal("Alice's phone did not ring")
			}
			h.settle()
			if err := h.eng.Transfer(ctx, "c1", "alice", "700"); err != nil {
				t.Fatalf("transfer: %v", err)
			}
		}},
		{name: "diverted", port: "not_agent", act: func(t *testing.T, h *harness) {
			h.bob.Dial("201")
			h.settle()
			if err := h.eng.Divert(ctx, "c1", "700", "alice"); err != nil {
				t.Fatalf("divert: %v", err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, agentLoginFlow(AgentLoginConfig{Action: "logout"}))
			var acted []string
			h.rt.AgentLogin = func(ext, queue string, in bool, flow, call string) bool {
				acted = append(acted, ext)
				return true
			}
			tc.act(t, h)
			h.settle()
			if want := "start.next login." + tc.port; h.ports() != want {
				t.Errorf("ports %s, want %s", h.ports(), want)
			}
			if !slices.Equal(acted, tc.want) {
				t.Errorf("the step acted on %v, want %v", acted, tc.want)
			}
			if tc.want == nil && tc.name != "an outside party transferred in" {
				handedOn := false
				for _, ev := range h.traces {
					handedOn = handedOn || (ev.NodeID == "login" && strings.Contains(ev.Detail, "handed on"))
				}
				if !handedOn {
					t.Errorf("the trace does not say the call was handed on: %+v", h.traces)
				}
			}
			h.advance(5 * time.Second)
			h.clean()
		})
	}
}
