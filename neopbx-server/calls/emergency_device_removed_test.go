//go:build calls

package calls_test

import (
	"slices"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// An emergency call goes on, with audio both ways, when its device leaves
// Asterisk's configuration, and the person's hang-up still ends it (#2840).
func TestAnEmergencyCallGoesOnWhenItsDeviceLeavesTheConfiguration(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{
		Extensions: aliceAndBob(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "operator"}}, EmergencyOperator: "operator"},
		Routing:    func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) },
	})
	ctx := p.Context()
	operator, err := p.Carrier.RegisterPhone(ctx, p.Farm, "operator")
	must(t, err)
	a1 := p.Phone("a1")
	out, err := a1.Dial(ctx, "112")
	must(t, err)
	in, err := operator.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, operator.Tone()))
	if _, err := p.Reconfigure(ctx, func(c *astconf.Config) {
		c.Devices = slices.DeleteFunc(c.Devices, func(d astconf.Device) bool { return d.ID == "a1" })
		for i := range c.Hints {
			c.Hints[i].DeviceIDs = slices.DeleteFunc(slices.Clone(c.Hints[i].DeviceIDs), func(id string) bool { return id == "a1" })
		}
		c.Hints = slices.DeleteFunc(c.Hints, func(h astconf.Hint) bool { return len(h.DeviceIDs) == 0 })
	}); err != nil {
		t.Fatal(err)
	}
	must(t, out.HearsOnly(ctx, operator.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	p.AssertIdle(ctx)
}
