//go:build calls

package calls_test

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A call goes out over the line that owns the caller's own number, also
// when the rule names another line first (#1076).
func TestAnOutsideCallTakesTheLineWithTheCallersNumber(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, outsideSetup(func(r *engine.Routing) {
		// Alice's number belongs to the second line of the rule
		addr := r.Trunks[calls.TrunkAddress]
		addr.MainNumber, addr.Numbers = carriersim.AddressDID(3), []string{carriersim.AddressDID(3)}
		r.Trunks[calls.TrunkAddress] = addr
		reg := r.Trunks[calls.TrunkRegistration]
		reg.Numbers = append(reg.Numbers, carriersim.AddressDID(1))
		r.Trunks[calls.TrunkRegistration] = reg
	}))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := pbx.Phone("a1").Dial(ctx, carriersim.National(pbx.Carrier.Phones()[0].Number))
	must(t, err)
	in, err := outside.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
	must(t, err)
	if sim.Trunk != carriersim.Registration || sim.CallerNumber != carriersim.AddressDID(1) {
		t.Errorf("the call went out over %s showing %s, want the registration line showing %s", sim.Trunk, sim.CallerNumber, carriersim.AddressDID(1))
	}
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}
