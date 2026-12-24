//go:build calls

package calls_test

import (
	"net/netip"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// A web caller on the internet and a server behind a NAT, without STUN or
// TURN: its signalling comes over the server's own socket, as in the
// product, and its audio straight from outside. ICE finds the way through
// the forwarded audio ports, whoever calls (#2971).
func TestAWebCallerOutsideIsHeardThroughTheServersNAT(t *testing.T) {
	t.Parallel()
	const caller, outside = "+493023125047", "+493023125048"
	var public string
	sys := calls.Start(t, calls.Setup{
		Outside: calls.BehindNAT, PhoneTimeout: 40 * time.Second,
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", OutboundCallerID: caller,
				Devices: []calls.Device{{ID: "w1", WebRTC: true, FarmPhone: true, Configure: func(c *phonefarm.Config) { c.MediaIP = public }}}},
			{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1"}}},
		},
		Carrier: &carriersim.Options{Phones: []carriersim.Phone{{User: "outside", Number: outside}}, UseSDPForRTP: true},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			public = p.Public.IP
			cfg.System.ExternalAddress = p.PublicIP
			cfg.System.LocalNetworks = []string{p.Sandbox.IP + "/32"}
			cfg.System.InterfaceAddresses = []netip.Addr{netip.MustParseAddr(cfg.System.HTTP.Address)}
			return nil
		},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, map[string]string{carriersim.AddressDID(1): "alice"})
		},
	})
	home := phonefarm.New(t, phonefarm.WithRegistrar(sys.PublicIP+":5060"), phonefarm.WithIP(sys.Public.IP), phonefarm.WithTimeout(20*time.Second))
	far, err := sys.Carrier.RegisterPhone(sys.Context(), home, "outside", phonefarm.Tone(phonefarm.Tones[4]))
	must(t, err)
	web, desk := sys.Phone("w1"), sys.Phone("b1")
	for _, c := range []struct {
		name     string
		from, to *phonefarm.Phone
		number   string
	}{
		{"the web caller to the office", web, desk, "202"},
		{"the office to the web caller", desk, web, "201"},
		{"the web caller to the provider", web, far, carriersim.National(outside)},
		{"the provider to the web caller", far, web, carriersim.AddressDID(1)},
	} {
		ctx := sys.Context()
		out, err := c.from.Dial(ctx, c.number)
		must(t, err)
		in, err := c.to.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.WaitAnswered(ctx))
		for range 2 {
			if err := in.HearsOnly(ctx, c.from.Tone()); err != nil {
				t.Errorf("%s: the called side: %v", c.name, err)
			}
			if err := out.HearsOnly(ctx, c.to.Tone()); err != nil {
				t.Errorf("%s: the caller: %v", c.name, err)
			}
		}
		must(t, out.Hangup(ctx))
		must(t, in.WaitEnded(ctx))
		sys.AssertIdle(ctx)
	}
}
