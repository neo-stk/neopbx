package forwarding_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A caller who is up already when an extension rings (a call the API
// made, or one a menu answered) hears the ringing tone inside the call.
// It stops when the person answers, or it plays over the talk (#2491).
func TestTheRingingToneStopsWhenTheExtensionAnswersACallerWhoIsUp(t *testing.T) {
	h := newHarness(t)
	if _, err := h.eng.MakeCall(context.Background(), engine.CallRequest{ExtensionID: "carol", DeviceID: "c1", Number: "201"}); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	h.c1.Answer()
	h.advance(time.Second)
	caller := h.call("c1").Legs[0].Channel
	if !h.a1.Ringing() || !h.ast.Did("ring "+string(caller)) || h.ast.Did("stop-ring "+string(caller)) {
		t.Fatal("Alice does not ring with the ringing tone to the caller")
	}
	h.a1.Answer()
	h.advance(time.Second)
	if !h.ast.Did("stop-ring "+string(caller)) || !h.c1.TalksTo(h.a1) {
		t.Fatalf("the ringing tone was not stopped at the answer (the caller hears %s)", h.c1.Hears())
	}
	h.c1.HangUp()
	h.advance(time.Second)
	h.assertClean()
}

// The same across a restart of the server while the extension rings: the
// new engine stops the tone the old one started when the person answers.
func TestTheRingingToneStopsWhenTheExtensionAnswersAfterARestart(t *testing.T) {
	h := newHarness(t)
	if _, err := h.eng.MakeCall(context.Background(), engine.CallRequest{ExtensionID: "carol", DeviceID: "c1", Number: "201"}); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	h.c1.Answer()
	h.advance(time.Second)
	caller := h.call("c1").Legs[0].Channel
	h.restart()
	h.advance(time.Second)
	if !h.a1.Ringing() || !h.ast.Did("ring "+string(caller)) || h.ast.Did("stop-ring "+string(caller)) {
		t.Fatal("Alice does not ring on after the restart with the ringing tone to the caller")
	}
	h.a1.Answer()
	h.advance(time.Second)
	if !h.ast.Did("stop-ring "+string(caller)) || !h.c1.TalksTo(h.a1) {
		t.Fatalf("the ringing tone was not stopped at the answer (the caller hears %s)", h.c1.Hears())
	}
	h.c1.HangUp()
	h.advance(time.Second)
	h.assertClean()
}
