package callflows

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// takeoverFlow sets a variable, then asks in a menu: 1 goes to bob when
// the variable still holds what was set, else the caller hears goodbye.
func takeoverFlow() Document {
	f := newFlow().variable("who", "string", "").
		node("start", TypeStart, StartConfig{}).
		node("set", TypeSet, SetConfig{Assignments: []Assignment{{Variable: "who", Value: "'vip'"}}}).
		node("menu", TypeMenu, MenuConfig{Prompts: prompt("ivr.option_sales"), Options: []string{"1", "2"}, TimeoutSeconds: 5, MaxInvalid: 2}).
		node("known", TypeCondition, ConditionConfig{Branches: []Branch{{ID: "yes", When: "who == 'vip'"}}}).
		node("bob", TypeTransfer, TransferConfig{Target: "number", Number: "202"}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "set").edge("set", "next", "menu").edge("menu", "1", "known").edge("menu", "2", "bye").
		edge("menu", "timeout", "bye").edge("menu", "invalid", "bye").edge("known", "yes", "bob").edge("known", "else", "bye")
	return f.Document
}

// A caller in a flow's menu stays in it across a restart: the menu asks
// again from its start, the flow's variables hold, and the key sends the
// caller on as before (#2016).
func TestACallerInAFlowStaysInItAcrossARestart(t *testing.T) {
	h := newHarness(t, takeoverFlow())
	h.callIn()
	h.advance(time.Second)
	before := len(h.plays())
	if before == 0 {
		t.Fatal("the menu does not ask")
	}
	h.restart()
	if got := h.plays(); len(got) != before+1 || got[len(got)-1] != got[before-1] {
		t.Fatalf("the menu does not ask again after the restart: %v", got)
	}
	h.advance(time.Second)
	h.trunk.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatalf("bob does not ring after 1: %v", h.ast.Leftovers())
	}
	h.bob.Answer()
	h.settle()
	h.trunk.HangUp()
	h.settle()
	if seg := h.flowSegment(h.record("c1")); seg.Target.ID != "1" {
		t.Errorf("flow segment %+v", seg)
	}
	h.clean()
}

// A call in a step that does something only once (here a request that is
// out) is not handed over: it ends at a restart as before (#2016).
func TestACallInARequestStepEndsAtARestart(t *testing.T) {
	f := newFlow().variable("status", "number", "0").
		node("start", TypeStart, StartConfig{}).
		node("ask", TypeHTTP, HTTPConfig{Method: "GET", URL: "https://crm.example/x", Status: "status"}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "ask").edge("ask", "ok", "bye").edge("ask", "error", "bye")
	h := newHarness(t, f.Document)
	h.requests.mu.Lock()
	h.requests.block = true
	h.requests.mu.Unlock()
	h.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125017"}, nil)
	h.eng.Sync(t.Context())
	if v := h.ast.Globals(engine.SnapshotVar("")); len(v) != 0 {
		t.Fatalf("a call in a request step has a snapshot: %v", v)
	}
	h.restartNow()
	h.advance(5 * time.Second)
	if h.trunk.Calls() != 0 {
		t.Fatalf("a call in a request step went on after the restart: %v", h.ast.Leftovers())
	}
}

// Flows that cannot be read when the new engine connects make the
// takeover wait and try again, so the caller is not hung up (#2016).
func TestACallerInAFlowWaitsForFlowsThatCannotBeRead(t *testing.T) {
	h := newHarness(t, takeoverFlow())
	h.callIn()
	h.advance(time.Second)
	h.down.Store(true)
	h.restart()
	h.advance(6 * time.Second)
	if h.trunk.Calls() != 1 {
		t.Fatalf("the caller was hung up while the flows could not be read: %v", h.ast.Leftovers())
	}
	h.down.Store(false)
	h.advance(3 * time.Second)
	h.trunk.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatalf("bob does not ring after 1: %v", h.ast.Leftovers())
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
}
