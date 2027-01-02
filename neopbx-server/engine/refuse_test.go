package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk"
)

// announced makes every prompt a sound named after its key.
var announced = AnnouncementsFunc(func(c *Call, prompt string) []string { return []string{"sound:/prompts/" + prompt} })

func withAnnouncements(t *testing.T, change ...func(*Routing)) *routingHarness {
	t.Helper()
	h := newRoutingHarness(t, change...)
	h.stopEngine()
	h.cfg.Announcements = announced
	h.startEngine()
	return h
}

// A refused call answers early with the prompt that says why, then ends
// with the cause the phone shows (#276).
func TestARefusedCallSaysWhyBeforeItEnds(t *testing.T) {
	cases := []struct {
		name    string
		change  func(*Routing)
		dial    string
		prompt  string
		outcome Outcome
		cause   asterisk.Cause
	}{
		{"no route", func(r *Routing) { r.Outbound = nil }, "03023125999", PromptNoRoute, OutcomeNoRoute, asterisk.CauseNoRoute},
		{"blocked", func(r *Routing) { r.Blocked = []Block{{Pattern: "+493023125999", Direction: "both"}} }, "03023125999",
			PromptBarred, OutcomeBlocked, asterisk.CauseRejected},
		{"unknown", func(r *Routing) {}, "*77", PromptUnknown, OutcomeUnknownNumber, asterisk.CauseUnallocated},
		{"emergency without a trunk", func(r *Routing) {
			for id, t := range r.Trunks {
				t.Enabled = false
				r.Trunks[id] = t
			}
		}, "112", PromptEmergencyNoRoute, OutcomeNoRoute, asterisk.CauseCongestion},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := withAnnouncements(t, tc.change)
			h.a1.Dial(tc.dial)
			h.settle()
			if h.a1.Calls() != 1 {
				t.Fatal("the call ended before the prompt")
			}
			ch := h.call("c1").Legs[0].Channel
			if !h.ast.Did("progress "+string(ch)) || !h.ast.Did("play c1-p1 channel:"+string(ch)+" sound:/prompts/"+tc.prompt) {
				t.Fatalf("no early media with the prompt: %v", h.ast.Actions())
			}
			if st, _ := h.ast.ChannelState(ch); st == asterisk.StateUp {
				t.Fatal("the refused call was answered")
			}
			h.advance(30 * time.Second)
			if h.a1.Calls() != 0 {
				t.Fatal("the call goes on after the prompt")
			}
			rec := h.call("c1")
			if rec.Outcome != tc.outcome || rec.Cause != tc.cause || rec.EndedBy != EndedBySystem {
				t.Fatalf("record: outcome %s, cause %d, ended by %s", rec.Outcome, rec.Cause, rec.EndedBy)
			}
			last := rec.Segments[len(rec.Segments)-1]
			if last.Kind != SegmentRefusal || last.Result != tc.prompt {
				t.Fatalf("segments %+v", rec.Segments)
			}
			h.assertClean()
		})
	}
}

// A caller who hangs up during the prompt keeps the call's outcome; a
// call without announcements ends at once, as before.
func TestARefusalEndsWhenTheCallerHangsUp(t *testing.T) {
	h := withAnnouncements(t, func(r *Routing) { r.Outbound = nil })
	h.a1.Dial("03023125999")
	h.settle()
	h.a1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.Outcome != OutcomeNoRoute {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	h.assertClean()

	plain := newRoutingHarness(t, func(r *Routing) { r.Outbound = nil })
	plain.a1.Dial("03023125999")
	plain.settle()
	if plain.a1.Calls() != 0 || strings.Contains(strings.Join(plain.ast.Actions(), "\n"), "progress") {
		t.Fatalf("without announcements: calls %d, actions %v", plain.a1.Calls(), plain.ast.Actions())
	}
	plain.assertClean()
}
