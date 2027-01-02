//go:build calls

package calls_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/calls"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
)

// waitLive waits until the live events of a call hold one of a type that
// fits, failing after a generous deadline.
func waitLive(t *testing.T, pbx *calls.PBX, call string, typ engine.LiveEventType, fits func(engine.CallSnapshot) bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(pbx.Context(), 30*time.Second)
	defer cancel()
	for {
		for _, ev := range pbx.Live() {
			if ev.Type == typ && ev.Call != nil && ev.Call.ID == call && fits(*ev.Call) {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no live event %s for %s", typ, call)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// A phone that holds the call and takes it back: the console hears
// call.held and call.resumed, and the audio flows both ways again.
func TestHoldAndResumeReachTheLiveEvents(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	out, in := answered(t, pbx)
	must(t, out.HearsOnly(ctx, b1.Tone()))

	must(t, in.Hold(ctx))
	waitLive(t, pbx, "c1", engine.LiveCallHeld, func(s engine.CallSnapshot) bool { return s.Held })
	must(t, in.Resume(ctx))
	waitLive(t, pbx, "c1", engine.LiveCallResumed, func(s engine.CallSnapshot) bool { return !s.Held })
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))

	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	var types []engine.LiveEventType
	for _, ev := range pbx.Live() {
		if ev.Call != nil && ev.Call.ID == "c1" {
			types = append(types, ev.Type)
		}
	}
	types = slices.Compact(types)
	want := []engine.LiveEventType{engine.LiveCallStarted, engine.LiveCallRinging, engine.LiveCallAnswered,
		engine.LiveCallHeld, engine.LiveCallResumed, engine.LiveCallEnded}
	if !slices.Equal(types, want) {
		t.Errorf("live events %v, want %v", types, want)
	}
	pbx.AssertIdle(ctx)
}
