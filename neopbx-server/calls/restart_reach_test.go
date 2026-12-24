//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Asterisk restarts with phones that are signed in, and none of them signs in
// again: a call right after it rings, with the server and in the inbound
// fallback without it. A phone that went away during the restart is known to be
// gone within seconds, not after up to a minute (#3064).
func TestPhonesRingRightAfterARestartOfAsterisk(t *testing.T) {
	t.Parallel()
	s, _, _ := startNamedLines(t, "restart-reach", func(setup *calls.Setup) {
		setup.Extensions = append(setup.Extensions, calls.Extension{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "c1"}}})
		configure := setup.Configure
		setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.InboundFallback = astconf.InboundFallback{DeviceIDs: []string{"b1"}, RingSeconds: 20}
			return configure(p, cfg)
		}
	})
	s.start()
	ctx := s.sys.Context()
	for _, id := range []string{"a1", "b1", "c1"} {
		must(t, s.sys.WaitOnline(ctx, id))
	}
	must(t, s.sys.Phone("c1").Close())

	// Asked to restart, Asterisk writes its database out before it ends
	connects := s.svc.Status(ctx).Reconnects
	must(t, s.svc.Restart(ctx, pbx.RestartNow))
	for s.svc.Status(ctx).Reconnects == connects {
		must(t, ctx.Err())
		time.Sleep(20 * time.Millisecond)
	}
	up := time.Now()
	s.call("right after the restart", s.sys.Phone("b1"), "202")

	for s.svc.OnlineDevices()[astconf.DeviceEndpoint("c1")] || !s.svc.DevicesKnown() {
		if time.Since(up) > 20*time.Second {
			t.Fatal("the phone that is gone still counts as registered")
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Logf("the phone that is gone was known %s after the connect", time.Since(up))
	if on := s.svc.OnlineDevices(); !on[astconf.DeviceEndpoint("a1")] || !on[astconf.DeviceEndpoint("b1")] {
		t.Errorf("registered after the restart: %v", on)
	}
	gone, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := s.sys.Phone("a1").Dial(gone, "203")
	must(t, err)
	if err := out.WaitEnded(gone); err != nil {
		t.Errorf("a call to the phone that is gone goes on: %v", err)
	}

	s.svc.Stop()
	must(t, s.sys.Asterisk.Restart(ctx))
	in, err := s.far.Dial(ctx, carriersim.AddressDID(1))
	must(t, err)
	ring, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	rings, err := s.sys.Phone("b1").WaitCall(ring)
	if err != nil {
		t.Fatalf("the inbound fallback does not ring right after a restart: %v", err)
	}
	must(t, rings.Answer(ctx))
	must(t, in.WaitAnswered(ctx))
	must(t, in.Hangup(ctx))
	must(t, rings.WaitEnded(ctx))
}
