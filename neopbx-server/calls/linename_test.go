//go:build calls

package calls_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// The ringing phone of an agent shows the queue's name before the caller's,
// with the caller's own number, and the call then talks both ways (#2663).
func TestARingingPhoneNamesTheQueueTheCallerRang(t *testing.T) {
	t.Parallel()
	_, hook := withQueues(t, support(func(q *queues.Queue) { q.ShowName = engine.ShowNameBefore }))
	pbx := calls.Start(t, calls.Setup{Extensions: queueUsers(), RunInEngine: hook})
	ctx := pbx.Context()

	out, err := pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	if got := in.Remote(); got.DisplayName != "Support: Alice Example" || got.User != "201" {
		t.Errorf("the phone shows %q <%s>", got.DisplayName, got.User)
	}
	must(t, in.Answer(ctx))
	must(t, in.WaitAnswered(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.From.Name != "Alice Example" {
		t.Errorf("the record names the caller %q", rec.From.Name)
	}
	pbx.AssertIdle(ctx)
}
