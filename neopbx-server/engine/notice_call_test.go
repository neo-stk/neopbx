package engine

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The calls that tell people about an emergency call keep the engine's loop
// free while Asterisk does not answer: the emergency call's own timers run in
// it. They stand in nobody's call list (#2696).
func TestANoticeHoldsNothingUp(t *testing.T) {
	h := newRoutingHarnessWith(t, func(c *Config) { c.CommandTimeout = 2 * time.Second })
	h.ast.Stall("get endpoint", 1)
	h.ast.Stall("originate", 1)
	rang := 0
	start := time.Now()
	if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "bob", Number: "200", Notice: true, Rang: func() { rang++ }}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("the loop waited %s for Asterisk", took)
	}
	for end := time.Now().Add(10 * time.Second); !h.b1.Ringing(); time.Sleep(20 * time.Millisecond) {
		h.advance(time.Second)
		if time.Now().After(end) {
			t.Fatal("the phone never rang")
		}
	}
	h.settle()
	if rang != 1 {
		t.Errorf("told %d times that it rings", rang)
	}
	h.b1.HangUp()
	h.settle()
	if all := h.journal.All(); len(all) != 0 {
		t.Errorf("the call lists show %+v", all)
	}
	h.assertClean()
}

// Whoever is on an emergency call themselves is not rung about another.
func TestANoticeRingsNobodyOnAnEmergencyCall(t *testing.T) {
	h := newRoutingHarness(t)
	h.a1.Dial("112")
	h.advance(2 * time.Second)
	if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", Number: "201", Notice: true}); !errors.Is(err, ErrInEmergencyCall) {
		t.Errorf("a call about an emergency call to somebody on one: %v", err)
	}
	if h.a2.Ringing() {
		t.Error("their other phone rings")
	}
	h.a1.HangUp()
	h.assertClean()
}
