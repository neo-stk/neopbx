//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// A caller whose line sends a short number shows with it on a real phone. One
// that sends the number of an extension here or an emergency number shows by
// name, and the phone gets no number to call back (#3580).
func TestAShortCallerNumberReachesThePhone(t *testing.T) {
	pbx := calls.Start(t, calls.Setup{
		PhoneTimeout: 40 * time.Second,
		Extensions:   failsafeUsers(),
		Carrier:      &carriersim.Options{},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.AddressDID(0): "bob"})
		},
	})
	ctx := pbx.WaitRegistered()
	b1 := pbx.Phone("b1")
	own := failsafeUsers()[0].Number
	for _, tc := range []struct{ sent, user, name string }{
		{"4502", "4502", ""}, {own, "anonymous", own + " (addr)"}, {"112", "anonymous", "112 (addr)"},
	} {
		key, err := pbx.Carrier.Call(ctx, carriersim.CallRequest{Trunk: carriersim.Address, To: carriersim.AddressDID(0), From: tc.sent, Tone: phonefarm.Tones[0]})
		if err != nil {
			t.Fatal(err)
		}
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		in, err := b1.WaitCall(wctx)
		cancel()
		if err != nil {
			t.Fatalf("%s: bob did not ring: %v", tc.sent, err)
		}
		remote := in.Remote()
		if remote.User != tc.user || remote.DisplayName != tc.name {
			t.Errorf("%s: bob sees %+v", tc.sent, remote)
		}
		_ = pbx.Carrier.Hangup(ctx, key)
		wctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		_ = in.WaitEnded(wctx)
		cancel()
	}
}
