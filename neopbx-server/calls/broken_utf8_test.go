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

// A dialled string from a device that is not valid UTF-8 is refused at the
// entry and read through the failsafe (#1933): an emergency number in it is
// still one where the stray bytes are those of a separator (a lone 0xC2 or
// 0xA0 is half of a no-break space, which the server drops), inside or
// after it; any other byte makes it no number, before or after 112, and it
// is refused at once, in both modes alike, as the engine reads it. A lone
// 0xC2 in front reaches the entry too (#1957). Valid UTF-8 reaches the
// engine.
func TestADialledStringThatIsNotUTF8GoesToTheFailsafe(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, emergencyFormsSetup(mode == "failsafe"))
			a1 := pbx.Phone("a1")
			for _, dialled := range []string{"1%E2%8012", "1%FF12", "112%E2%80", "%E2%80112", "%FF112"} {
				ctx := pbx.Context()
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
			placed := []string{"1%C212", "112%A0", "%C2112"}
			for _, dialled := range placed {
				ctx := pbx.Context()
				out, err := a1.Dial(ctx, dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Fatalf("%s: %v", dialled, err)
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
			}
			recs := waitRecords(t, pbx, answeredEmergencies(len(placed)))
			emergency := 0
			for _, r := range recs {
				if r.Emergency() && r.Number == "112" {
					emergency++
				}
			}
			if len(recs) != len(placed) || emergency != len(placed) {
				t.Errorf("the carrier saw %+v, want %d emergency calls to 112", recs, len(placed))
			}
			ctx := pbx.Context()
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
