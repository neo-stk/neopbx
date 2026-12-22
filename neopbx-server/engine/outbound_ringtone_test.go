package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A caller who is up already when the engine dials an outside number (a
// call the API made) hears the ringing tone inside the call. It stops when
// the other side answers, or it can play over the talk (#2491).
func TestTheRingingToneStopsWhenAnOutsideNumberAnswersACallerWhoIsUp(t *testing.T) {
	h := newRoutingHarness(t)
	h.carrierA.SetNumber("+494066969123", fake.Behaviour{AnswerAfter: 5 * time.Second})
	if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "04066969123"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.a1.Answer()
	h.advance(2 * time.Second)
	if !h.ast.Did("ring ") || h.ast.Did("stop-ring ") || h.carrierA.Calls() != 1 {
		t.Fatalf("the line does not ring with the ringing tone to the caller: %v", h.ast.Actions())
	}
	h.advance(5 * time.Second)
	if !h.ast.Did("stop-ring ") || !h.a1.TalksTo(h.carrierA) {
		t.Fatalf("the ringing tone was not stopped at the answer: %v", h.ast.Actions())
	}
	h.a1.HangUp()
	h.settle()
	h.assertClean()
}
