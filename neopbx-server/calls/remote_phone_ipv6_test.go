//go:build calls

package calls_test

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
)

// Phones outside the local networks, with the server's external address
// set, are offered that address and hear each other both ways, also with
// the IPv6 transports on and an IPv6 host address, as NEOPBX_SIP_IPV6=auto
// turns them on for a hosted server with an IPv6 address (#256): the SDP
// to an IPv4 phone carries the external IPv4 address, not the IPv6 host
// address or the private one.
func TestRemotePhonesHearEachOtherWithTheIPv6TransportsOn(t *testing.T) {
	t.Parallel()
	for _, ipv6 := range []bool{false, true} {
		name := "IPv4 only"
		if ipv6 {
			name = "IPv6 transports on"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, calls.Setup{
				// Asterisk gets an IPv6 host address and a second IPv4
				// address (AltIP) in both runs; only the IPv6 transports
				// differ
				IPv6: true,
				Extensions: []calls.Extension{
					{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
					{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
				},
				Configure: func(p *calls.PBX, cfg *astconf.Config) error {
					s := &cfg.System
					// Every phone is remote: only a network nobody is in
					// is local. The external address the phones reach the
					// server on is its second IPv4 address, so the SDP
					// shows whether Asterisk put it in
					s.ExternalAddress = p.AltIP
					s.LocalNetworks = []string{"198.51.100.0/24"}
					// The server's own address is private, as behind a NAT:
					// the local networks take it (AutomaticLocalNetworks)
					s.InterfaceAddresses = []netip.Addr{netip.MustParseAddr(s.HTTP.Address)}
					if ipv6 {
						s.IPv6Address = "::"
					}
					return nil
				},
			})
			ctx := pbx.Context()
			alice, bob := pbx.Phone("a1"), pbx.Phone("b1")
			out, err := alice.Dial(ctx, "202")
			must(t, err)
			in, err := bob.WaitCall(ctx)
			must(t, err)
			if want := "c=IN IP4 " + pbx.Config.System.ExternalAddress; !strings.Contains(in.OfferSDP(), want) {
				t.Errorf("the phone was offered\n%s\nwant %s", in.OfferSDP(), want)
			}
			must(t, in.Answer(ctx))
			must(t, out.WaitAnswered(ctx))
			talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 3*time.Second)
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			pbx.AssertIdle(ctx)
		})
	}
}
