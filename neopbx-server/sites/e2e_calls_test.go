//go:build calls

package sites

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	link "github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc/gateway"
)

// With the tag "calls" the package's tests run in the sandbox (package
// calls/sandbox), and the test below carries real calls through a
// gateway to NeoPBX's Asterisk:
//
//	go test -tags calls ./sites/
func TestMain(m *testing.M) { os.Exit(sandbox.Main(m)) }

// The office network is the test process's loopback range: the gateway
// on 127.0.0.2 and the office phones on 127.0.0.3. Asterisk runs in its
// own container and cannot reach either: like a NAT that lets only
// outbound connections through, the only way between them is the tunnel
// the gateway opens to the server's end, which runs in the test process
// on the sandbox network next to Asterisk.
var (
	officeGateway = netip.MustParseAddr("127.0.0.2")
	officePhones  = "127.0.0.3"
)

// serveGateways is the server's end that gateways dial: the pairing
// route and the WebSocket over HTTPS, unless noSockets is set, and QUIC on a UDP port.
func serveGateways(t *testing.T, svc *Service, noSockets *atomic.Bool) (url, pin string) {
	t.Helper()
	cert, leaf, _ := testCert(t, "pbx.test", false, nil, nil)
	pin = sbc.PinOf(leaf)
	serverTLS := &tls.Config{Certificates: []tls.Certificate{cert}}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	addr, err := svc.ListenQUIC(ctx, "127.0.0.1:0", serverTLS)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetTunnelPort(addr.(*net.UDPAddr).Port)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/auth/state", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"csrf_token": "t0k"}})
	})
	mux.HandleFunc("POST "+sbc.PairPath, func(w http.ResponseWriter, r *http.Request) {
		var req sbc.PairRequest
		json.NewDecoder(r.Body).Decode(&req)
		a, _, err := svc.Pair(r.Context(), req, r.RemoteAddr)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "no", "code": "site_code_invalid"})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": a})
	})
	mux.HandleFunc("GET "+sbc.SocketPath, func(w http.ResponseWriter, r *http.Request) {
		if noSockets.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		svc.Serve(ctx, sbc.AcceptWSLink(sbc.NewWebSocketConn(c, nil)))
	})
	srv := httptest.NewUnstartedServer(mux)
	srv.TLS = serverTLS
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL, pin
}

// TestCallsThroughTheGatewayCarryAudioBothWays registers two office
// phones through the gateway, calls between an office phone and a phone
// at the server and between the two office phones with audio checked by
// frequency both ways, cuts the tunnel and calls the office again once it
// is back, and shows that an office phone that speaks for a device of
// another site never reaches Asterisk.
func TestCallsThroughTheGatewayCarryAudioBothWays(t *testing.T) {
	t.Parallel()
	callsThroughTheGateway(t, phonefarm.UDP, "quic")
}

// TestCallsThroughTheGatewayOverTCP is the same for phones set to TCP, with
// a tunnel over TLS on the console's port, as behind a firewall that lets
// no UDP out (#637).
func TestCallsThroughTheGatewayOverTCP(t *testing.T) {
	t.Parallel()
	callsThroughTheGateway(t, phonefarm.TCP, "websocket")
}

func callsThroughTheGateway(t *testing.T, transport phonefarm.Transport, tunnel string) {
	f := newFixture(t, storetest.Migrated(t))
	anna := f.device("201", calling.DeviceDeskPhone, f.dept)  // office
	ben := f.device("202", calling.DeviceDeskPhone, f.dept)   // office
	clara := f.device("203", calling.DeviceDeskPhone, f.dept) // at the server
	dora := f.device("204", calling.DeviceDeskPhone, f.dept)  // of another site
	office := f.site("Hamburg office", nil)
	other := f.site("Munich branch", nil)
	if err := f.setDevices(office, anna, ben); err != nil {
		t.Fatal(err)
	}
	if err := f.setDevices(other, dora); err != nil {
		t.Fatal(err)
	}
	id := func(v int64) string { return strconv.FormatInt(v, 10) }
	ext := func(number, name string, dev int64, offline bool) calls.Extension {
		return calls.Extension{ID: "e" + number, Number: number, Name: name, Devices: []calls.Device{{ID: id(dev), Offline: offline}}}
	}
	var asteriskPort asterisk.Port
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			ext("201", "Anna", anna, true), ext("202", "Ben", ben, true),
			ext("203", "Clara", clara, false), ext("204", "Dora", dora, true),
		},
		// The sites part, as the server runs it: the office's devices are
		// phones behind NAT on UDP.
		RunInEngine: func(cfg *engine.Config) func(*engine.Engine) {
			asteriskPort = cfg.Asterisk
			return func(*engine.Engine) {}
		},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			a, err := Assignments(context.Background(), f.db)
			if err != nil {
				return err
			}
			ApplyToDevices(cfg.Devices, a)
			return nil
		},
	})
	ctx := pbx.Context()

	// The server's end, next to Asterisk on the sandbox network.
	own := netip.MustParseAddr(pbx.Sandbox.IP)
	astIP := netip.MustParseAddr(pbx.Asterisk.IP)
	var endedInvite atomic.Uint64
	svc := New(Options{DB: f.db, Asterisk: netip.AddrPortFrom(astIP, 5060), AsteriskMedia: astIP,
		Bind: func(int64) netip.Addr { return own }, Secrets: plainSecrets{},
		HangUp: func(ctx context.Context, device, callID string, seq uint64) error {
			endedInvite.Store(seq)
			return link.HangUpDeviceCall(ctx, asteriskPort, device, callID, seq)
		}})
	var noSockets atomic.Bool
	url, pin := serveGateways(t, svc, &noSockets)
	var lan *wire
	if tunnel == "websocket" {
		svc.SetTunnelPort(0) // QUIC is off
	} else {
		lan = newWire(t, svc.TunnelPort())
		svc.SetTunnelPort(lan.port())
	}
	svc.o.Pins = func() []string { return []string{pin} }

	// The office: the gateway pairs with a code and starts.
	sipPort := freePort(t, officeGateway.String())
	office.Settings = sbc.Settings{SIPPort: sipPort, MediaPorts: map[string]string{"quic": "42000-42199", "websocket": "42200-42399"}[tunnel]}
	if err := f.tx(func(tx *store.Tx) error { _, err := Update(f.ctx, tx, office); return err }); err != nil {
		t.Fatal(err)
	}
	var code string
	if err := f.tx(func(tx *store.Tx) error {
		var err error
		code, _, err = NewCode(f.ctx, tx, office.ID, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	state, err := gateway.Pair(ctx, gateway.PairOptions{Server: url, Code: code, Pin: "sha256:" + pin, Version: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "state")
	if err := gateway.SaveState(dir, state); err != nil {
		t.Fatal(err)
	}
	gw := &gateway.Gateway{Dir: dir, LAN: officeGateway, Bind: officeGateway, Version: "0.0.1", NoPnP: true,
		QUICTimeout: 2 * time.Second, Backoff: 100 * time.Millisecond}
	gctx, gcancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := gw.Run(gctx); err != nil {
			t.Errorf("the gateway stopped: %v", err)
		}
	}()
	t.Cleanup(func() { gcancel(); <-done })
	waitFor(t, "the gateway is connected", func() bool { return svc.State(office.ID).Connected && gw.Status().Connected })
	if got := gw.Status().Transport; got != tunnel {
		t.Fatalf("the tunnel runs over %s, want %s", got, tunnel)
	}

	// The office phones register at the gateway, never at Asterisk.
	farm := phonefarm.New(t, phonefarm.WithRegistrar(netip.AddrPortFrom(officeGateway, uint16(sipPort)).String()),
		phonefarm.WithIP(officePhones))
	phone := func(dev int64, name string, tone float64) *phonefarm.Phone {
		return farm.Phone(astconf.DeviceEndpoint(id(dev)), phonefarm.Password(pbx.DevicePassword(id(dev))),
			phonefarm.DisplayName(name), phonefarm.Tone(tone), phonefarm.UserAgent("Yealink SIP-T54W"),
			func(c *phonefarm.Config) { c.Transport = transport })
	}
	// Tones the server's farm does not hand out to its four phones
	annaPhone := phone(anna, "Anna", phonefarm.Tones[5])
	benPhone := phone(ben, "Ben", phonefarm.Tones[6])
	for _, p := range []*phonefarm.Phone{annaPhone, benPhone} {
		if err := p.Register(ctx); err != nil {
			t.Fatalf("register through the gateway: %v", err)
		}
	}
	must(t, pbx.WaitOnline(ctx, id(anna)))
	must(t, pbx.WaitOnline(ctx, id(ben)))
	claraPhone := pbx.Phone(id(clara))

	// call places a call and checks the audio both ways and the end.
	call := func(name string, from, to *phonefarm.Phone, number, callID string) {
		t.Helper()
		ctx := pbx.Context()
		out, err := from.Dial(ctx, number)
		if err != nil {
			t.Fatalf("%s: dial: %v", name, err)
		}
		in, err := to.WaitCall(ctx)
		if err != nil {
			t.Fatalf("%s: ring: %v", name, err)
		}
		must(t, in.Answer(ctx))
		must(t, out.HearsOnly(ctx, to.Tone()))
		must(t, in.HearsOnly(ctx, from.Tone()))
		must(t, out.Hangup(ctx))
		must(t, in.WaitEnded(ctx))
		if _, err := pbx.WaitEnded(ctx, callID); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	call("office to the server", annaPhone, claraPhone, "203", "c1")
	call("the server to the office", claraPhone, benPhone, "202", "c2")
	call("office to office", annaPhone, benPhone, "202", "c3")

	// The tunnel breaks and comes back: the phones' contacts in Asterisk
	// stay valid, and a call to the office goes through again.
	svc.mu.Lock()
	sc := svc.live[office.ID]
	svc.mu.Unlock()
	before := gw.Status().Reconnects
	sc.current().Close("cut")
	waitFor(t, "the gateway reconnected", func() bool {
		return gw.Status().Reconnects > before && svc.State(office.ID).Connected && gw.Status().Connected
	})
	call("after the tunnel came back", claraPhone, annaPhone, "201", "c4")

	if lan != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		// The line goes right after Asterisk got a call, so the phone hears nothing of
		// it and then a 503, while Clara has answered. Once the line is back the call ends
		// at once, not when Asterisk gives up waiting for the phone (#3215).
		noSockets.Store(true) // the gateway would go that way
		lan.set(func(w *wire) { w.delay = time.Second })
		dialled := make(chan error, 1)
		go func() {
			out, err := annaPhone.Dial(ctx, "203")
			if err == nil {
				var code int
				if code, err = out.WaitFailed(ctx); err == nil && code != 503 {
					err = fmt.Errorf("the phone heard %d", code)
				}
			}
			dialled <- err
		}()
		in, err := claraPhone.WaitCall(ctx)
		must(t, err)
		lan.set(func(w *wire) { w.cut = true })
		must(t, in.Answer(ctx))
		must(t, <-dialled)
		lan.set(func(w *wire) { w.cut, w.delay = false, 0 })
		// The old tunnel may come back to life, which takes a few seconds: the line is back
		// once a phone gets through
		waitFor(t, "a phone gets through again", func() bool {
			c, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			return benPhone.Register(c) == nil
		})
		back := time.Now()
		must(t, in.WaitEnded(ctx))
		if took := time.Since(back); took > 5*time.Second {
			t.Errorf("Clara had the refused call for %s after the line was back", took)
		}
		// Asterisk asked for the password, so the call is the one of the phone's second INVITE
		if seq := endedInvite.Load(); seq != 2 {
			t.Errorf("the server ended the call of the INVITE %d, want 2", seq)
		}
		_, err = pbx.WaitEnded(ctx, "c5")
		must(t, err)
	}
	ctx = pbx.Context() // the time of the one before is over

	// A phone in the office that speaks for the other site's device is
	// refused by the server's end; Asterisk never sees it.
	intruder := phone(dora, "Dora", phonefarm.Tones[7])
	if err := intruder.Register(ctx); err == nil {
		t.Fatal("a device of another site registered through the gateway")
	}
	if st, err := pbx.EndpointState(ctx, id(dora)); err != nil || st == "online" {
		t.Fatalf("the other site's device is %q in Asterisk (%v)", st, err)
	}
	if l := svc.State(office.ID); l.Refusals == 0 || l.LastRefusal == nil || l.LastRefusal.Reason != "device_not_of_site" {
		t.Fatalf("the refusal was not noted: %+v", l)
	}
	pbx.AssertIdle(ctx)

	// The server goes away. An office phone still registers, and its call to the
	// emergency services goes out over the site's own line, here another phone of
	// the farm that asks nobody; an ordinary call fails at once (#2868).
	line := farm.Phone("line", phonefarm.Tone(phonefarm.Tones[4]))
	at := netip.MustParseAddrPort(line.Addr())
	if err := f.tx(func(tx *store.Tx) error {
		return SaveLine(f.ctx, tx, svc.o.Secrets, office, LineInput{Address: at.Addr().String(), Port: int(at.Port())})
	}); err != nil {
		t.Fatal(err)
	}
	svc.Push(f.ctx, office.ID)
	waitFor(t, "the line is there", func() bool { return svc.LineStatus(office.ID).State == sbc.LineOK })
	svc.Stop()
	waitFor(t, "the server is away", func() bool { return !gw.Status().Connected })
	must(t, annaPhone.Register(ctx))
	out, err := annaPhone.Dial(ctx, "112")
	must(t, err)
	in, err := line.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, line.Tone()))
	must(t, in.HearsOnly(ctx, annaPhone.Tone()))
	must(t, out.Hold(ctx))
	must(t, out.Resume(ctx))
	must(t, in.HearsOnly(ctx, annaPhone.Tone()))
	time.Sleep(2 * time.Second) // the time calls wait for a new tunnel
	ordinary, err := benPhone.Dial(ctx, "203")
	must(t, err)
	if code, err := ordinary.WaitFailed(ctx); err != nil || code != 503 {
		t.Errorf("an ordinary call hears %d, %v", code, err)
	}
	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
