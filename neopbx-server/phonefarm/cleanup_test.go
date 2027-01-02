package phonefarm_test

import (
	"fmt"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/phonefarm"
)

// TestCleanupLetsRingingCallsEnd checks that a farm's cleanup ends calls
// with the far side's answer: a caller whose call still rings sends CANCEL,
// and the callee must still be there to answer it and end the call with
// 487, or with its own 480. A callee that stopped before would leave the
// CANCEL unanswered until the caller stops too, and stopping with a CANCEL
// in flight can crash sipgo. Each pair races once, so several pairs make a
// wrong order show up in nearly every run.
func TestCleanupLetsRingingCallsEnd(t *testing.T) {
	t.Parallel()
	const pairs = 8
	var calls []*phonefarm.Call
	t.Run("farm", func(t *testing.T) {
		f := phonefarm.New(t)
		ctx := f.Context()
		for i := range pairs {
			caller, callee := f.Phone(fmt.Sprint("caller", i)), f.Phone(fmt.Sprint("callee", i))
			out, err := caller.Dial(ctx, callee.URI())
			must(t, err)
			in, err := callee.WaitCall(ctx)
			must(t, err)
			must(t, in.Ring(ctx))
			must(t, out.WaitRinging(ctx))
			calls = append(calls, out)
		}
	})
	for i, c := range calls {
		if code := c.Status(); code != 480 && code != 487 {
			t.Errorf("caller%d's ringing call ended with %d at cleanup, want callee%d's 480 or 487", i, code, i)
		}
	}
}
