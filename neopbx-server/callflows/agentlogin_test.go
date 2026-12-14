package callflows

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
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
			h.rt.AgentLogin = func(ext, queue string, in bool) bool {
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
