package engine

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// A caller number the engine cannot read is shown as anonymous on the
// phones and in the call's record, so nobody sees a number a block could
// not see (#1944). A number it can read shows as before.
func TestAnUnreadableCallerNumberShowsAsAnonymous(t *testing.T) {
	for _, tc := range []struct{ sent, shown, received string }{
		{"x+493023125150", "anonymous", "anonymous"},
		{"+49302312_5150", "anonymous", "anonymous"},
		{"03023125150", "03023125150", "03023125150"},
	} {
		t.Run(tc.sent, func(t *testing.T) {
			h := newRoutingHarness(t)
			h.carrierA.CallIn("03023125001", asterisk.Party{Number: tc.sent}, nil)
			h.settle()
			if !h.a1.Ringing() {
				t.Fatal("alice does not ring")
			}
			if got := h.a1.ShownCaller().Number; got != tc.shown {
				t.Errorf("a1 shows %q, want %q", got, tc.shown)
			}
			h.carrierA.HangUp()
			h.settle()
			rec := h.call("c1")
			if rec.CallerIDReceived != tc.received || (tc.shown == "anonymous") != rec.Anonymous {
				t.Errorf("record received %q anonymous %v, want %q", rec.CallerIDReceived, rec.Anonymous, tc.received)
			}
			if tc.shown == "anonymous" && rec.From.Number != "" {
				t.Errorf("record from %q, want no number", rec.From.Number)
			}
			h.assertClean()
		})
	}
}

// Over a bridge too: an internal number of the other server and an
// outside number it passes on show as before, a string that is neither
// shows as anonymous.
func TestAnUnreadableBridgeCallerShowsAsAnonymous(t *testing.T) {
	for _, tc := range []struct{ sent, shown string }{
		{"+49302312_5150", "anonymous"},
		{"x301", "anonymous"},
		{"301", "8301"},
		{"+493023125150", "03023125150"},
	} {
		t.Run(tc.sent, func(t *testing.T) {
			h := newRoutingHarness(t, withBridge())
			other := h.ast.AddPhone("trk-b7", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
			other.CallIn("202", asterisk.Party{Number: tc.sent}, nil)
			h.settle()
			if !h.b1.Ringing() {
				t.Fatal("bob does not ring")
			}
			if got := h.b1.ShownCaller().Number; got != tc.shown {
				t.Errorf("b1 shows %q, want %q", got, tc.shown)
			}
			other.HangUp()
			h.settle()
			rec := h.call("c1")
			if tc.shown == "anonymous" && (rec.CallerIDReceived != "anonymous" || rec.From.Number != "" || !rec.Anonymous) {
				t.Errorf("record %+v, want anonymous with no number", rec)
			}
			h.assertClean()
		})
	}
}
