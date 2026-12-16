//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
)

// A colleague's extension dialled from a phone with a separator in front
// or inside rings the colleague (#1971).
func TestAnExtensionDialledWithASeparatorRingsIt(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	ctx := pbx.Context()
	a1, b1 := pbx.Phone("a1"), pbx.Phone("b1")
	for _, dialled := range []string{"(202", "-202", "(202)", "20.2"} {
		out, err := a1.Dial(ctx, dialled)
		must(t, err)
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		in, err := b1.WaitCall(wctx)
		cancel()
		if err != nil {
			t.Errorf("%s did not ring 202: %v", dialled, err)
			_ = out.Hangup(ctx)
			continue
		}
		must(t, in.Hangup(ctx))
		must(t, out.WaitEnded(ctx))
	}
	pbx.AssertIdle(ctx)
}
