//go:build calls

package calls_test

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/calls"
)

// A phone that learned the dialog of someone else's call (from a packet
// capture, or by guessing) cannot take that call over with REFER and
// Replaces: carol's phone names the dialog of bob's call with alice, in
// full, with only the Call-ID right, and not at all. Each REFER is refused
// in the same way, so the phone cannot tell a dialog that exists from one
// that does not; alice and bob go on talking, carol keeps her call with
// dave, and nobody rings.
func TestAReplacesOfSomeoneElsesCallIsRefused(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: append(aliceBobCarol(),
		calls.Extension{ID: "dave", Number: "204", Name: "Dave Example", Devices: []calls.Device{{ID: "d1"}}})})
	ctx := pbx.Context()
	ab, ba := answered(t, pbx)
	a1, b1, c1, d1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1"), pbx.Phone("d1")

	cd, err := c1.Dial(ctx, "204")
	must(t, err)
	dc, err := d1.WaitCall(ctx)
	must(t, err)
	must(t, dc.Answer(ctx))
	must(t, cd.HearsOnly(ctx, d1.Tone()))
	must(t, cd.Hold(ctx))

	replaces := func(callID, toTag, fromTag string) string {
		return "sip:202@pbx.other.example?Replaces=" + url.QueryEscape(callID+";to-tag="+toTag+";from-tag="+fromTag)
	}
	for _, tc := range []struct {
		name  string
		refer func() error
	}{
		{"bob's dialog", func() error { return cd.AttendedTransferTo(ctx, ba, "202") }},
		{"alice's dialog", func() error { return cd.AttendedTransferTo(ctx, ab, "201") }},
		{"bob's Call-ID with other tags", func() error { return cd.Transfer(ctx, replaces(ba.ID(), "guess-1", "guess-2")) }},
		{"a dialog nobody has", func() error { return cd.Transfer(ctx, replaces("unknown-call-id", "guess-1", "guess-2")) }},
	} {
		must(t, tc.refer())
		code, err := cd.WaitTransferResult(ctx)
		if err != nil || code != 603 {
			t.Errorf("%s: carol's transfer ended with %d %v, want 603 like every other refused one", tc.name, code, err)
		}
		must(t, ab.HearsOnly(ctx, b1.Tone()))
		must(t, ba.HearsOnly(ctx, a1.Tone()))
		short, cancel := context.WithTimeout(ctx, time.Second)
		for _, p := range []string{"a1", "b1", "c1", "d1"} {
			if again, err := pbx.Phone(p).WaitCall(short); err == nil {
				t.Errorf("%s: %s rang, from %+v", tc.name, p, again.Remote())
			}
		}
		cancel()
	}
	must(t, cd.Resume(ctx))
	must(t, cd.HearsOnly(ctx, d1.Tone()))
	must(t, dc.HearsOnly(ctx, c1.Tone()))
	must(t, ab.Hangup(ctx))
	must(t, ba.WaitEnded(ctx))
	must(t, cd.Hangup(ctx))
	must(t, dc.WaitEnded(ctx))
	for _, id := range []string{"c1", "c2"} {
		rec, err := pbx.WaitEnded(ctx, id)
		must(t, err)
		if len(rec.Legs) != 2 {
			t.Errorf("call %s has %d legs, want 2: %+v", id, len(rec.Legs), rec.Legs)
		}
	}
	if n := len(pbx.Journal.All()); n != 2 {
		t.Errorf("%d journal records, want the two calls", n)
	}
	pbx.AssertIdle(ctx)
}
