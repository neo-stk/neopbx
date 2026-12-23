package callflows

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// steps lists the step segments of a record as "type:id=result".
func steps(rec engine.CallRecord) []string {
	var out []string
	for _, s := range rec.Segments {
		if s.Kind == SegmentNode {
			out = append(out, s.Detail+"="+s.Result)
		}
	}
	return out
}

// #549: the journal has a segment per step with its type, id, times and the
// output taken: the key of a menu's choice, and of an input only whether
// the entry was valid. What the caller typed is in no segment of the call.
func TestEachStepOfAFlowIsASegment(t *testing.T) {
	d := newFlow().variable("pin", "string", "").node("start", TypeStart, StartConfig{}).
		node("main", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1", "2"}, TimeoutSeconds: 5, Repeats: 1, MaxInvalid: 2}).
		node("pin", TypeInput, InputConfig{Prompts: prompt("flow.enter_digits"), Variable: "pin", MinDigits: 4, MaxDigits: 4, StopKey: "#",
			TimeoutSeconds: 5, DigitTimeoutSeconds: 3}).
		node("sales", TypeTransfer, TransferConfig{Target: "destination", Destination: toBob()}).node("bye", TypeDisconnect, bye()).
		edge("start", "next", "main").edge("main", "1", "pin").edge("main", "2", "bye").edge("main", "timeout", "bye").
		edge("main", "invalid", "bye").edge("pin", "valid", "sales").edge("pin", "invalid", "bye").edge("pin", "timeout", "bye").Document
	h := newHarness(t, d)
	h.callIn()
	h.advance(6 * time.Second)
	h.trunk.SendDTMF("1")
	h.advance(3 * time.Second)
	h.trunk.SendDTMF("7391")
	h.settle()
	h.bob.Answer()
	h.advance(4 * time.Second)
	h.trunk.HangUp()
	h.settle()
	rec := h.record("c1")
	if got := steps(rec); !slices.Equal(got, []string{"start:start=next", "menu:main=1", "input:pin=valid", "transfer:sales=transfer"}) {
		t.Fatalf("steps %q", got)
	}
	for _, s := range rec.Segments {
		if strings.Contains(s.Detail+s.Result, "7391") {
			t.Errorf("a segment holds the digits: %+v", s)
		}
		if s.EndedAt.IsZero() {
			t.Errorf("an open segment: %+v", s)
		}
		if s.Kind == SegmentNode && s.Target != (engine.Ref{Kind: Kind, ID: "1"}) {
			t.Errorf("the step's flow is %+v", s.Target)
		}
		if s.Detail == "menu:main" && s.EndedAt.Sub(s.StartedAt) != 6*time.Second {
			t.Errorf("the menu held the caller %s", s.EndedAt.Sub(s.StartedAt))
		}
	}
	if seg := h.flowSegment(rec); seg.Detail != "start,main,pin,sales" || seg.Result != ResultTransfer {
		t.Errorf("the flow's segment %+v", seg)
	}
	h.clean()
}

// A caller who hangs up leaves the step they were at "left"; the steps that
// run on after a message are closed too.
func TestTheStepACallerLeavesSaysSo(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("main", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1"}, TimeoutSeconds: 5, Repeats: 1, MaxInvalid: 2}).
		node("bye", TypeDisconnect, bye()).edge("start", "next", "main").edge("main", "1", "bye").edge("main", "timeout", "bye").
		edge("main", "invalid", "bye").Document
	h := newHarness(t, d)
	h.callIn()
	h.advance(3 * time.Second)
	h.trunk.HangUp()
	h.settle()
	if got := steps(h.record("c1")); !slices.Equal(got, []string{"start:start=next", "menu:main=left"}) {
		t.Errorf("steps %q", got)
	}
	h.clean()
}

// A step a restart interrupts goes on in the same segment.
func TestAStepGoesOnInItsSegmentAfterARestart(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("main", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"1"}, TimeoutSeconds: 5, Repeats: 1, MaxInvalid: 2}).
		node("bye", TypeDisconnect, bye()).edge("start", "next", "main").edge("main", "1", "bye").edge("main", "timeout", "bye").
		edge("main", "invalid", "bye").Document
	h := newHarness(t, d)
	h.callIn()
	h.advance(3 * time.Second)
	h.restart()
	h.advance(3 * time.Second)
	h.trunk.SendDTMF("1")
	h.advance(5 * time.Second)
	if got := steps(h.record("c1")); !slices.Equal(got, []string{"start:start=next", "menu:main=1", "disconnect:bye=disconnect"}) {
		t.Errorf("steps %q", got)
	}
	h.clean()
}

// A flow that goes in circles keeps its first steps in the journal, not
// thousands, and says that others followed.
func TestAFlowInCirclesKeepsABoundedNumberOfSteps(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).node("hello", TypePlay, PlayConfig{Prompts: prompt("ivr.welcome")}).
		node("round", TypeLoop, LoopConfig{Count: 100}).node("bye", TypeDisconnect, bye()).
		edge("start", "next", "round").edge("round", "repeat", "hello").edge("hello", "next", "round").edge("round", "done", "bye").Document
	d.Limits.MaxSteps = MaxLimits.MaxSteps
	d.Limits.MaxSeconds = MaxLimits.MaxSeconds
	h := newHarness(t, d)
	h.callIn()
	h.advance(5 * time.Minute)
	got := steps(h.record("c1"))
	if len(got) != maxNodeSegments+1 || got[len(got)-1] != "="+ResultStepsCut || strings.HasSuffix(got[len(got)-2], "="+ResultStepsCut) {
		t.Errorf("%d steps in the journal, the last %q", len(got), got[max(0, len(got)-2):])
	}
	h.clean()
}

// A menu can keep the key a caller pressed out of the call's record (#2829),
// which the webhook and the exports are made from. A timeout still shows.
func TestAMenuKeepsItsKeyOutOfTheRecord(t *testing.T) {
	d := newFlow().node("start", TypeStart, StartConfig{}).
		node("code", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"7", "8"}, TimeoutSeconds: 5, MaxInvalid: 2, HideKey: true}).
		node("again", TypeMenu, MenuConfig{Prompts: prompt("ivr.welcome"), Options: []string{"7"}, TimeoutSeconds: 5, MaxInvalid: 2, HideKey: true}).
		node("bye", TypeDisconnect, bye()).edge("start", "next", "code").edge("code", "7", "again").edge("code", "8", "again").
		edge("code", "timeout", "bye").edge("code", "invalid", "bye").
		edge("again", "7", "bye").edge("again", "timeout", "bye").edge("again", "invalid", "bye").Document
	h := newHarness(t, d)
	h.callIn()
	h.advance(3 * time.Second)
	h.trunk.SendDTMF("7")
	h.advance(20 * time.Second)
	if got := steps(h.record("c1")); !slices.Equal(got, []string{"start:start=next", "menu:code=" + ResultKeyHidden, "menu:again=timeout",
		"disconnect:bye=disconnect"}) {
		t.Errorf("steps %q", got)
	}
	h.clean()
}
