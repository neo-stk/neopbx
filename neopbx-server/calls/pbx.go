// Package calls is the harness of NeoPBX's call tests: calls between
// virtual phones through the real call engine and a real Asterisk, with
// the audio checked by frequency.
//
// A test describes extensions and their devices, and Start does the rest: it
// writes Asterisk's configuration with astconf, starts NeoPBX's Asterisk
// image in the sandbox (and the carrier simulator when the test asks for
// trunks), runs the call engine in the test process with an in-memory
// directory and journal, connects it over ARI, and registers a phone of
// the phone farm for every device. Everything is removed when the test
// ends; a failed test prints Asterisk's log, the events the engine got,
// the call records and every phone's SIP log.
//
// The tests themselves are in this folder behind the build tag "calls" and
// run inside the sandbox (see package sandbox). docs/call-tests.md
// describes how to write one.
package calls

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm/farmdtls"
)

// Extension is an extension of the test's phone system.
type Extension struct {
	// ID is the extension's id, lowercase letters and digits, and Number
	// its internal number.
	ID     string
	Number string
	Name   string
	// RingTimeout is the extension's own ring time; zero means Setup's.
	RingTimeout time.Duration
	Devices     []Device
	// DepartmentID, OutboundCallerID, EmergencyCallerID and OutboundCalls
	// go to the engine's extension as they are (see engine.Extension).
	DepartmentID      string
	OutboundCallerID  string
	EmergencyCallerID string
	OutboundCalls     string
}

// Device is a device of an extension: a PJSIP endpoint dev-<ID> and a phone of
// the farm that registers there.
type Device struct {
	// ID is the device's id, lowercase letters and digits, unique in the
	// test.
	ID string
	// Offline leaves the phone unregistered.
	Offline bool
	// EmergencyCallerID is the number the failsafe sends with this
	// device's emergency calls; empty means Setup.EmergencyCallerID.
	EmergencyCallerID string
	// Country is the own country of the device's site (P156), for the
	// engine; the failsafe takes the countries of Setup.Configure.
	Country string
	// AtSite puts the device at a site of the department SiteDepartment
	// ("" for a site of no department) whose emergency caller ID is
	// SiteEmergencyCallerID (#1859), for the engine.
	AtSite                bool
	SiteDepartment        string
	SiteEmergencyCallerID string
	// Password is the device's SIP password; empty makes one. A test that
	// writes the configuration from a store (Setup.Configure) sets the
	// store's.
	Password string
	// WebRTC makes the device a web caller: the ws transport with
	// webrtc on and Opus first. Unless FarmPhone is set, no phone of the
	// farm registers there; a
	// browser does (the browser call tests in calls/browsercalls).
	WebRTC bool
	// FarmPhone, with WebRTC, puts a phone of the farm in the browser's
	// place: SIP over Asterisk's WebSocket, DTLS-SRTP with ICE, and Opus
	// first (Codecs changes what the phone offers).
	FarmPhone bool
	// Video lets a WebRTC device carry video, as a web device of a
	// department with video calls between colleagues on (#396): its
	// endpoint offers VP8 and H.264, and the engine marks a call between
	// two such devices.
	Video bool
	// Codecs are the codecs the phone offers, best first, and its
	// endpoint allows; empty means PCMU and PCMA.
	Codecs []phonefarm.Codec
	// SRTP makes the device a desk phone on SIP over TLS with SDES-SRTP:
	// its endpoint and its phone speak only TLS and RTP/SAVP. Asterisk
	// then gets a TLS listener on 5061 with a certificate for the test.
	SRTP bool
	// Configure changes the device's farm phone last, for abilities no
	// field here names.
	Configure func(*phonefarm.Config)
	// SubscribeDepartments, with Setup.Presence, are the departments whose
	// hints the device may subscribe to (its subscribe scope). Empty
	// means the extension's own department.
	SubscribeDepartments []string
	// Mailbox gives the device the message lamp of its extension's
	// mailbox (<extension>@neopbx).
	Mailbox bool
	// UserAgent is the User-Agent the device's phone sends; empty means
	// the farm's.
	UserAgent string
}

// TLSCertPath and TLSKeyPath are where the test's certificate goes in the container.
const (
	TLSCertPath = "/etc/neopbx/tls/cert.pem"
	TLSKeyPath  = "/etc/neopbx/tls/key.pem"
)

// Outside says how the server reaches the public network of a test.
type Outside int

const (
	// NoOutside: everything is on the run's one network.
	NoOutside Outside = iota
	// BehindNAT: the server has a private address behind a router.
	BehindNAT
	// OwnPublicAddress: the server has a public address itself.
	OwnPublicAddress
)

// Setup describes the phone system of one test.
type Setup struct {
	// Certificate makes the certificate chain and key of Asterisk's TLS
	// listener, in PEM, for its address and the test process's; nil makes one
	// for the test that is its own authority.
	Certificate     func(asterisk, tests string) (certPEM, keyPEM []byte, err error)
	OmitFailureLogs bool
	// ARITransport, when set, carries the requests of each engine that starts
	// to Asterisk, so a test can end them as when the server is killed.
	ARITransport func(http.RoundTripper) http.RoundTripper
	// IPv6 puts the PBX's Asterisk on an IPv6 network of the run too, so
	// it has a global IPv6 host address as a hosted server does (#256).
	// The phones stay on IPv4.
	IPv6 bool
	// Outside puts the carrier simulator on a public network of its own
	// next to the run's network, which is then the office's private one
	// (sandbox.NATHost). BehindNAT gives Asterisk only a private address
	// and a router that forwards its ports; OwnPublicAddress gives it an
	// address on both networks, as a hosted server has. PBX.Public is the
	// test process's place on the public network, for phones outside.
	Outside Outside
	// Names are host names that lead to the carrier simulator, for a line
	// that reaches it by name: "4", "6" or "46" for the versions of the
	// addresses they have. Asterisk asks a name server of the test for them;
	// with a 6 the simulator speaks IPv6 too, which needs IPv6.
	Names      map[string]string
	Extensions []Extension
	// RingTimeout is how long devices ring; zero means 20 seconds.
	RingTimeout time.Duration
	// Carrier starts the carrier simulator and connects NeoPBX to it
	// with two trunks: "addr" (address-based, the emergency trunk) and
	// "reg" (registration). Nil means no trunks.
	Carrier *carriersim.Options
	// Streams lets the simulator speak SIP over TCP and TLS too, for lines on
	// them: the address line's calls come in over TCP. It takes the
	// certificate of Asterisk's own TLS listener, so it needs a device with
	// SRTP.
	Streams bool
	// StreamNames are host names on that certificate besides the addresses,
	// for a line on TLS whose provider is a name.
	StreamNames []string
	// Country is the server's country, whose emergency numbers Asterisk
	// and the simulator's sink know; empty means "DE".
	Country string
	// EmergencyCallerID is the server's emergency caller ID, in the
	// format the emergency trunk expects; empty means
	// DefaultEmergencyCallerID. It needs Carrier.
	EmergencyCallerID string
	// Fallback lists the devices the failsafe rings for inbound calls
	// when the engine is down. It needs Carrier.
	Fallback []string
	// NoEngine leaves the call engine stopped from the start, so every
	// call takes the failsafe.
	NoEngine bool
	// PhoneTimeout is how long the contexts from Context last; zero means
	// 15 seconds.
	PhoneTimeout time.Duration
	// Presence writes the hints as the server's presence part does: one
	// per extension in a context of its department
	// (Extension.DepartmentID), with the custom state
	// Stasis:ext-<extension> and CustomPresence, also for extensions
	// without devices; and every device subscribes in its own scope
	// (Device.SubscribeDepartments).
	Presence bool
	// Pickup sets the engine's pickup codes.
	Pickup engine.Pickup
	// Resolve answers numbers before the directory does, for destinations
	// a test brings along with its Route.
	Resolve func(number string) (engine.Destination, bool)
	// Route picks the application for a destination; nil is the
	// engine's default.
	Route engine.Route
	// Uploads are more files for the Asterisk container, such as prompts.
	Uploads []sandbox.Upload
	// Routing gives the engine its trunks, DIDs and rules; it is called
	// once the carrier simulator runs. Nil means internal calls only.
	// SimRouting is the routing of the simulator's two trunks.
	Routing func(p *PBX) *engine.Routing
	// Extend adds destination kinds to the engine's registry and may wrap
	// its directory, each time an engine starts: ring groups, paging and
	// intercom register their resolvers this way. Nil keeps the defaults.
	Extend func(p *PBX, dests *engine.Destinations, dir engine.Directory) engine.Directory
	// Destinations makes the engine's registry of destination kinds, and
	// DialCodes its dial codes; both are called once, after Routing. Nil
	// means the engine's defaults.
	Destinations func(p *PBX) *engine.Destinations
	DialCodes    func(p *PBX) *engine.DialCodes
	// Features are the engine's settings for hold and transfer; nil means
	// engine.DefaultFeatures.
	Features *engine.Features
	// Companions picks what runs next to an answered call, such as the
	// recorder of package recording; nil means nothing.
	Companions engine.Companions
	// Observe sees every event from Asterisk before the engine does, as
	// pbx.Options.Observe does in the server.
	Observe func(asterisk.Event)
	// Configure changes the configuration after the harness built it and
	// before Asterisk starts, once the carrier simulator runs (when Carrier
	// asks for it): a test
	// that takes the configuration from the store's calling.Part puts it
	// in here. The trunks it leaves must still point at the simulator.
	Configure func(p *PBX, cfg *astconf.Config) error
	// CustomFiles are files for Asterisk's custom folder (astconf.CustomDir)
	// of this test only, such as a dialplan context that reaches the
	// engine without the entry's checks. The product never writes them.
	CustomFiles map[string]string
	// Peers are the addresses of other phone systems of the test, NeoPBX
	// Asterisks started in the same sandbox, that trunks may point at: the
	// other end of a bridge.
	Peers []string

	// Engine may change the engine's configuration before each start:
	// destination kinds of later features, a directory that knows their
	// numbers.
	Engine func(p *PBX, cfg *engine.Config)
	// RunInEngine, when set, may change the engine's configuration before
	// each start of the engine and gets the engine once it runs: a feature
	// that runs inside the engine (queues) wires itself in here.
	RunInEngine func(cfg *engine.Config) func(*engine.Engine)
	// FaxSessions turns on Asterisk's manager interface with the server's
	// own manager user and gives the engine the pages of a running fax
	// from it, as the server does (docs/fax.md).
	FaxSessions bool
}

// resolver is the directory of a test with Setup.Resolve in front.
type resolver struct {
	*engine.MemoryDirectory
	resolve func(number string) (engine.Destination, bool)
}

func (r resolver) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if d, ok := r.resolve(number); ok {
		return d, nil
	}
	return r.MemoryDirectory.ResolveNumber(ctx, number)
}

// DefaultEmergencyCallerID is the server's emergency caller ID when the
// setup names none.
const DefaultEmergencyCallerID = "+493023125199"

// The trunk ids of the carrier simulator's trunks.
const (
	TrunkAddress      = "addr"
	TrunkRegistration = "reg"
)

// PBX is the running phone system of one test.
type PBX struct {
	t     *testing.T
	setup Setup
	// AltIP is Asterisk's IPv4 address on the IPv6 network (Setup.IPv6),
	// which the test process reaches too; empty without it.
	AltIP string
	// Public is the test process's place on the public network and
	// PublicIP the server's address there, its router's behind a NAT
	// (Setup.Outside).
	Public   *sandbox.Sandbox
	PublicIP string
	// IPv6 is Asterisk's IPv6 address with Setup.IPv6, and Names the
	// addresses of Setup.Names.
	IPv6  string
	Names map[string][]netip.Addr
	// NameServer answers for them; a test may change what it says.
	NameServer *sandbox.NameServer

	amiOnce sync.Once
	ami     *amiReader

	Sandbox  *sandbox.Sandbox
	Asterisk *sandbox.Asterisk
	// Carrier is the carrier simulator, when Setup asked for it.
	Carrier   *carriersim.Sim
	Farm      *phonefarm.Farm
	Directory *engine.MemoryDirectory
	Journal   *engine.MemoryJournal
	// Config is the configuration astconf wrote.
	Config astconf.Config

	phones  map[string]*phonefarm.Phone
	devices map[string]Device

	confDir string
	// ip is the Asterisk container's address, fixed before it starts
	// because the configuration names it.
	ip     string
	proxy  *proxy
	trace  *trace
	live   *liveLog
	ids    atomic.Int64
	mu     sync.Mutex
	run    *engineRun
	ariURL string
	// routing is what Setup.Routing gave.
	routing   *engine.Routing
	dests     *engine.Destinations
	dialCodes *engine.DialCodes
	// emergencyCallerID is the server's emergency caller ID.
	emergencyCallerID string
	port              *tracingPort
	// tls is the test's certificate, when a device uses SRTP.
	tls *testCert
	// emergencies is what the last engine remembered of emergency calls when
	// it stopped, for the next one
	emergencies []engine.EmergencyMemory
}

type engineRun struct {
	eng    *engine.Engine
	client *ari.Client
	cancel context.CancelFunc
	done   chan struct{}
}

func secret() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "test-only-" + hex.EncodeToString(b[:])
}

// running are the phone systems of the tests that run, by test name, for
// Explain.
var running sync.Map

// Explain logs what the test's Asterisk holds now (Asterisk.CallState):
// channels, bridges and adoption snapshots. A test helper calls it right
// before it fails, while the calls are still up, so a red test about what
// a phone hears names the source. A subtest finds its parent's phone
// system.
func Explain(t *testing.T) {
	t.Helper()
	name := t.Name()
	for {
		if v, ok := running.Load(name); ok {
			p := v.(*PBX)
			if p.Asterisk == nil {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			t.Logf("Asterisk at the failure:\n%s", p.Asterisk.CallState(ctx))
			return
		}
		i := strings.LastIndex(name, "/")
		if i < 0 {
			return
		}
		name = name[:i]
	}
}

// Start starts the phone system the setup describes. Phones of devices that
// are not Offline are registered when it returns, and the engine is
// connected to Asterisk unless the setup says NoEngine.
// country is the setup's country, "DE" when it names none.
func (p *PBX) country() string {
	if p.setup.Country != "" {
		return p.setup.Country
	}
	return "DE"
}

func Start(t *testing.T, s Setup) *PBX {
	t.Helper()
	if s.RingTimeout == 0 {
		s.RingTimeout = 20 * time.Second
	}
	if s.PhoneTimeout == 0 {
		s.PhoneTimeout = 15 * time.Second
	}
	p := &PBX{
		t:         t,
		setup:     s,
		Sandbox:   sandbox.Get(t),
		Directory: engine.NewMemoryDirectory(),
		Journal:   engine.NewMemoryJournal(),
		phones:    map[string]*phonefarm.Phone{},
		devices:   map[string]Device{},
		trace:     &trace{},
		live:      newLiveLog(),
	}
	// The setup before Asterisk has a minute. StartAsterisk has a minute of
	// its own, and what follows gets a fresh one below: on a loaded machine
	// the starts alone can take most of a minute, and the check of
	// Asterisk's console then failed on a deadline that was spent before it
	// began (#1096).
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	host := p.outside(ctx)
	var v6, v6cidr string
	if s.IPv6 {
		var err error
		if v6, v6cidr, err = p.Sandbox.IPv6Network(ctx, "v6"); err != nil {
			t.Fatal(err)
		}
	}
	if s.Carrier != nil {
		opts := *s.Carrier
		opts.Sandbox = p.Public
		if len(s.Names) > 0 {
			opts.IPv6Network = v6
		}
		if len(opts.EmergencyNumbers) == 0 {
			opts.EmergencyNumbers = astconf.EmergencyNumbersFor(p.country())
		}
		if s.Streams {
			opts.PBXTransport = "tcp"
			opts.Certificate = func(ip string) (cert, key []byte, err error) {
				addresses := []string{ip, p.Sandbox.IP}
				if host != nil {
					addresses = append(addresses, host.IP, p.PublicIP)
				}
				if p.tls, err = newTestCert(append(addresses, s.StreamNames...)...); err != nil {
					return nil, nil, err
				}
				return p.tls.certPEM, p.tls.keyPEM, nil
			}
		}
		p.Carrier = carriersim.Start(t, opts)
	}
	dns := p.serveNames(ctx)
	if host != nil {
		p.ip = host.IP
	} else {
		ip, err := p.Sandbox.NewIP(ctx)
		if err != nil {
			t.Fatal(err)
		}
		p.ip = ip
	}
	alsoOn := map[string]string{}
	hostIP := ""
	if s.Outside == OwnPublicAddress {
		alsoOn[p.Public.Network] = p.PublicIP
		// Asterisk takes the machine's own name for its address: it finds the
		// private one, as on a hosted server with an internal network (#2973)
		hostIP = p.ip
	}
	if s.IPv6 {
		self, err := sandbox.FixedIP(v6cidr, 1)
		if err != nil {
			t.Fatal(err)
		}
		if p.AltIP, err = sandbox.FixedIP(v6cidr, 2); err != nil {
			t.Fatal(err)
		}
		if err := p.Sandbox.Docker.ConnectNetwork(ctx, v6, p.Sandbox.Self(), self); err != nil {
			t.Fatal(err)
		}
		alsoOn[v6] = p.AltIP
	}
	cfg, err := p.config(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p.Config = cfg
	// The configuration folder lives in the test process, as it lives in
	// the server, and is copied into the container. Later changes go
	// through astconf.Apply the same way (Reconfigure).
	p.confDir = t.TempDir()
	files, err := astconf.Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := astconf.Apply(ctx, p.confDir, files, nil, astconf.Options{}); err != nil {
		t.Fatal(err)
	}
	// The full log has the dialplan steps; a failed test prints it.
	if err := os.WriteFile(filepath.Join(p.confDir, astconf.CustomDir, "logger_calls.conf"),
		[]byte("full.log => notice,warning,error,verbose(3)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, body := range s.CustomFiles {
		if err := os.WriteFile(filepath.Join(p.confDir, astconf.CustomDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	conf, err := readTree(p.confDir)
	if err != nil {
		t.Fatal(err)
	}
	music := sandbox.ToneWAV(MusicOnHoldTones, 10*time.Second)
	uploads := []sandbox.Upload{
		{Dir: sandbox.ConfigDir, Files: conf},
		{Dir: "/var/lib", Files: map[string][]byte{"neopbx/moh/default/music.wav": music}},
		// Asterisk records into recording/ of its spool and does not make
		// the folder; the installs make it (docker/entrypoint.sh).
		{Dir: "/var/spool/asterisk", Files: map[string][]byte{"recording/.keep": nil}, UID: sandbox.AsteriskUser, GID: sandbox.AsteriskUser},
	}
	if cfg.System.TLS.Enabled {
		if p.tls == nil {
			if p.tls, err = newTestCert(p.ip, p.Sandbox.IP); err != nil {
				t.Fatal(err)
			}
		}
		if s.Certificate != nil {
			if p.tls.certPEM, p.tls.keyPEM, err = s.Certificate(p.ip, p.Sandbox.IP); err != nil {
				t.Fatal(err)
			}
		}
		uploads = append(uploads, sandbox.Upload{Dir: "/etc", Files: map[string][]byte{
			strings.TrimPrefix(TLSCertPath, "/etc/"): p.tls.certPEM,
			strings.TrimPrefix(TLSKeyPath, "/etc/"):  p.tls.keyPEM,
		}})
	}
	p.Asterisk = sandbox.StartAsterisk(t, sandbox.AsteriskSpec{
		OmitFailureLogs: s.OmitFailureLogs,
		Role:            "pbx",
		Uploads:         append(uploads, s.Uploads...),
		LogFiles:        []string{"full.log"},
		IP:              p.ip,
		AlsoOn:          alsoOn,
		HostIP:          hostIP,
		Host:            host,
		DNS:             dns,
	})
	if v6 != "" {
		if p.IPv6, err = p.Asterisk.IPv6(ctx, v6); err != nil {
			t.Fatal(err)
		}
	}
	cancel()
	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	if problems, err := p.Asterisk.Problems(ctx); err != nil {
		t.Fatal(err)
	} else if len(problems) > 0 {
		if s.OmitFailureLogs {
			t.Fatalf("Asterisk reported %d warnings while loading the configuration", len(problems))
		}
		t.Fatalf("Asterisk warned while loading NeoPBX's configuration:\n%s", strings.Join(problems, "\n"))
	}
	if p.Carrier != nil {
		pbx := p.Asterisk.IP
		if p.PublicIP != "" {
			pbx = p.PublicIP
		}
		if err := p.Carrier.ConnectPBX(ctx, pbx, 5060); err != nil {
			t.Fatal(err)
		}
	}

	// ARI goes through a proxy in the test process, so a test can cut
	// the engine's connection to Asterisk.
	p.proxy, err = newProxy(p.Asterisk.IP + ":8088")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.proxy.Close)
	p.ariURL = "http://" + p.proxy.Addr() + "/ari"

	t.Cleanup(p.report)
	if s.Routing != nil {
		p.routing = s.Routing(p)
	}
	if s.Destinations != nil {
		p.dests = s.Destinations(p)
	}
	if s.DialCodes != nil {
		p.dialCodes = s.DialCodes(p)
	}
	if !s.NoEngine {
		p.StartEngine()
	}

	p.Farm = phonefarm.New(t,
		phonefarm.WithFailureLogs(!s.OmitFailureLogs),
		phonefarm.WithRegistrar(p.Asterisk.IP+":5060"),
		phonefarm.WithIP(p.Sandbox.IP),
		phonefarm.WithTimeout(s.PhoneTimeout))
	for _, u := range s.Extensions {
		for _, d := range u.Devices {
			if d.WebRTC && !d.FarmPhone {
				continue
			}
			ph := p.phone(u, d)
			p.phones[d.ID] = ph
			if d.Offline {
				continue
			}
			if err := ph.Register(ctx); err != nil {
				if s.OmitFailureLogs {
					t.Fatal("phone registration failed")
				}
				t.Fatalf("register %s: %v", d.ID, err)
			}
			if err := p.waitOnline(ctx, d.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	running.Store(t.Name(), p)
	t.Cleanup(func() { running.Delete(t.Name()) })
	return p
}

// serveNames starts the test's name server (Setup.Names) and returns its
// address for Asterisk.
func (p *PBX) serveNames(ctx context.Context) []string {
	if len(p.setup.Names) == 0 {
		return nil
	}
	p.Names = map[string][]netip.Addr{}
	for name, versions := range p.setup.Names {
		if !strings.HasSuffix(name, ".invalid") {
			p.t.Fatalf("calls: the name %s must end in .invalid, which no real name server knows", name)
		}
		if strings.Contains(versions, "6") {
			ip, err := p.Carrier.IPv6(ctx)
			if err != nil {
				p.t.Fatal(err)
			}
			p.Names[name] = append(p.Names[name], netip.MustParseAddr(ip))
		}
		if strings.Contains(versions, "4") {
			p.Names[name] = append(p.Names[name], netip.MustParseAddr(p.Carrier.IP()))
		}
	}
	server, err := sandbox.ServeNames(p.Names)
	if err != nil {
		p.t.Fatal(err)
	}
	p.NameServer = server
	p.t.Cleanup(func() { _ = server.Close() })
	return []string{p.Sandbox.IP}
}

// Lookup is the server's own resolver, asking the test's name server.
func (p *PBX) Lookup() astconf.Lookup {
	return astconf.LookupBy(&net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", net.JoinHostPort(p.Sandbox.IP, "53"))
	}})
}

// natRTP is the audio port range of a server behind a NAT: the router
// opens a socket for each port.
var natRTP = [2]int{10100, 10139}

// outside makes the public network and, behind a NAT, the machine and its
// router (Setup.Outside).
func (p *PBX) outside(ctx context.Context) *sandbox.NATHost {
	t := p.t
	switch p.setup.Outside {
	case BehindNAT:
		ports := []int{5060}
		for port := natRTP[0]; port <= natRTP[1]; port++ {
			ports = append(ports, port)
		}
		h, err := p.Sandbox.NATHost(ctx, ports, []int{5060, 5061})
		t.Cleanup(func() { _ = h.Close(context.Background()) })
		if err != nil {
			t.Fatal(err)
		}
		p.Public, p.PublicIP = h.Public, h.PublicIP
		return h
	case OwnPublicAddress:
		network, cidr, err := p.Sandbox.PublicNetwork(ctx)
		if err != nil {
			t.Fatal(err)
		}
		self, err := sandbox.FixedIP(cidr, 1)
		if err != nil {
			t.Fatal(err)
		}
		if p.PublicIP, err = sandbox.FixedIP(cidr, 2); err != nil {
			t.Fatal(err)
		}
		if err := p.Sandbox.Docker.ConnectNetwork(ctx, network, p.Sandbox.Self(), self); err != nil {
			t.Fatal(err)
		}
		p.Public = p.Sandbox.On(network, self)
	}
	return nil
}

// waitOnline waits until Asterisk reports the device's endpoint online.
// Asterisk answers the REGISTER before it updates the endpoint's state,
// and the engine rings only devices that are online.
func (p *PBX) waitOnline(ctx context.Context, deviceID string) error {
	return p.WaitEndpoint(ctx, astconf.DeviceEndpoint(deviceID))
}

// WaitEndpoint waits until Asterisk reports a PJSIP endpoint online: a
// device's, or a bridge's trunk that another system registers at.
func (p *PBX) WaitEndpoint(ctx context.Context, resource string) error {
	u := "http://" + p.Asterisk.IP + ":8088/ari/endpoints/PJSIP/" + resource
	var last string
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.SetBasicAuth(astconf.ARIUser, p.Config.System.ARIPassword)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			var ep struct {
				State string `json:"state"`
			}
			err = json.NewDecoder(resp.Body).Decode(&ep)
			resp.Body.Close()
			if err == nil && ep.State == "online" {
				return nil
			}
			last = ep.State
		}
		if err != nil {
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			if p.setup.OmitFailureLogs {
				return fmt.Errorf("calls: endpoint did not come online: %w", ctx.Err())
			}
			return fmt.Errorf("calls: endpoint %s did not come online: %v (last %s)", resource, ctx.Err(), last)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// MusicOnHoldTones make up the music on hold of the test's Asterisk: a
// chord that is no tone of the phone farm's table, so HearsOtherAudio
// accepts it and no phone check takes it for a phone.
var MusicOnHoldTones = []float64{523, 659, 784}

func (p *PBX) devicePassword(id string) string {
	if d, ok := p.devices[id]; ok && d.Password != "" {
		return d.Password
	}
	return "test-only-device-" + id
}

// WaitOnline waits until Asterisk reports the device's endpoint online:
// it has a registration.
func (p *PBX) WaitOnline(ctx context.Context, deviceID string) error {
	return p.waitOnline(ctx, deviceID)
}

// EndpointState is the state Asterisk reports for a device's endpoint:
// "online" while it has a registration, "offline" without.
func (p *PBX) EndpointState(ctx context.Context, deviceID string) (string, error) {
	u := "http://" + p.Asterisk.IP + ":8088/ari/endpoints/PJSIP/" + astconf.DeviceEndpoint(deviceID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(astconf.ARIUser, p.Config.System.ARIPassword)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var ep struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ep); err != nil {
		return "", err
	}
	return ep.State, nil
}

// DevicePassword is the SIP password of a device's endpoint, for tests
// that hand it to a phone another way, such as provisioning or a web
// caller that registers by itself.
func (p *PBX) DevicePassword(id string) string { return p.devicePassword(id) }

// TLSCertificate is the PEM certificate of Asterisk's TLS listener, its own
// authority, for a phone outside the farm that checks the server; nil
// when no device uses TLS.
func (p *PBX) TLSCertificate() []byte {
	if p.tls == nil {
		return nil
	}
	return p.tls.certPEM
}

// TLSConfig is the test certificate's configuration for a phone the test
// makes itself; nil when no device uses TLS.
func (p *PBX) TLSConfig() *tls.Config {
	if p.tls == nil {
		return nil
	}
	return p.tls.config
}

// deviceConfig is a device's endpoint in astconf.
func (p *PBX) deviceConfig(u Extension, d Device) astconf.Device {
	dev := astconf.Device{
		ID: d.ID, Extension: u.Number, DisplayName: u.Name,
		Password: p.devicePassword(d.ID), Transport: astconf.TransportUDP,
		Codecs: []string{"ulaw", "alaw"}, EmergencyRoute: p.deviceRoute(d),
	}
	if d.SRTP {
		dev.Transport, dev.SRTP = astconf.TransportTLS, true
	}
	if len(d.Codecs) > 0 {
		dev.Codecs = nil
		for _, c := range d.Codecs {
			dev.Codecs = append(dev.Codecs, astCodec[c])
		}
	}
	if d.WebRTC {
		// What a browser offers: Opus, which Asterisk transcodes to the
		// phones' G.711 with its Opus module.
		dev.Transport, dev.WebRTC = astconf.TransportWS, true
		dev.Codecs = []string{"opus", "ulaw", "alaw"}
		dev.Video = d.Video
	}
	return dev
}

// astCodec maps the farm's codec names to Asterisk's.
var astCodec = map[phonefarm.Codec]string{phonefarm.PCMU: "ulaw", phonefarm.PCMA: "alaw", phonefarm.G722: "g722", phonefarm.Opus: "opus"}

// phone makes the farm phone of a device.
func (p *PBX) phone(u Extension, d Device) *phonefarm.Phone {
	opts := []phonefarm.PhoneOption{phonefarm.Password(p.devicePassword(d.ID)), phonefarm.DisplayName(u.Name), phonefarm.UserAgent(d.UserAgent)}
	if len(d.Codecs) > 0 {
		opts = append(opts, phonefarm.Codecs(d.Codecs...))
	}
	if d.WebRTC {
		stack, err := farmdtls.New()
		if err != nil {
			p.t.Fatal(err)
		}
		opts = append(opts, phonefarm.Configure(func(c *phonefarm.Config) {
			c.Transport, c.Registrar, c.WebSocketPath = phonefarm.WS, p.Asterisk.IP+":8088", "/ws"
			c.Media, c.DTLS = phonefarm.DTLSSRTP, stack
			if len(d.Codecs) == 0 {
				c.Codecs = []phonefarm.Codec{phonefarm.Opus, phonefarm.PCMU, phonefarm.PCMA}
			}
		}))
	}
	if d.SRTP {
		opts = append(opts, phonefarm.Configure(func(c *phonefarm.Config) {
			c.Transport = phonefarm.TLS
			c.TLSConfig = p.tls.config
			c.Registrar = p.Asterisk.IP + ":5061"
			c.Media = phonefarm.SDESSRTP
		}))
	}
	if d.Configure != nil {
		opts = append(opts, phonefarm.Configure(d.Configure))
	}
	return p.Farm.Phone(astconf.DeviceEndpoint(d.ID), opts...)
}

// config builds the configuration astconf writes.
func (p *PBX) config(ctx context.Context) (astconf.Config, error) {
	s := p.setup
	mods, err := p.Sandbox.ModuleList(ctx)
	if err != nil {
		return astconf.Config{}, err
	}
	cfg := astconf.Defaults()
	cfg.Modules = mods
	cfg.System.ARIPassword = secret()
	if s.FaxSessions {
		cfg.System.AMI = astconf.AMIServer{Port: amiPort, Secret: secret()}
	}
	// The engine runs in the test process, which reaches Asterisk over
	// the sandbox network, not over the loopback address. ARI listens
	// only on the container's address there.
	cfg.System.HTTP.Address = p.ip
	cfg.System.HTTP.AllowPrivateAddress = true
	// The test process's sockets (the web caller's, the guests') reach
	// Asterisk from its address on the sandbox network.
	cfg.System.HTTP.Peers = []string{p.Sandbox.IP + "/32"}
	if s.Outside == BehindNAT {
		cfg.System.RTPPortStart, cfg.System.RTPPortEnd = natRTP[0], natRTP[1]
	}
	cfg.MusicOnHold = []astconf.MusicOnHoldClass{{Name: "default", Directory: "/var/lib/neopbx/moh/default", Sort: "alpha"}}
	seen := map[string]bool{}
	for _, u := range s.Extensions {
		p.Directory.AddExtension(engine.Extension{ID: u.ID, Number: u.Number, Name: u.Name, RingTimeout: u.RingTimeout,
			DepartmentID: u.DepartmentID, OutboundCallerID: u.OutboundCallerID, EmergencyCallerID: u.EmergencyCallerID,
			OutboundCalls: u.OutboundCalls})
		var hint astconf.Hint
		hint.Extension = u.Number
		if s.Presence {
			hint.Department, hint.CustomState, hint.Presence = u.DepartmentID, true, true
		}
		for _, d := range u.Devices {
			if seen[d.ID] {
				return cfg, fmt.Errorf("calls: device %s is there twice", d.ID)
			}
			seen[d.ID] = true
			p.devices[d.ID] = d
			p.Directory.AddDevice(engine.Device{ID: d.ID, ExtensionID: u.ID, Name: u.Name, EmergencyCallerID: d.EmergencyCallerID, Country: d.Country,
				AtSite: d.AtSite, EmergencyDepartment: d.SiteDepartment, SiteEmergencyCallerID: d.SiteEmergencyCallerID,
				Video: d.WebRTC && d.Video})
			ad := p.deviceConfig(u, d)
			if d.Mailbox {
				ad.Mailbox = u.Number + "@" + astconf.MailboxContext
			}
			if s.Presence {
				deps := d.SubscribeDepartments
				if len(deps) == 0 {
					deps = []string{u.DepartmentID}
				}
				ad.SubscribeScope = "s" + d.ID
				cfg.SubscribeScopes = append(cfg.SubscribeScopes, astconf.SubscribeScope{ID: ad.SubscribeScope, Departments: deps})
			}
			cfg.Devices = append(cfg.Devices, ad)
			hint.DeviceIDs = append(hint.DeviceIDs, d.ID)
			if d.SRTP {
				cfg.System.TLS.Enabled = true
				cfg.System.TLSCertFile, cfg.System.TLSKeyFile = TLSCertPath, TLSKeyPath
				// The test's certificate is its own authority.
				cfg.System.TLSCAFile = TLSCertPath
			}
		}
		if len(hint.DeviceIDs) > 0 || hint.CustomState {
			cfg.Hints = append(cfg.Hints, hint)
		}
	}
	if p.Carrier == nil {
		if s.EmergencyCallerID != "" || len(s.Fallback) > 0 {
			return cfg, errors.New("calls: an emergency caller ID and a fallback need the carrier simulator")
		}
		if s.Configure != nil {
			if err := s.Configure(p, &cfg); err != nil {
				return cfg, err
			}
		}
		if err := CheckTrunkHosts(cfg, s.Peers); err != nil {
			return cfg, err
		}
		return cfg, nil
	}
	host := p.Carrier.IP()
	cfg.Trunks = []astconf.Trunk{
		{
			ID: TrunkAddress, Mode: astconf.TrunkAddress, Host: host, Port: 5060,
			Transport: astconf.TransportUDP, Codecs: []string{"alaw", "ulaw"}, SendPAI: true,
		},
		{
			ID: TrunkRegistration, Mode: astconf.TrunkRegister, Host: host, Port: 5060,
			Transport: astconf.TransportUDP, Codecs: []string{"alaw", "ulaw"}, SendPAI: true,
			Username: carriersim.RegistrationUser, Password: p.Carrier.RegistrationPassword(),
			FromUser: carriersim.RegistrationUser, RegistrationSeconds: 120,
		},
	}
	ecid := s.EmergencyCallerID
	if ecid == "" {
		ecid = DefaultEmergencyCallerID
	}
	p.emergencyCallerID = ecid
	cfg.Emergency = astconf.Emergency{Countries: []string{p.country()}, Route: []astconf.EmergencyHop{{TrunkID: TrunkAddress, CallerID: ecid}}}
	cfg.InboundFallback = astconf.InboundFallback{DeviceIDs: s.Fallback, RingSeconds: 30}
	if s.Configure != nil {
		if err := s.Configure(p, &cfg); err != nil {
			return cfg, err
		}
	}
	// The names lead to the simulator (serveNames): the check is for
	// everything else
	check := cfg
	check.Trunks = slices.Clone(cfg.Trunks)
	for i := range check.Trunks {
		if p.Names[check.Trunks[i].Host] != nil {
			check.Trunks[i].Host = host
		}
	}
	if err := CheckTrunkHosts(check, append([]string{host}, s.Peers...)); err != nil {
		return cfg, err
	}
	if len(p.Names) > 0 {
		// As the server does before every apply (pbx.Service), which a test
		// without the engine runs itself
		var names astconf.Names
		names.Look(ctx, p.Lookup(), astconf.Look{Names: astconf.TrunkNames(cfg.Trunks), System: cfg.System, Apply: true, Now: time.Now()})
		cfg, _ = astconf.WithTrunkFamilies(ctx, cfg, names.Lookup(nil), nil, nil, false)
		if !s.NoEngine {
			cfg.Names = names.Records(cfg.System, cfg.Trunks)
		}
	}
	return cfg, nil
}

// deviceRoute is a device's own emergency route: the address-based trunk
// with the device's caller ID, when it has one.
func (p *PBX) deviceRoute(d Device) []astconf.EmergencyHop {
	if d.EmergencyCallerID == "" || p.Carrier == nil {
		return nil
	}
	return []astconf.EmergencyHop{{TrunkID: TrunkAddress, CallerID: d.EmergencyCallerID}}
}

// CheckTrunkHosts makes sure every trunk and every extra address a trunk
// accepts calls from is one of the allowed addresses: the carrier
// simulator in the sandbox. A test configuration that names anything else
// is refused before Asterisk sees it. A trunk with an outbound proxy sends
// every request to the proxy, which must then be an allowed address; its
// registrar may be a SIP domain, but only one under ".invalid", which
// resolves nowhere (RFC 6761).
func CheckTrunkHosts(cfg astconf.Config, allowed []string) error {
	ok := map[string]bool{}
	for _, a := range allowed {
		ip, err := netip.ParseAddr(a)
		if err != nil {
			return fmt.Errorf("calls: allowed trunk address %q is not an IP address", a)
		}
		ok[ip.String()] = true
	}
	for _, tr := range cfg.Trunks {
		if tr.Mode == astconf.TrunkPeer && tr.Host == "" && len(tr.Match) == 0 {
			// The other system registers here: Asterisk sends only to the
			// address it registered from, inside the sandbox.
			continue
		}
		hosts := append([]string{tr.Host}, tr.Match...)
		if tr.OutboundProxy != "" {
			hosts = append([]string{tr.OutboundProxy}, tr.Match...)
			if _, err := netip.ParseAddr(tr.Host); err != nil && !strings.HasSuffix(strings.ToLower(tr.Host), ".invalid") {
				return fmt.Errorf("calls: trunk %s registers at %q, which is no address of the sandbox and no name under .invalid; call tests never reach a real provider", tr.ID, tr.Host)
			}
		}
		if sec := tr.Second; sec != nil {
			// A line's second server (#213), or its proxy, is the
			// simulator too
			hosts = append(hosts, sec.Host)
			if sec.OutboundProxy != "" {
				hosts[len(hosts)-1] = sec.OutboundProxy
			}
		}
		for _, h := range hosts {
			ip, err := netip.ParseAddr(h)
			if err != nil || !ok[ip.String()] {
				return fmt.Errorf("calls: trunk %s points at %q, which is not the carrier simulator; call tests never reach a real provider", tr.ID, h)
			}
		}
	}
	if n := cfg.InboundFallback.Number; n != "" && cfg.InboundFallback.TrunkID == "" {
		return fmt.Errorf("calls: the fallback number %s has no trunk", n)
	}
	return nil
}

// ARI returns the ARI client of the running engine, for tests that set
// device states, presence and mailboxes as the server does. It fails the
// test while the engine is stopped.
func (p *PBX) ARI() *ari.Client {
	p.t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.run == nil {
		p.t.Fatal("calls: the engine is stopped")
	}
	return p.run.client
}

// StartEngine starts the call engine and its ARI connection and waits until
// the engine is connected.
func (p *PBX) StartEngine() {
	p.t.Helper()
	p.mu.Lock()
	if p.run != nil {
		p.mu.Unlock()
		p.t.Fatal("calls: the engine runs already")
	}
	logger := slog.New(slog.NewTextHandler(logWriter{p.trace}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	var web *http.Client
	if p.setup.ARITransport != nil {
		web = &http.Client{Transport: p.setup.ARITransport(http.DefaultTransport)}
	}
	client, err := ari.New(ari.Config{
		HTTPClient: web,
		URL:        p.ariURL,
		Username:   astconf.ARIUser,
		Password:   p.Config.System.ARIPassword,
		Logger:     logger,
		MinBackoff: 100 * time.Millisecond,
		MaxBackoff: 500 * time.Millisecond,
	})
	if err != nil {
		p.mu.Unlock()
		p.t.Fatal(err)
	}
	port := newTracingPort(client, p.trace)
	port.observe = p.setup.Observe
	p.port = port
	var directory engine.Directory = p.Directory
	if p.setup.Resolve != nil {
		directory = resolver{p.Directory, p.setup.Resolve}
	}
	var routing engine.RoutingSource
	if p.routing != nil {
		routing = engine.StaticRouting{R: p.routing}
	}
	var features engine.FeatureSource
	if p.setup.Features != nil {
		features = engine.StaticFeatures{F: *p.setup.Features}
	}
	dests := p.dests
	if dests == nil {
		dests = engine.NewDestinations(p.setup.RingTimeout)
	}
	if p.setup.Extend != nil {
		directory = p.setup.Extend(p, dests, directory)
	}
	cfg := engine.Config{
		Features:     features,
		Routing:      routing,
		Asterisk:     port,
		Recordings:   p.port.Recordings(),
		Directory:    directory,
		Route:        p.setup.Route,
		Journal:      p.Journal,
		Sink:         p.live,
		Logger:       logger,
		RingTimeout:  p.setup.RingTimeout,
		Pickup:       p.setup.Pickup,
		Destinations: dests,
		DialCodes:    p.dialCodes,
		Companions:   p.setup.Companions,
		BridgeDTMF:   p.setup.Companions != nil,
		NewID:        func() string { return fmt.Sprintf("c%d", p.ids.Add(1)) },
	}
	if p.setup.FaxSessions {
		cfg.FaxSessions = p.faxSessions()
	}
	if p.setup.Engine != nil {
		p.setup.Engine(p, &cfg)
	}
	var started func(*engine.Engine)
	if p.setup.RunInEngine != nil {
		started = p.setup.RunInEngine(&cfg)
	}
	eng, err := engine.New(cfg)
	if err != nil {
		p.mu.Unlock()
		p.t.Fatal(err)
	}
	eng.RecallEmergencies(p.emergencies)
	// The mark comes before anything runs: an engine that connects before
	// the test goroutine gets the processor back must not be missed
	// (#190).
	since := p.live.mark()
	ctx, cancel := context.WithCancel(context.Background())
	r := &engineRun{eng: eng, client: client, cancel: cancel, done: make(chan struct{})}
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); _ = client.Run(ctx) }()
	go func() { defer wg.Done(); port.pump(ctx) }()
	go func() {
		defer wg.Done()
		if err := eng.Run(ctx); err != nil {
			p.trace.add("engine stopped: %v", err)
		}
	}()
	go func() { wg.Wait(); close(r.done) }()
	p.run = r
	if started != nil {
		started(eng)
	}
	p.t.Cleanup(func() {
		if twice := port.Twice(); len(twice) > 0 {
			if p.setup.OmitFailureLogs {
				p.t.Errorf("calls: the engine got %d events twice", len(twice))
				return
			}
			p.t.Errorf("calls: the engine got these events twice:\n%s", strings.Join(twice, "\n"))
		}
	})
	p.mu.Unlock()
	p.t.Cleanup(p.StopEngine)

	wctx, wcancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer wcancel()
	if _, err := p.live.wait(wctx, since, func(ev engine.LiveEvent) bool { return ev.Type == engine.LiveAsteriskRestored }); err != nil {
		p.t.Fatalf("calls: the engine did not connect to Asterisk: %v", err)
	}
}

// StopEngine stops the call engine and closes its ARI connection, as when
// the server stops. Calls that are up stay up in Asterisk; new calls take
// the failsafe. It waits until Asterisk has closed the application's
// WebSocket session.
func (p *PBX) StopEngine() {
	p.mu.Lock()
	r := p.run
	p.run = nil
	p.mu.Unlock()
	if r == nil {
		return
	}
	// As the server keeps it in its database (pbx.KeptDevices)
	mctx, mcancel := context.WithTimeout(context.Background(), 5*time.Second)
	remembered, err := r.eng.EmergencyMemory(mctx)
	mcancel()
	if err == nil {
		p.mu.Lock()
		p.emergencies = remembered
		p.mu.Unlock()
	}
	r.cancel()
	<-r.done
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := p.waitNoSession(ctx); err != nil {
		p.t.Error(err)
	}
}

// hasApp reports whether the output of "ari show websocket sessions" has a
// session for the application. After the session closes, Asterisk keeps
// the application registered but inactive while it has subscriptions (the
// engine subscribes to endpoint:PJSIP), and Stasis() refuses new calls.
func hasApp(out string) bool {
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) >= 5 && f[1] == "inbound" {
			for _, app := range strings.Split(f[len(f)-1], ",") {
				if app == asterisk.AppName {
					return true
				}
			}
		}
	}
	return false
}

// Engine returns the running engine, or nil.
func (p *PBX) Engine() *engine.Engine {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.run == nil {
		return nil
	}
	return p.run.eng
}

// CutAsterisk breaks the engine's connection to Asterisk: open connections
// close and new ones are refused until RestoreAsterisk. Asterisk and the
// calls in it go on. It returns when the engine has noticed and Asterisk
// has closed the application's session, so new calls take the failsafe.
func (p *PBX) CutAsterisk() {
	p.t.Helper()
	since := p.live.mark()
	p.proxy.Cut()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := p.live.wait(ctx, since, func(ev engine.LiveEvent) bool { return ev.Type == engine.LiveAsteriskLost }); err != nil {
		p.t.Fatalf("calls: the engine did not notice the cut: %v", err)
	}
	if err := p.waitNoSession(ctx); err != nil {
		p.t.Fatal(err)
	}
}

// RestoreAsterisk lets the engine connect again and returns when it has.
func (p *PBX) RestoreAsterisk() {
	p.t.Helper()
	since := p.live.mark()
	p.proxy.Restore()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := p.live.wait(ctx, since, func(ev engine.LiveEvent) bool { return ev.Type == engine.LiveAsteriskRestored }); err != nil {
		p.t.Fatalf("calls: the engine did not connect again: %v", err)
	}
}

// waitNoSession waits until Asterisk has no WebSocket session for the
// application.
func (p *PBX) waitNoSession(ctx context.Context) error {
	for {
		out, err := p.Asterisk.CLI(ctx, "ari show websocket sessions")
		if err == nil && !hasApp(out) {
			return nil
		}
		select {
		case <-ctx.Done():
			if running, state := p.Asterisk.State(context.Background()); !running {
				return fmt.Errorf("calls: Asterisk stopped during the test: %s", state)
			}
			return fmt.Errorf("calls: Asterisk still has a WebSocket session for the application: %v %q", err, out)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Reconfigure changes the configuration the way the server does: change
// the model, render it, and let astconf.Apply write the changed files and
// reload the modules that read them. The files reach the container before
// each reload.
func (p *PBX) Reconfigure(ctx context.Context, change func(*astconf.Config)) (astconf.Result, error) {
	change(&p.Config)
	files, err := astconf.Render(p.Config)
	if err != nil {
		return astconf.Result{}, err
	}
	return astconf.Apply(ctx, p.confDir, files, containerReloader{p}, astconf.Options{})
}

// containerReloader copies the configuration folder into the container
// and reloads a module through Asterisk's console.
type containerReloader struct{ p *PBX }

func (r containerReloader) ReloadModule(ctx context.Context, name string) error {
	files, err := readTree(r.p.confDir)
	if err != nil {
		return err
	}
	if err := r.p.Asterisk.Put(ctx, sandbox.Upload{Dir: sandbox.ConfigDir, Files: files}); err != nil {
		return err
	}
	out, err := r.p.Asterisk.CLI(ctx, "module reload "+name)
	if err != nil {
		return err
	}
	if !strings.Contains(out, "reloaded") {
		return fmt.Errorf("calls: module reload %s: %s", name, strings.TrimSpace(out))
	}
	return nil
}

// readTree reads every file below dir by its slash-separated relative path.
func readTree(dir string) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = b
		return nil
	})
	return out, err
}

// AddDevice gives an extension of the setup another device while the system
// runs: the directory learns it, astconf writes its endpoint and Asterisk
// reloads PJSIP, and its phone registers unless the device is Offline.
func (p *PBX) AddDevice(ctx context.Context, extensionID string, d Device) *phonefarm.Phone {
	p.t.Helper()
	u, err := p.Directory.Extension(ctx, extensionID)
	if err != nil {
		p.t.Fatalf("calls: no extension %q", extensionID)
	}
	if _, ok := p.devices[d.ID]; ok {
		p.t.Fatalf("calls: device %s is there already", d.ID)
	}
	p.devices[d.ID] = d
	p.Directory.AddDevice(engine.Device{ID: d.ID, ExtensionID: u.ID, Name: u.Name})
	if _, err := p.Reconfigure(ctx, func(c *astconf.Config) {
		c.Devices = append(c.Devices, p.deviceConfig(Extension{ID: u.ID, Number: u.Number, Name: u.Name}, d))
	}); err != nil {
		p.t.Fatalf("calls: add device %s: %v", d.ID, err)
	}
	ph := p.phone(Extension{ID: u.ID, Number: u.Number, Name: u.Name}, d)
	p.phones[d.ID] = ph
	if !d.Offline {
		if err := ph.Register(ctx); err != nil {
			p.t.Fatalf("register %s: %v", d.ID, err)
		}
		if err := p.waitOnline(ctx, d.ID); err != nil {
			p.t.Fatal(err)
		}
	}
	return ph
}

// WaitEvent waits until the engine has got an Asterisk event that match
// accepts, since the engine started.
func (p *PBX) WaitEvent(ctx context.Context, match func(asterisk.Event) bool) (asterisk.Event, error) {
	p.mu.Lock()
	port := p.port
	p.mu.Unlock()
	if port == nil {
		return nil, errors.New("calls: the engine never ran")
	}
	return port.wait(ctx, match)
}

// Phone returns the phone of a device.
func (p *PBX) Phone(deviceID string) *phonefarm.Phone {
	p.t.Helper()
	ph, ok := p.phones[deviceID]
	if !ok {
		p.t.Fatalf("calls: no device %q", deviceID)
	}
	return ph
}

// Context returns a context for phone steps; it ends after Setup's
// PhoneTimeout or with the test.
func (p *PBX) Context() context.Context { return p.Farm.Context() }

// WaitRegistered waits for the carrier simulator's registration trunk to
// register with its own timeout budget, then returns a fresh context for
// the call. Asterisk waits 1 to 10 seconds before its first REGISTER,
// which would otherwise eat most of a call's 15-second budget.
func (p *PBX) WaitRegistered() context.Context {
	p.t.Helper()
	if p.Carrier == nil {
		p.t.Fatal("calls: WaitRegistered needs the carrier simulator")
	}
	if err := p.Carrier.WaitRegistered(p.Context(), carriersim.RegistrationUser); err != nil {
		p.t.Fatal(err)
	}
	return p.Context()
}

// Live returns the live events the engine published so far.
func (p *PBX) Live() []engine.LiveEvent { return p.live.all() }

// WaitEnded waits until the call with the id (c1, c2, ... in the order
// calls start) has ended and the engine has let go of it, and returns its
// journal record.
func (p *PBX) WaitEnded(ctx context.Context, id string) (engine.CallRecord, error) {
	for {
		rec, ok := p.Journal.Get(id)
		if ok && rec.Ended() {
			if eng := p.Engine(); eng != nil {
				calls, err := eng.Calls(ctx)
				if err == nil && !hasCall(calls, id) {
					return rec, nil
				}
			} else {
				return rec, nil
			}
		}
		select {
		case <-ctx.Done():
			return rec, fmt.Errorf("calls: call %s did not end: %w (record %s)", id, ctx.Err(), recordJSON(rec))
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func hasCall(calls []engine.CallSnapshot, id string) bool {
	for _, c := range calls {
		if c.ID == id {
			return true
		}
	}
	return false
}

// WaitRecord waits until the journal record of a call satisfies cond.
func (p *PBX) WaitRecord(ctx context.Context, id string, cond func(engine.CallRecord) bool) (engine.CallRecord, error) {
	for {
		rec, ok := p.Journal.Get(id)
		if ok && cond(rec) {
			return rec, nil
		}
		select {
		case <-ctx.Done():
			return rec, fmt.Errorf("calls: record of %s: %w (record %s)", id, ctx.Err(), recordJSON(rec))
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// AssertIdle checks that nothing of the test's calls is left: the engine
// holds no call, leg, bridge, media or timer, and Asterisk has no channel
// and no bridge.
func (p *PBX) AssertIdle(ctx context.Context) {
	p.t.Helper()
	var last string
	for {
		now := p.leftovers(ctx)
		if now == "" {
			return
		}
		if last == "" || ctx.Err() == nil {
			last = now // not that the time ran out while it was asked
		}
		select {
		case <-ctx.Done():
			// On a busy machine one look takes seconds, so the last one may be
			// from right after the hang-up (#2964): what is left is there still
			again, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if now = p.leftovers(again); now == "" {
				return
			} else if again.Err() == nil {
				last = now
			}
			if p.setup.OmitFailureLogs {
				p.t.Error("calls: phone system did not become idle")
				return
			}
			p.t.Errorf("calls: left over: %s", last)
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Leftovers says what the engine or Asterisk still holds: calls, legs,
// channels and bridges; "" when nothing.
func (p *PBX) Leftovers(ctx context.Context) string { return p.leftovers(ctx) }

func (p *PBX) leftovers(ctx context.Context) string {
	var parts []string
	if eng := p.Engine(); eng != nil {
		st, err := eng.Stats(ctx)
		if err != nil {
			return "engine: " + err.Error()
		}
		if st != (engine.Stats{}) {
			parts = append(parts, fmt.Sprintf("engine %+v", st))
		}
	}
	out, err := p.Asterisk.CLI(ctx, "core show channels count")
	if err != nil {
		return err.Error()
	}
	if !strings.Contains(out, "0 active channels") {
		names, err := p.Asterisk.CLI(ctx, "core show channels concise")
		if err != nil {
			return err.Error()
		}
		parts = append(parts, "Asterisk: "+strings.Join(strings.Fields(out), " ")+": "+strings.Join(strings.Fields(names), " | "))
	}
	br, err := p.Asterisk.CLI(ctx, "bridge show all")
	if err != nil {
		return err.Error()
	}
	var bridges []string
	for _, l := range strings.Split(br, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "Bridge-ID") {
			bridges = append(bridges, l)
		}
	}
	if len(bridges) > 0 {
		parts = append(parts, "bridges: "+strings.Join(bridges, " | "))
	}
	return strings.Join(parts, "; ")
}

// report prints what a failed test needs: the engine's events and log,
// the call records and the live events.
func (p *PBX) report() {
	if !p.t.Failed() || p.setup.OmitFailureLogs {
		return
	}
	var b strings.Builder
	b.WriteString("engine events and log:\n")
	b.WriteString(p.trace.String())
	b.WriteString("call records:\n")
	for _, r := range p.Journal.All() {
		b.WriteString(recordJSON(r))
		b.WriteString("\n")
	}
	b.WriteString("live events:\n")
	for _, ev := range p.live.all() {
		id := ""
		if ev.Call != nil {
			id = ev.Call.ID + " " + string(ev.Call.State)
		}
		fmt.Fprintf(&b, "%s %s %s\n", engine.FormatTime(ev.At), ev.Type, id)
	}
	if p.Carrier != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		recs, err := p.Carrier.Records(ctx)
		cancel()
		b.WriteString("carrier simulator records:\n")
		if err != nil {
			fmt.Fprintf(&b, "%v\n", err)
		}
		for _, r := range recs {
			fmt.Fprintf(&b, "%+v\n", r)
		}
	}
	p.t.Log(b.String())
}

func recordJSON(r engine.CallRecord) string {
	b, err := json.Marshal(r)
	if err != nil {
		return err.Error()
	}
	return string(b)
}

// Leg returns the leg record of a device in a call record.
func Leg(rec engine.CallRecord, deviceID string) (engine.LegRecord, bool) {
	for _, l := range rec.Legs {
		if l.DeviceID == deviceID && l.Role == engine.RoleCallee {
			return l, true
		}
	}
	return engine.LegRecord{}, false
}

// Devices returns the ids of the devices of the setup, sorted.
func (p *PBX) Devices() []string {
	out := make([]string, 0, len(p.devices))
	for id := range p.devices {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// SimRouting is the engine's routing for the carrier simulator: its
// address-based trunk "addr" (the emergency trunk) and its registration
// trunk "reg", both sending the caller's number in E.164 in From and
// P-Asserted-Identity and receiving dialled numbers in the national form;
// one outbound rule that tries addr, then reg; the simulator's numbers
// AddressDID(1) and RegistrationDID(1) as DIDs of department "d1" for the
// extensions dids names (by DID number). The emergency caller ID is the
// setup's.
func SimRouting(p *PBX, dids map[string]string) *engine.Routing {
	plan, err := numbering.Get(p.country())
	if err != nil {
		p.t.Fatal(err)
	}
	trunk := func(id, main string) engine.Trunk {
		return engine.Trunk{ID: id, Name: id, Enabled: true, Inbound: true, Outbound: true, MainNumber: main,
			Numbers: []string{main}, Domain: p.Carrier.IP(), NetworkHeader: "pai", CallerIDFormat: numbering.FormatE164,
			DialFormat: numbering.FormatNational, InboundFormat: numbering.FormatE164, InboundSource: "request_uri"}
	}
	r := &engine.Routing{
		Plan: plan,
		Trunks: map[string]engine.Trunk{
			TrunkAddress:      trunk(TrunkAddress, carriersim.AddressDID(1)),
			TrunkRegistration: trunk(TrunkRegistration, carriersim.RegistrationDID(1)),
		},
		DIDs:      map[string]engine.DID{},
		Outbound:  []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{TrunkAddress, TrunkRegistration}}},
		Emergency: engine.EmergencyRoute{TrunkID: TrunkAddress, CallerID: p.emergencyCallerID},
	}
	for number, user := range dids {
		trunkID := TrunkAddress
		if carriersim.IsRegistrationDID(number) {
			trunkID = TrunkRegistration
		}
		r.DIDs[number] = engine.DID{Number: number, TrunkID: trunkID, DepartmentID: "d1",
			Destination: engine.Ref{Kind: engine.DestinationExtension, ID: user}}
	}
	return r
}
