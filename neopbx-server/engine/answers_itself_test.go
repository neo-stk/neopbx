package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A phone is asked to answer by itself only for a call its own person
// placed from elsewhere, when it is the one phone that would ring and is
// free, and never for an emergency number (#315).
func TestOnlyAPersonsOwnFreePhoneIsAskedToAnswer(t *testing.T) {
	const header = "PJSIP_HEADER(add,Call-Info)"
	asks := func(c *Config) {
		c.AnswersItself = func(dev Device) map[string]string {
			if dev.ID == "b1" {
				// A phone that is not set up for it
				return nil
			}
			return map[string]string{header: "answer-after=0"}
		}
	}
	for _, tc := range []struct {
		name  string
		req   CallRequest
		asked bool
		setup func(h *routingHarness)
	}{
		{name: "the person's own phone", req: CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "202", AnswersItself: true}, asked: true},
		{name: "an outside number", req: CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "030 23125 123", AnswersItself: true}, asked: true},
		{name: "somebody else asked for the call", req: CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "202", Own: true, Personal: true}},
		{name: "every phone of the person", req: CallRequest{ExtensionID: "alice", Number: "202", AnswersItself: true}},
		{name: "a phone that is not set up for it", req: CallRequest{ExtensionID: "bob", DeviceID: "b1", Number: "201", AnswersItself: true}},
		{name: "112", req: CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "112", AnswersItself: true}},
		{name: "110 after an outside line", req: CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "0110", AnswersItself: true},
			setup: func(h *routingHarness) { h.r.Outbound[0].Prefix, h.r.Outbound[0].StripDigits = "0", 1 }},
		{name: "112 in full", req: CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "+49112", AnswersItself: true}},
		{name: "a help line", req: CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "116016", AnswersItself: true}},
		{name: "a phone in a call", req: CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "202", AnswersItself: true},
			setup: func(h *routingHarness) { h.a1.Dial("202"); h.settle(); h.b1.Answer(); h.settle() }},
		{name: "a person in an emergency call on another phone", req: CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "202", AnswersItself: true},
			setup: func(h *routingHarness) { h.a2.Dial("112"); h.advance(5 * time.Second) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRoutingHarnessWith(t, asks)
			h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Second})
			if tc.setup != nil {
				tc.setup(h)
			}
			id, err := h.eng.MakeCall(context.Background(), tc.req)
			if err != nil {
				t.Fatal(err)
			}
			h.settle()
			got, _ := h.ast.Variable(context.Background(), asterisk.ChannelID(id+"-1"), header)
			if (got != "") != tc.asked {
				t.Errorf("the phone is asked to answer: %q, want it asked: %v", got, tc.asked)
			}
		})
	}
}
