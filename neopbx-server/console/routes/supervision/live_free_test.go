package supervision

import (
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/live"
	"github.com/neo-stk/neopbx/neopbx-server/presence"
	"github.com/neo-stk/neopbx/neopbx-server/queues"
)

// isAgentFree is the one test the ribbon, the queue cards and the agents
// list of the live board count with: signed in, not on a break, offered
// calls by the queue engine and, where presence shows the agent, idle and
// available. Without the engine only presence can say so.
func TestIsAgentFreeIsTheBoardsOneRule(t *testing.T) {
	state := func(s queues.AgentState) *string { v := string(s); return &v }
	idle := presence.Entry{ExtensionID: 5, Line: live.PresenceIdle, Status: "available"}
	busy := presence.Entry{ExtensionID: 5, Line: live.PresenceOnCall, Status: "available"}
	away := presence.Entry{ExtensionID: 5, Line: live.PresenceIdle, Status: "away"}
	hidden := presence.Entry{}
	for _, c := range []struct {
		name   string
		agent  monitorAgent
		pe     presence.Entry
		isLive bool
		want   bool
	}{
		{"offered calls and idle", monitorAgent{LoggedIn: true, State: state(queues.AgentAvailable)}, idle, true, true},
		{"offered calls, presence hidden from the viewer", monitorAgent{LoggedIn: true, State: state(queues.AgentAvailable)}, hidden, true, true},
		{"signed out", monitorAgent{LoggedIn: false, State: state(queues.AgentAvailable)}, idle, true, false},
		{"on a break", monitorAgent{LoggedIn: true, OnBreak: true, State: state(queues.AgentAvailable)}, idle, true, false},
		{"wrapping up", monitorAgent{LoggedIn: true, State: state(queues.AgentWrapUp)}, idle, true, false},
		{"ringing", monitorAgent{LoggedIn: true, State: state(queues.AgentRinging)}, idle, true, false},
		{"the engine offers no calls", monitorAgent{LoggedIn: true, State: state(queues.AgentLoggedOut)}, idle, true, false},
		{"on another call", monitorAgent{LoggedIn: true, State: state(queues.AgentAvailable)}, busy, true, false},
		{"status away", monitorAgent{LoggedIn: true, State: state(queues.AgentAvailable)}, away, true, false},
		{"no engine, idle", monitorAgent{LoggedIn: true}, idle, false, true},
		{"no engine, signed out", monitorAgent{LoggedIn: false}, idle, false, false},
		{"no engine, on a break", monitorAgent{LoggedIn: true, OnBreak: true}, idle, false, false},
		{"no engine, presence hidden", monitorAgent{LoggedIn: true}, hidden, false, false},
	} {
		if got := isAgentFree(c.agent, c.pe, c.isLive); got != c.want {
			t.Errorf("%s: free %v, want %v", c.name, got, c.want)
		}
	}
}
