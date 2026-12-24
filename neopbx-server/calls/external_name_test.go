//go:build calls

package calls_test

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// namedServer is the server's own service (package pbx) on the Asterisk of a
// test, with a name server the test can change and silence.
type namedServer struct {
	t     *testing.T
	sys   *calls.PBX
	names *sandbox.NameServer
	name  string
	dir   string

	routing  func() *engine.Routing
	hasRoute func(netip.Addr) bool

	mu    sync.Mutex
	model pbx.Model
	svc   *pbx.Service
	far   *phonefarm.Phone
}

func (s *namedServer) Model(context.Context) (pbx.Model, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.model, nil
}

const namedCaller, namedOutside = "+493023125045", "+493023125046"

// startNamed starts it behind a NAT with a host name as the external address
// (#2980), and with Asterisk's files as an install has them before
// the server's first apply: without an external address.
func startNamed(t *testing.T, name string) *namedServer {
	s := &namedServer{t: t, name: name, dir: t.TempDir()}
	s.routing = func() *engine.Routing { return calls.SimRouting(s.sys, nil) }
	var err error
	s.names, err = sandbox.ServeNames(map[string][]netip.Addr{name: {netip.MustParseAddr("192.0.2.1")}})
	must(t, err)
	t.Cleanup(func() { _ = s.names.Close() })
	s.sys = calls.Start(t, calls.Setup{
		Outside: calls.BehindNAT, NoEngine: true, PhoneTimeout: 4 * time.Minute,
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", DepartmentID: "d1", OutboundCallerID: namedCaller, Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", Number: "202", Name: "Bob Example", DepartmentID: "d1", Devices: []calls.Device{{ID: "b1"}}},
		},
		// UseSDPForRTP: the provider sends its audio where the SDP says
		Carrier: &carriersim.Options{Phones: []carriersim.Phone{{User: "outside", Number: namedOutside}}, UseSDPForRTP: true},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.System.LocalNetworks = []string{p.Sandbox.IP + "/32"}
			cfg.System.InterfaceAddresses = []netip.Addr{netip.MustParseAddr(cfg.System.HTTP.Address)}
			return nil
		},
	})
	s.model = pbx.Model{Asterisk: s.sys.Config}
	files, err := astconf.Render(s.sys.Config)
	must(t, err)
	_, err = astconf.Apply(context.Background(), s.dir, files, nil, astconf.Options{})
	must(t, err)
	s.model.Asterisk.System.ExternalAddress = name
	home := phonefarm.New(t, phonefarm.WithRegistrar(s.sys.PublicIP+":5060"), phonefarm.WithIP(s.sys.Public.IP), phonefarm.WithTimeout(20*time.Second))
	s.far, err = s.sys.Carrier.RegisterPhone(s.sys.Context(), home, "outside", phonefarm.Tone(phonefarm.Tones[4]))
	must(t, err)
	return s
}

// start starts the server, stop stops it, over the same files.
func (s *namedServer) start() {
	s.t.Helper()
	client, err := ari.New(ari.Config{URL: "http://" + net.JoinHostPort(s.sys.Asterisk.IP, "8088") + "/ari",
		Username: astconf.ARIUser, Password: s.sys.Config.System.ARIPassword, MinBackoff: 100 * time.Millisecond, MaxBackoff: 500 * time.Millisecond})
	must(s.t, err)
	// The server's own resolver, asking the test's name server
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", net.JoinHostPort(s.sys.Sandbox.IP, "53"))
	}}
	s.svc, err = pbx.New(pbx.Options{Source: s, ConfigDir: s.dir, Directory: s.sys.Directory,
		Link: syncLink{Client: client, dir: s.dir, ast: s.sys.Asterisk}, Control: cliControl{dir: s.dir, ast: s.sys.Asterisk},
		Routing:  engine.StaticRouting{R: s.routing()},
		Debounce: 100 * time.Millisecond, Lookup: astconf.LookupBy(resolver), LookupEvery: time.Second, HasRoute: s.hasRoute,
		// The test process is not the machine behind the NAT
		SendsFrom: func(netip.Addr) (netip.Addr, bool) { return netip.MustParseAddr(s.sys.Asterisk.IP), true }})
	must(s.t, err)
	s.svc.Start(context.Background())
	s.t.Cleanup(s.svc.Stop)
	s.connected()
	_, err = s.svc.Apply(s.sys.Context())
	must(s.t, err)
}

func (s *namedServer) connected() {
	s.t.Helper()
	ctx := s.sys.Context()
	for !s.svc.Connected() {
		must(s.t, ctx.Err())
		time.Sleep(20 * time.Millisecond)
	}
}

// reload changes a phone, as a settings change does, and has the server
// apply it.
func (s *namedServer) reload(name string) time.Duration {
	s.t.Helper()
	s.mu.Lock()
	devices := append([]astconf.Device(nil), s.model.Asterisk.Devices...)
	devices[1].DisplayName = name
	s.model.Asterisk.Devices = devices
	s.mu.Unlock()
	start := time.Now()
	res, err := s.svc.Apply(s.sys.Context())
	must(s.t, err)
	if !strings.Contains(strings.Join(res.Reloaded, " "), "res_pjsip.so") {
		s.t.Fatalf("%s: res_pjsip.so did not reload", name)
	}
	return time.Since(start)
}

// emergency calls 112 and expects the control room, heard when sound says so.
func (s *namedServer) emergency(when string, sound bool) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := s.sys.Phone("a1").Dial(ctx, "112")
	must(s.t, err)
	if err := c.WaitAnswered(ctx); err != nil {
		s.t.Errorf("%s: 112 was not answered: %v", when, err)
		return
	}
	if sound {
		if err := c.HearsOnly(ctx, carriersim.EmergencyTone); err != nil {
			s.t.Errorf("%s: 112: %v", when, err)
		}
	}
	must(s.t, c.Hangup(ctx))
}

// call calls between two phones and listens both ways.
func (s *namedServer) call(when string, to *phonefarm.Phone, number string) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	from := s.sys.Phone("a1")
	out, err := from.Dial(ctx, number)
	must(s.t, err)
	in, err := to.WaitCall(ctx)
	if err != nil {
		s.t.Errorf("%s: %s does not ring: %v", when, number, err)
		return
	}
	must(s.t, in.Answer(ctx))
	must(s.t, out.WaitAnswered(ctx))
	if err := in.HearsOnly(ctx, from.Tone()); err != nil {
		s.t.Errorf("%s: %s hears: %v", when, number, err)
	}
	if err := out.HearsOnly(ctx, to.Tone()); err != nil {
		s.t.Errorf("%s: the caller of %s hears: %v", when, number, err)
	}
	must(s.t, out.Hangup(ctx))
	must(s.t, in.WaitEnded(ctx))
}

func (s *namedServer) outside(when string) {
	s.t.Helper()
	s.call(when, s.far, carriersim.National(namedOutside))
}

// tells waits until Asterisk's transport names an address, "" for none.
func (s *namedServer) tells(ip string) {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	re := regexp.MustCompile(`external_media_address *: *(\S*)`)
	for {
		out, err := s.sys.Asterisk.CLI(ctx, "pjsip show transport "+astconf.TransportName(astconf.TransportUDP))
		must(s.t, err)
		m := re.FindStringSubmatch(out)
		if m != nil && m[1] == ip {
			return
		}
		if ctx.Err() != nil {
			s.t.Fatalf("Asterisk names %q, want %q", m, ip)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

var reCallID = regexp.MustCompile(`(?mi)^Call-ID: *(\S+)`)

// mediaAddresses are the addresses in the SDP of the calls the provider got,
// in order: one for each call, and one more when a later message of a call
// names another.
func (s *namedServer) mediaAddresses() []string {
	log, err := s.sys.Carrier.Asterisk().ReadFile(s.sys.Context(), sandbox.LogDir+"/carrier.log")
	must(s.t, err)
	var out []string
	seen := map[string]bool{}
	for _, m := range asteriskReceived(log, s.sys.PublicIP) {
		if !strings.HasPrefix(m, "INVITE ") {
			continue
		}
		media := m
		if f := reMedia.FindStringSubmatch(m); f != nil {
			media = f[1]
		}
		if key := reCallID.FindString(m) + media; !seen[key] {
			seen[key] = true
			out = append(out, media)
		}
	}
	return out
}

// A server behind a NAT with a host name as its external address keeps
// making calls, emergency calls first, when the name server is silent or has
// no such name any more: over a reload, a restart of Asterisk, one of the
// server, and in the failsafe. A new address needs no restart (#2980).
func TestCallsNameTheLastExternalAddressWhileItsNameHasNoAnswer(t *testing.T) {
	t.Parallel()
	s := startNamed(t, "pbx.external-name.invalid")
	_, err := s.sys.Carrier.Asterisk().CLI(s.sys.Context(), "pjsip set logger on")
	must(t, err)
	s.start()
	public := s.sys.PublicIP

	// The public address changed: the name still has the old one
	s.tells("192.0.2.1")
	s.emergency("the name's old address", false)
	s.names.Set(s.name, netip.MustParseAddr(public))
	s.tells(public)
	s.emergency("a new address", true)
	s.outside("a new address")

	s.names.Set(s.name)
	s.reload("No Such Name")
	s.emergency("a reload without a record", true)
	s.outside("a reload without a record")

	s.names.Set(s.name, netip.MustParseAddr(public))
	s.names.Silence(true)
	if took := s.reload("Silent Name Server"); took > 5*time.Second {
		t.Errorf("the reload took %s while the name server is silent", took)
	}
	s.emergency("a reload in silence", true)
	s.outside("a reload in silence")

	must(t, s.sys.Asterisk.Restart(s.sys.Context()))
	s.connected()
	must(t, s.sys.Phone("a1").Register(s.sys.Context()))
	s.tells(public)
	s.emergency("Asterisk's restart in silence", true)
	s.outside("Asterisk's restart in silence")

	s.svc.Stop()
	s.emergency("the server is down, the failsafe", true)
	must(t, s.sys.Asterisk.Restart(s.sys.Context()))
	must(t, s.sys.Phone("a1").Register(s.sys.Context()))
	s.emergency("Asterisk's restart without the server", true)
	s.start()
	s.reload("Restarted Server")
	s.tells(public)
	s.emergency("the server's restart in silence", true)
	s.outside("the server's restart in silence")

	media := s.mediaAddresses()
	if len(media) != 13 || media[0] != "192.0.2.1" {
		t.Fatalf("the provider was told the addresses %q, want the old one and 12 more", media)
	}
	for _, m := range media[1:] {
		if m != public {
			t.Errorf("the provider was told %q, want %s", m, public)
		}
	}
}

// A server that never learned the address of its external name: calls inside
// work, calls out on the line are refused before the provider hears of them,
// Admin Home says why, and an emergency call goes out with the server's own
// address. The failsafe rings its device and leaves out its outside number
// (#2997). The first answer ends it (#2980).
func TestAnEmergencyCallGoesOutWithoutAnyExternalAddress(t *testing.T) {
	t.Parallel()
	s := startNamed(t, "pbx.never-known.invalid")
	_, err := s.sys.Carrier.Asterisk().CLI(s.sys.Context(), "pjsip set logger on")
	must(t, err)
	s.model.Asterisk.InboundFallback = astconf.InboundFallback{DeviceIDs: []string{"b1"}, RingSeconds: 20,
		Number: carriersim.National(namedOutside), TrunkID: calls.TrunkAddress, Mark: "4711471147"}
	fallback := func() string {
		s.t.Helper()
		b, err := os.ReadFile(filepath.Join(s.dir, astconf.FileExtensions))
		must(t, err)
		return string(b)
	}
	outsideNumber := "PJSIP/" + carriersim.National(namedOutside) + "@"
	s.names.Silence(true)
	s.start()
	s.tells("")
	s.call("nothing is known", s.sys.Phone("b1"), "202")
	s.emergency("nothing is known", false)
	ctx := s.sys.Context()
	refused, err := s.sys.Phone("a1").Dial(ctx, carriersim.National(namedOutside))
	must(t, err)
	if err := refused.WaitAnswered(ctx); err == nil {
		t.Error("a call out was answered although no address is known")
	}
	if p := s.svc.NATProblems(ctx); len(p) == 0 || p[0].Kind != astconf.NATExternalUnresolved {
		t.Errorf("Admin Home is told %+v", p)
	}
	s.svc.Stop()
	s.emergency("the failsafe with nothing known", false)
	in, err := s.far.Dial(ctx, carriersim.AddressDID(1))
	must(t, err)
	rings, err := s.sys.Phone("b1").WaitCall(ctx)
	must(t, err)
	time.Sleep(time.Second)
	must(t, in.Hangup(ctx))
	must(t, rings.WaitEnded(ctx))
	if strings.Contains(fallback(), outsideNumber) {
		t.Error("the failsafe would dial its outside number while no address is known")
	}
	s.start()
	private := s.sys.Asterisk.IP
	if media := s.mediaAddresses(); len(media) != 2 || media[0] != private || media[1] != private {
		t.Errorf("the provider was told %q, want the server's own address %s for the two emergency calls and no other call", media, private)
	}
	s.names.Set(s.name, netip.MustParseAddr(s.sys.PublicIP))
	s.names.Silence(false)
	s.tells(s.sys.PublicIP)
	if !strings.Contains(fallback(), outsideNumber) {
		t.Error("the failsafe leaves out its outside number although the address is known")
	}
	s.emergency("the first answer", true)
	s.outside("the first answer")

	// The local networks need no restart either: a phone that is not in
	// them any more is told the public address
	told := func(when string, networks []string, want string) {
		t.Helper()
		s.mu.Lock()
		s.model.Asterisk.System.LocalNetworks = networks
		s.mu.Unlock()
		_, err := s.svc.Apply(ctx)
		must(t, err)
		out, err := s.sys.Phone("a1").Dial(ctx, "202")
		must(t, err)
		in, err := s.sys.Phone("b1").WaitCall(ctx)
		must(t, err)
		if m := reMedia.FindStringSubmatch(in.OfferSDP()); m == nil || m[1] != want {
			t.Errorf("%s: an inside phone is told %v, want %s", when, m, want)
		}
		must(t, out.Hangup(ctx))
		must(t, in.WaitEnded(ctx))
	}
	told("in the local networks", []string{s.sys.Sandbox.IP + "/32"}, private)
	told("without local networks", nil, s.sys.PublicIP)
	told("in them again", []string{s.sys.Sandbox.IP + "/32"}, private)
	if files := s.svc.Status(ctx).Restart.Files; slices.Contains(files, astconf.FilePJSIPTransport) {
		t.Error("Asterisk is to restart for the transports")
	}
}
