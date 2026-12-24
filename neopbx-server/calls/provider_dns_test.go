//go:build calls

package calls_test

import (
	"context"
	"net"
	"net/netip"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// Two lines that leave their IP version to the server, on the server's own
// service. The registration line follows its provider's name from IPv6 to
// IPv4, and to IPv6 and back as the server's way to IPv4 goes and comes
// (#2972); a call that is up stays on its version, with its sound. The
// address line's name has an IPv6 address of its own, for a website, and SRV
// records that lead to an IPv4 server: the line is there (#2981).
func TestLinesFollowTheirProvidersDNSRecords(t *testing.T) {
	t.Parallel()
	const moving, website, target = "moving.dns-test.invalid", "website.dns-test.invalid", "sip.dns-test.invalid"
	s := &namedServer{t: t, dir: t.TempDir()}
	var noIPv4 atomic.Bool
	s.hasRoute = func(ip netip.Addr) bool { return ip.Is6() || !noIPv4.Load() }
	s.routing = func() *engine.Routing {
		r := calls.SimRouting(s.sys, map[string]string{carriersim.RegistrationDID(1): "alice"})
		r.Outbound[0].TrunkIDs = []string{calls.TrunkRegistration}
		return r
	}
	s.sys = calls.Start(t, calls.Setup{
		IPv6: true, NoEngine: true, PhoneTimeout: 4 * time.Minute,
		Names: map[string]string{moving: "6", website: "6", target: "4"},
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", OutboundCallerID: namedCaller, Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1"}}},
		},
		Carrier: &carriersim.Options{Phones: []carriersim.Phone{{User: "outside", Number: namedOutside}}, UseSDPForRTP: true},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.System.IPv6Address = "::"
			for i := range cfg.Trunks {
				if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkRegistration {
					tr.Host = moving
				} else {
					tr.Host, tr.Port = website, 0
				}
			}
			return nil
		},
	})
	s.names = s.sys.NameServer
	s.names.Serve("_sip._udp."+website, net.SRV{Target: target, Port: 5060})
	s.model = pbx.Model{Asterisk: s.sys.Config}
	files, err := astconf.Render(s.sys.Config)
	must(t, err)
	_, err = astconf.Apply(context.Background(), s.dir, files, nil, astconf.Options{})
	must(t, err)
	ctx := s.sys.Context()
	carrier := s.sys.Carrier.Asterisk()
	_, err = carrier.CLI(ctx, "pjsip set logger on")
	must(t, err)
	s.far, err = s.sys.Carrier.RegisterPhone(ctx, s.sys.Farm, "outside", phonefarm.Tone(phonefarm.Tones[4]))
	must(t, err)
	s.start()

	four, six := s.sys.Asterisk.IP, "["+s.sys.IPv6+"]"
	contact := regexp.MustCompile(carriersim.RegistrationUser + `/sip:[^@]*@(\[[^\]]*\]|[^:;\s]*)`)
	registered := func(why, at string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		for {
			out, err := carrier.CLI(ctx, "pjsip show contacts")
			must(t, err)
			var last string
			for _, m := range contact.FindAllStringSubmatch(out, -1) {
				if last = m[1]; last == at {
					// The server follows a line that moved every two seconds and
					// gives it calls from then on
					time.Sleep(3 * time.Second)
					return
				}
			}
			if ctx.Err() != nil {
				t.Fatalf("%s: the line is registered at %q, want %s", why, last, at)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// invites counts the INVITEs the provider got from an address
	invites := func(from string) (n int) {
		t.Helper()
		log, err := carrier.ReadFile(ctx, sandbox.LogDir+"/carrier.log")
		must(t, err)
		seen := map[string]bool{}
		for _, m := range asteriskReceived(log, from) {
			if strings.HasPrefix(m, "INVITE ") {
				seen[reCallID.FindString(m)] = true
			}
		}
		return len(seen)
	}

	registered("the name has an IPv6 address only", six)
	s.emergency("SRV records to an IPv4 server", true)
	if n := invites(four); n != 1 {
		t.Errorf("the provider got %d calls over IPv4, want the emergency call", n)
	}

	from := s.sys.Phone("a1")
	out, err := from.Dial(ctx, carriersim.National(namedOutside))
	must(t, err)
	in, err := s.far.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	heard := func(when string) {
		t.Helper()
		if err := in.HearsOnly(ctx, from.Tone()); err != nil {
			t.Errorf("%s: the called side hears: %v", when, err)
		}
		if err := out.HearsOnly(ctx, s.far.Tone()); err != nil {
			t.Errorf("%s: the caller hears: %v", when, err)
		}
	}
	heard("before the move")
	if n := invites(six); n != 1 {
		t.Errorf("the provider got %d calls over IPv6, want the one that is up", n)
	}
	s.names.Set(moving, netip.MustParseAddr(s.sys.Carrier.IP()))
	registered("the name has an IPv4 address only now", four)
	heard("after the move")
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	s.outside("the first call after the move")
	if n := invites(four); n != 2 {
		t.Errorf("the provider got %d calls over IPv4, want the emergency call and the one after the move", n)
	}
	// The provider reaches the line where it is now, and once
	back, err := s.far.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	ring, err := from.WaitCall(ctx)
	must(t, err)
	must(t, ring.Answer(ctx))
	must(t, back.WaitAnswered(ctx))
	must(t, back.HearsOnly(ctx, from.Tone()))
	must(t, back.Hangup(ctx))
	must(t, ring.WaitEnded(ctx))

	six6, err := s.sys.Carrier.IPv6(ctx)
	must(t, err)
	noIPv4.Store(true)
	s.names.Set(moving, netip.MustParseAddr(s.sys.Carrier.IP()), netip.MustParseAddr(six6))
	registered("no way to the IPv4 address", six)
	s.outside("on IPv6 again")
	noIPv4.Store(false)
	before := invites(four)
	s.waitTransport(calls.TrunkRegistration, "transport-udp")
	registered("the way to IPv4 is back", four)
	s.outside("the way to IPv4 is back")
	if n := invites(four); n != before+1 {
		t.Errorf("the call after the way to IPv4 came back is not on IPv4: %d calls there, %d before", n, before)
	}
}

// waitTransport waits until Asterisk runs a line on a transport.
func (s *namedServer) waitTransport(trunk, want string) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	re := regexp.MustCompile(`(?m)^ *transport *: *(\S+)`)
	for {
		out, err := s.sys.Asterisk.CLI(ctx, "pjsip show endpoint "+astconf.TrunkEndpoint(trunk))
		must(s.t, err)
		if m := re.FindStringSubmatch(out); m != nil && m[1] == want {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
