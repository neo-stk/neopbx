//go:build calls

package calls_test

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
)

// A phone shows "website" where a caller's number stands when a visitor calls
// from the website. Whoever dials that back gets a refusal at once, with the
// server and without it, and nothing goes to the provider.
func TestDiallingBackAWebsiteVisitorIsRefused(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceAndBob()})
	for _, how := range []string{"with the server", "without the server"} {
		if how == "without the server" {
			pbx.StopEngine()
		}
		ctx := pbx.Context()
		asked := time.Now()
		out, err := pbx.Phone("a1").Dial(ctx, "website")
		must(t, err)
		code, err := out.WaitFailed(ctx)
		must(t, err)
		t.Logf("%s: %d after %v", how, code, time.Since(asked).Round(time.Millisecond))
		if code != 404 || time.Since(asked) > 5*time.Second {
			t.Errorf("%s: %d after %v", how, code, time.Since(asked))
		}
	}
}
