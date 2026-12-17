package callflows

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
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

// outsideFlow runs step (of kind typ, with its ports) and then waits in a
// menu.
func outsideFlow(typ string, cfg any, ports ...string) Document {
	f := newFlow().variable("pin", "string", "").variable("status", "number", "0").variable("body", "string", "").
		variable("customer", "string", "").variable("said", "string", "").
		node("start", TypeStart, StartConfig{}).
		node("step", typ, cfg).
		node("menu", TypeMenu, MenuConfig{Prompts: prompt("ivr.option_sales"), Options: []string{"1", "2"}, TimeoutSeconds: 30, MaxInvalid: 2}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "step").edge("menu", "1", "bye").edge("menu", "2", "bye").edge("menu", "timeout", "bye").
		edge("menu", "invalid", "bye")
	for _, p := range ports {
		f = f.edge("step", p, "menu")
	}
	return f.Document
}

// outsideCases are flows that take something from the caller or from
// outside (an input, a request, a lookup, speech) and then wait in a menu.
func outsideCases() []struct {
	name   string
	doc    Document
	secret string
	before func(h *harness)
	after  func(h *harness)
} {
	return []struct {
		name   string
		doc    Document
		secret string
		before func(h *harness)
		after  func(h *harness)
	}{
		{"input", outsideFlow(TypeInput, InputConfig{Prompts: prompt("flow.enter_digits"), Variable: "pin", MinDigits: 4, MaxDigits: 6,
			StopKey: "#", TimeoutSeconds: 5}, "valid", "invalid", "timeout"), "4711", nil,
			func(h *harness) { h.advance(time.Second); h.trunk.SendDTMF("4711#") }},
		{"request", outsideFlow(TypeHTTP, HTTPConfig{Method: "GET", URL: "https://crm.example/x", TimeoutMS: 200, MaxBytes: 4096,
			Status: "status", BodyVar: "body"}, "ok", "error"), "sk_live_abc",
			func(h *harness) {
				h.requests.mu.Lock()
				h.requests.answers["https://crm.example/x"] = Response{Status: 200, Body: []byte(`{"token":"sk_live_abc"}`)}
				h.requests.mu.Unlock()
			}, nil},
		{"lookup", outsideFlow(TypeLookup, LookupConfig{Provider: "phonebook", Number: "caller.number", NameVariable: "customer"},
			"found", "not_found"), "Fernhill IT", nil, nil},
		{"speech", outsideFlow(TypeSpeechInput, SpeechInputConfig{Variable: "said", TimeoutSeconds: 5}, "recognized", "no_match", "error"),
			"my account number", func(h *harness) { h.rt.Speech = speech{heard: "my account number"} },
			func(h *harness) { h.advance(20 * time.Second) }},
	}
}

// A flow that took something from the caller or from outside goes on
// across a restart with its variables kept in the server's database: no
// snapshot holds such a value, and they are gone once the call ends
// (#2016).
func TestAFlowWithTheCallersOrOutsideDataKeepsItOutOfTheSnapshot(t *testing.T) {
	for _, tc := range outsideCases() {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, tc.doc)
			if tc.before != nil {
				tc.before(h)
			}
			h.callIn()
			if tc.after != nil {
				tc.after(h)
			}
			h.advance(time.Second)
			snapshot := false
			for name, v := range h.ast.Globals("NPBX_ADOPT") {
				if strings.Contains(v, tc.secret) {
					t.Fatalf("%s holds %q: %.200s", name, tc.secret, v)
				}
				if strings.HasPrefix(name, engine.SnapshotVar("")) {
					snapshot = true
					if strings.Contains(v, `"vars"`) {
						t.Fatalf("the snapshot names variables: %.300s", v)
					}
				}
			}
			if !snapshot || h.vars.count() != 1 {
				t.Fatalf("snapshot %v, %d calls with kept variables", snapshot, h.vars.count())
			}
			before := len(h.plays())
			h.restart()
			if got := h.plays(); len(got) != before+1 {
				t.Fatalf("the menu does not ask again after the restart: %v", got)
			}
			h.trunk.HangUp()
			h.settle()
			if n := h.vars.count(); n != 0 {
				t.Errorf("%d calls keep variables after the end", n)
			}
			h.clean()
		})
	}
}

// Without a store for the variables a flow that took something from the
// caller or from outside is not handed over: the snapshot would carry it
// (#2016).
func TestWithoutAVariableStoreAFlowWithOutsideDataIsNotHandedOver(t *testing.T) {
	for _, tc := range outsideCases() {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, tc.doc)
			h.rt.Vars = nil
			if tc.before != nil {
				tc.before(h)
			}
			h.callIn()
			if tc.after != nil {
				tc.after(h)
			}
			h.advance(time.Second)
			for name, v := range h.ast.Globals("NPBX_ADOPT") {
				if strings.Contains(v, tc.secret) {
					t.Fatalf("%s holds %q: %.200s", name, tc.secret, v)
				}
				if strings.HasPrefix(name, engine.SnapshotVar("")) {
					t.Fatalf("the call has a snapshot after the %s step: %.200s", tc.name, v)
				}
			}
			h.restart()
			h.advance(5 * time.Second)
			if h.trunk.Calls() != 0 {
				t.Fatalf("the call went on after the restart: %v", h.ast.Leftovers())
			}
		})
	}
}

// What the caller entered is still there after a restart: the input's
// digits decide a later condition (#2016).
func TestAnInputHoldsAcrossARestart(t *testing.T) {
	f := newFlow().variable("pin", "string", "").
		node("start", TypeStart, StartConfig{}).
		node("in", TypeInput, InputConfig{Prompts: prompt("flow.enter_digits"), Variable: "pin", MinDigits: 4, MaxDigits: 6,
			StopKey: "#", TimeoutSeconds: 5}).
		node("menu", TypeMenu, MenuConfig{Prompts: prompt("ivr.option_sales"), Options: []string{"1", "2"}, TimeoutSeconds: 30, MaxInvalid: 2}).
		node("known", TypeCondition, ConditionConfig{Branches: []Branch{{ID: "yes", When: "pin == '4711'"}}}).
		node("bob", TypeTransfer, TransferConfig{Target: "number", Number: "202"}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "in").edge("in", "valid", "menu").edge("in", "invalid", "bye").edge("in", "timeout", "bye").
		edge("menu", "1", "known").edge("menu", "2", "bye").edge("menu", "timeout", "bye").edge("menu", "invalid", "bye").
		edge("known", "yes", "bob").edge("known", "else", "bye")
	h := newHarness(t, f.Document)
	h.callIn()
	h.advance(time.Second)
	h.trunk.SendDTMF("4711#")
	h.advance(time.Second)
	h.restart()
	h.advance(time.Second)
	h.trunk.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatalf("the pin was lost across the restart: %s", h.ports())
	}
	h.trunk.HangUp()
	h.settle()
	if n := h.vars.count(); n != 0 {
		t.Errorf("%d calls keep variables after the call left the flow", n)
	}
	h.clean()
}

// A flow deleted while the server was away tells the caller at once that
// it is not available, and the call ends (#2016).
func TestADeletedFlowTellsTheCallerAtOnceAfterARestart(t *testing.T) {
	h := newHarness(t, takeoverFlow())
	h.callIn()
	h.advance(time.Second)
	delete(h.flows, 1)
	before := len(h.plays())
	h.restart()
	h.advance(3 * time.Second)
	if got := h.plays(); len(got) == before || got[len(got)-1] != "1400" {
		t.Fatalf("the caller was not told: %v", got)
	}
	h.advance(5 * time.Second)
	if h.trunk.Calls() != 0 {
		t.Fatalf("the call goes on: %v", h.ast.Leftovers())
	}
	h.clean()
}

// A step an edit removed while the server was away sends the caller to
// the flow's fallback (#2016).
func TestAStepRemovedByAnEditSendsTheCallerToTheFallback(t *testing.T) {
	h := newHarness(t, takeoverFlow())
	h.callIn()
	h.advance(time.Second)
	edited := newFlow().node("start", TypeStart, StartConfig{}).node("bob", TypeTransfer, TransferConfig{Target: "number", Number: "202"}).
		edge("start", "next", "bob")
	edited.Document.Fallback = &calling.Destination{Kind: calling.KindExtension, ID: "bob"}
	prog, fs := Check(edited.Document, Env{})
	if HasErrors(fs) {
		t.Fatalf("%s", show(fs))
	}
	h.flows[1].Program = prog
	h.restart()
	h.advance(2 * time.Second)
	if !h.bob.Ringing() {
		t.Fatalf("the caller did not go to the fallback: %v %v", h.plays(), h.ast.Leftovers())
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
}

// A variable an edit gave another type takes the flow's default after a
// restart (#2016).
func TestAVariableWithAnotherTypeAfterAnEditTakesItsDefault(t *testing.T) {
	h := newHarness(t, takeoverFlow())
	h.callIn()
	h.advance(time.Second)
	// who is a number now, 7 by default; 1 goes to bob when it is 7
	edited := newFlow().variable("who", "number", "7").
		node("start", TypeStart, StartConfig{}).
		node("menu", TypeMenu, MenuConfig{Prompts: prompt("ivr.option_sales"), Options: []string{"1", "2"}, TimeoutSeconds: 5, MaxInvalid: 2}).
		node("known", TypeCondition, ConditionConfig{Branches: []Branch{{ID: "yes", When: "who == 7"}}}).
		node("bob", TypeTransfer, TransferConfig{Target: "number", Number: "202"}).
		node("bye", TypeDisconnect, bye()).
		edge("start", "next", "menu").edge("menu", "1", "known").edge("menu", "2", "bye").
		edge("menu", "timeout", "bye").edge("menu", "invalid", "bye").edge("known", "yes", "bob").edge("known", "else", "bye")
	prog, fs := Check(edited.Document, Env{})
	if HasErrors(fs) {
		t.Fatalf("%s", show(fs))
	}
	h.flows[1].Program = prog
	h.restart()
	h.advance(time.Second)
	h.trunk.SendDTMF("1")
	h.settle()
	if !h.bob.Ringing() {
		t.Fatalf("the edited variable kept the old value: %s", h.ports())
	}
	h.trunk.HangUp()
	h.settle()
	h.clean()
}

// A test call of a draft is not handed over: it must not come back in the
// published version (#2016).
func TestATestCallOfADraftIsNotHandedOver(t *testing.T) {
	h := newHarness(t, takeoverFlow())
	h.callIn()
	h.advance(time.Second)
	if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
		c.SetValue(valueDraft, "1")
		c.SnapshotChanged()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	for name := range h.ast.Globals(engine.SnapshotVar("")) {
		t.Fatalf("a draft's test call has a snapshot: %s", name)
	}
}
