//go:build calls

package calls_test

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
)

// A phone's forward key (a redirect, SIP 302) on a call that rings its
// extension alone sends the call where it names, through the engine as
// the person's divert: Carol's phone rings and the two talk (#282).
func TestAPhonesForwardKeyDivertsTheCall(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
			{ID: "carol", Number: "203", Name: "Carol Example", Devices: []calls.Device{{ID: "c1"}}},
		},
	})
	ctx := pbx.Context()
	alice, bob, carol := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Redirect(ctx, "sip:203@203.0.113.9"))
	toCarol, err := carol.WaitCall(ctx)
	must(t, err)
	must(t, toCarol.Answer(ctx))
	talk(t, pbx, out, toCarol, alice.Tone(), carol.Tone(), 2*time.Second)
	must(t, out.Hangup(ctx))
	must(t, toCarol.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}
