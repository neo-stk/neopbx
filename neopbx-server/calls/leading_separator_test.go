//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
)

// An emergency number with a separator in front of it, as a pasted
// " 112" carries one, reaches the engine and the failsafe and is placed,
// one case per kind of separator, with the engine up and down (P158a (1),
// #1957). A string that starts with a letter or a slash, and the special
// extension h, still match nothing.
func TestAnEmergencyNumberWithASeparatorInFrontIsPlaced(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"engine", "failsafe"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, emergencyFormsSetup(mode == "failsafe"))
			ctx := pbx.Context()
			a1 := pbx.Phone("a1")
			placed := []string{
				"%20112",       // a space
				")112",         // a closing bracket
				"-112",         // a hyphen
				".112",         // a dot
				"%C2%A0112",    // a no-break space
				"%C2%AD112",    // a soft hyphen
				"%E2%80%93112", // an en dash
				"%E2%80%89112", // a thin space
				"%E3%80%80112", // an ideographic space
			}
			for _, dialled := range placed {
				out, err := a1.Dial(ctx, dialled)
				must(t, err)
				if err := out.WaitAnswered(ctx); err != nil {
					t.Errorf("%s: %v", dialled, err)
					_ = out.Hangup(ctx)
					continue
				}
				must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
				must(t, out.Hangup(ctx))
			}
			recs, err := pbx.Carrier.Records(ctx)
			must(t, err)
			emergency := 0
			for _, r := range recs {
				if r.Emergency() && r.Number == "112" {
					emergency++
				}
			}
			if emergency != len(placed) {
				t.Errorf("%d emergency calls to 112 for %d strings: %+v", emergency, len(placed), recs)
			}
			// A slash cannot be named in a pattern, so it still matches
			// nothing, like a letter and the special extension h
			for _, dialled := range []string{"a112", "h", "/112"} {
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
			pbx.AssertIdle(ctx)
		})
	}
}

