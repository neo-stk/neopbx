//go:build calls

package calls_test

import (
	"net/netip"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neo-stk/neopbx/neopbx-server/calls"
	"github.com/neo-stk/neopbx/neopbx-server/calls/sandbox"
	"github.com/neo-stk/neopbx/neopbx-server/carriersim"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
)

func TestOutboundTrunkNATRewritesTheMediaAddress(t *testing.T) {
	t.Parallel()
	const callerNumber = "+493023125041"
	const outsideNumber = "+493023125042"
	const privateIP = "127.0.0.1"
	var externalIP string
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{{
			ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1",
			OutboundCallerID: callerNumber, Devices: []calls.Device{{ID: "a1"}},
		}},
		Carrier: &carriersim.Options{
			Phones:       []carriersim.Phone{{User: "outside", Number: outsideNumber}},
			UseSDPForRTP: true,
		},
		EmergencyCallerID: callerNumber,
		PhoneTimeout:      20 * time.Second,
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			s := &cfg.System
			externalIP = s.HTTP.Address
			s.ExternalAddress = externalIP
			s.LocalNetworks = []string{p.Sandbox.IP + "/32"}
			s.InterfaceAddresses = []netip.Addr{netip.MustParseAddr(privateIP), netip.MustParseAddr(externalIP)}
			cfg.Trunks = cfg.Trunks[:1]
			return nil
		},
		// Isolate the trunk's private SDP address in the PBX container.
		// The carrier cannot reach that loopback. The RTP socket still
		// accepts the same port on the routable sandbox address, the way
		// a port-forward delivers RTP without changing the offered port.
		Uploads: []sandbox.Upload{{Dir: sandbox.ConfigDir, Files: map[string][]byte{
			"custom/pjsip_nat.conf": []byte("[trk-addr](+type=endpoint)\nmedia_address = " + privateIP + "\n"),
		}}},
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, nil)
			trunk := r.Trunks[calls.TrunkAddress]
			trunk.MainNumber, trunk.Numbers = callerNumber, []string{callerNumber}
			r.Trunks[calls.TrunkAddress] = trunk
			delete(r.Trunks, calls.TrunkRegistration)
			r.Outbound[0].TrunkIDs = []string{calls.TrunkAddress}
			return r
		},
	})
	ctx := pbx.Context()
	carrier := pbx.Carrier.Asterisk()
	logging, err := carrier.CLI(ctx, "pjsip set logger host "+externalIP)
	must(t, err)
	if strings.Contains(logging, "No such command") {
		t.Fatal(logging)
	}
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	caller := pbx.Phone("a1")
	out, err := caller.Dial(ctx, carriersim.National(outsideNumber))
	must(t, err)
	in, err := outside.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))

	log, err := carrier.ReadFile(ctx, path.Join(sandbox.LogDir, "carrier.log"))
	must(t, err)
	invite := "INVITE sip:" + carriersim.National(outsideNumber) + "@"
	_, offer, found := strings.Cut(strings.ReplaceAll(log, "\r\n", "\n"), invite)
	offer, _, _ = strings.Cut(offer, "<--- ")
	if !found || !strings.Contains(offer, "c=IN IP4 "+externalIP+"\n") {
		t.Errorf("carrier INVITE should advertise %s in SDP, got:\n%s", externalIP, offer)
	}
	// Check the outward direction first so a muted return leg still
	// proves that the call and its outgoing RTP reached the simulator.
	must(t, in.HearsOnly(ctx, caller.Tone()))
	must(t, out.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}
