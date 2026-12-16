//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A dialled string that is not valid UTF-8 does not reach the engine
// through Asterisk, and the call got no answer at all (#1933). The
// failsafe reads it instead, in both modes alike: an emergency number in it is still one
// (a lone 0xC2 is half of a no-break space, which the server drops), and
// the rest is refused at once. Valid UTF-8 still reaches the engine.
func TestADialledStringThatIsNotUTF8GetsAnAnswerAtOnce(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, emergencyFormsSetup(mode == "failsafe"))
			ctx := pbx.Context()
			a1 := pbx.Phone("a1")
			for _, dialled := range []string{"1%E2%8012", "1%FF12", "112%E2%80"} {
				out, err := a1.Dial(ctx, dialled)
				must(t, err)
				wctx, cancel := context.WithTimeout(ctx, 3*time.Second)
				_, err = out.WaitFailed(wctx)
				cancel()
				if err != nil {
					t.Errorf("%s: %v", dialled, err)
					_ = out.Hangup(ctx)
				}
			}
			out, err := a1.Dial(ctx, "1%C212")
			must(t, err)
			if err := out.WaitAnswered(ctx); err != nil {
				t.Fatalf("1%%C212: %v", err)
			}
			must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
			must(t, out.Hangup(ctx))
			recs, err := pbx.Carrier.Records(ctx)
			must(t, err)
			if len(recs) != 1 || !recs[0].Emergency() || recs[0].Number != "112" {
				t.Errorf("the carrier saw %+v, want one emergency call to 112", recs)
			}
			if mode == "engine" {
				// Valid UTF-8 that is no number: the engine has it and refuses it
				out, err := a1.Dial(ctx, "1%C3%A912")
				must(t, err)
				if _, err := out.WaitFailed(ctx); err != nil {
					t.Errorf("1%%C3%%A912: %v", err)
				}
				rec, err := pbx.WaitEnded(ctx, "c1")
				must(t, err)
				if rec.Outcome != engine.OutcomeUnknownNumber {
					t.Errorf("the engine's record %+v", rec)
				}
			}
			pbx.AssertIdle(ctx)
		})
	}
}
