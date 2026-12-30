package sites

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc/gateway"
)

func testCert(t *testing.T, cn string, isCA bool, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (tls.Certificate, *x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn}, DNSNames: []string{cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: isCA, BasicConstraintsValid: true,
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	if parent == nil {
		parent, parentKey = tmpl, key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, leaf, key
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// stack is a server's end of the tunnel with its pairing route, the
// WebSocket and QUIC, a fake Asterisk, and a phone's provisioning server
// that answers with what it saw.
type stack struct {
	*fixture
	svc       *Service
	asterisk  *net.UDPConn
	https     *httptest.Server
	serverPin string
	serverCrt *x509.Certificate
	cert      tls.Certificate
	quicPort  int
	down      context.CancelFunc // ends the QUIC port and the sockets
	noSockets atomic.Bool        // the WebSocket gets nowhere
	grace     time.Duration
	check     func(context.Context, []string)
	calls     func(context.Context, func(string) bool) ([]LiveCall, error)
	hangUp    func(ctx context.Context, device, callID string, seq uint64) error
	called    calledLine
	broken    atomic.Bool // passwords cannot be opened
}

func newStack(t *testing.T, quic bool) *stack {
	t.Helper()
	r := newRelay(t)
	st := &stack{fixture: r.fixture, asterisk: r.asterisk}
	cert, leaf, _ := testCert(t, "pbx.test", false, nil, nil)
	st.cert, st.serverPin, st.serverCrt = cert, sbc.PinOf(leaf), leaf
	st.start(t, "127.0.0.1:0", 0)
	if quic {
		st.svc.SetTunnelPort(st.quicPort)
	} else {
		// A UDP port nobody answers on: the gateway falls back.
		dead, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		st.svc.SetTunnelPort(dead.LocalAddr().(*net.UDPAddr).Port)
		dead.Close()
	}
	return st
}

// start runs the server's end with its HTTPS port at addr and QUIC on udp. A
// test starts it again, as a server does that restarts.
func (st *stack) start(t *testing.T, addr string, udp int) {
	t.Helper()
	cert, serverTLS := st.cert, &tls.Config{Certificates: []tls.Certificate{st.cert}}
	lo := netip.MustParseAddr("127.0.0.1")
	row, _, err := st.db.GetConfig(st.ctx, KeyPorts)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(Options{Secrets: plainSecrets{broken: &st.broken}, LineCalled: st.called.note, Grace: st.grace, Ports: row, Check: st.check, Calls: st.calls, HangUp: st.hangUp, DB: st.db, Asterisk: st.asterisk.LocalAddr().(*net.UDPAddr).AddrPort(), Bind: func(int64) netip.Addr { return lo },
		Pins: func() []string { return []string{st.serverPin} }, ResetKey: []byte("test-only reset key"),
		Provisioning: func(kind byte, c net.Conn) {
			// The phones' listener: TLS with the server's certificate,
			// asking for the phone's certificate.
			tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequestClientCert})
			defer tc.Close()
			req, err := http.ReadRequest(bufio.NewReader(tc))
			if err != nil {
				return
			}
			peer := ""
			if cs := tc.ConnectionState(); len(cs.PeerCertificates) > 0 {
				peer = cs.PeerCertificates[0].Subject.CommonName
			}
			body := fmt.Sprintf("%s %s %s", req.URL.Path, c.RemoteAddr(), peer)
			fmt.Fprintf(tc, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
		}})
	st.svc = svc
	ctx, cancel := context.WithCancel(context.Background())
	st.down = cancel
	t.Cleanup(cancel)
	at, err := svc.ListenQUIC(ctx, fmt.Sprintf("127.0.0.1:%d", udp), serverTLS)
	if err != nil {
		t.Fatal(err)
	}
	st.quicPort = at.(*net.UDPAddr).Port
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
		if st.noSockets.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		svc.Serve(ctx, sbc.AcceptWSLink(sbc.NewWebSocketConn(c, nil)))
	})
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	st.https = httptest.NewUnstartedServer(mux)
	st.https.Listener.Close()
	st.https.Listener = ln
	st.https.TLS = serverTLS
	st.https.StartTLS()
	t.Cleanup(st.https.Close)
}

// freePorts finds n free TCP and UDP ports on an address.
func freePort(t *testing.T, ip string) int {
	t.Helper()
	for range 50 {
		u, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(ip)})
		if err != nil {
			t.Fatal(err)
		}
		p := u.LocalAddr().(*net.UDPAddr).Port
		tc, err := net.Listen("tcp", net.JoinHostPort(ip, fmt.Sprint(p)))
		u.Close()
		if err == nil {
			tc.Close()
			return p
		}
	}
	t.Fatal("no free port")
	return 0
}

// office is a site with two phones' devices, paired with a running
// gateway.
type office struct {
	site      Site
	gw        *gateway.Gateway
	dir       string
	sipPort   int
	provPort  int
	mine      int64
	foreign   int64
	stop      context.CancelFunc
	gatewayIP netip.Addr
	forgets   time.Duration // ForgetAfter
}

var offices atomic.Int32

func (st *stack) office(t *testing.T) *office {
	t.Helper()
	// Each office on an address of its own, so tests with one run side by side
	o := &office{gatewayIP: netip.AddrFrom4([4]byte{127, 0, 1, byte(1 + offices.Add(1))})}
	o.sipPort, o.provPort = freePort(t, o.gatewayIP.String()), freePort(t, o.gatewayIP.String())
	site := st.site("Hamburg office", nil)
	site.Settings = sbc.Settings{SIPPort: o.sipPort, ProvisioningPort: o.provPort, MediaPorts: "42000-42099"}
	if err := st.tx(func(tx *store.Tx) error { _, err := Update(st.ctx, tx, site); return err }); err != nil {
		t.Fatal(err)
	}
	o.mine = st.device("201", calling.DeviceDeskPhone, st.dept)
	other := st.site("Munich branch", nil)
	o.foreign = st.device("301", calling.DeviceDeskPhone, st.dept)
	if err := st.setDevices(site, o.mine); err != nil {
		t.Fatal(err)
	}
	if err := st.setDevices(other, o.foreign); err != nil {
		t.Fatal(err)
	}
	var code string
	if err := st.tx(func(tx *store.Tx) error {
		var err error
		code, _, err = NewCode(st.ctx, tx, site.ID, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	o.dir = filepath.Join(t.TempDir(), "state")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Without the pin, the self-signed certificate is refused.
	if _, err := gateway.Pair(ctx, gateway.PairOptions{Server: st.https.URL, Code: code}); err == nil {
		t.Fatal("paired with a server it cannot trust")
	}
	state, err := gateway.Pair(ctx, gateway.PairOptions{Server: st.https.URL, Code: code, Pin: "sha256:" + st.serverPin, Version: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := gateway.SaveState(o.dir, state); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(o.dir, gateway.StateFile))
	dinfo, _ := os.Stat(o.dir)
	if info.Mode().Perm() != 0o600 || dinfo.Mode().Perm() != 0o700 {
		t.Fatalf("state %o in a folder of %o", info.Mode().Perm(), dinfo.Mode().Perm())
	}
	o.site = site
	o.restart(t)
	waitFor(t, "the gateway is connected", func() bool { return st.svc.State(site.ID).Connected && o.gw.Status().Connected })
	return o
}

// restart starts the office's gateway, anew after stop.
func (o *office) restart(t *testing.T) {
	t.Helper()
	o.gw = &gateway.Gateway{Dir: o.dir, LAN: o.gatewayIP, Bind: o.gatewayIP, Version: "0.0.1", NoPnP: true,
		QUICTimeout: time.Second, Backoff: 50 * time.Millisecond, ForgetAfter: o.forgets}
	gctx, gcancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	o.stop = func() { gcancel(); <-done }
	gw := o.gw
	go func() {
		defer close(done)
		if err := gw.Run(gctx); err != nil {
			t.Errorf("the gateway stopped: %v", err)
		}
	}()
	t.Cleanup(o.stop)
}

// phone is a UDP socket on 127.0.0.3 that speaks to the gateway.
type phone struct {
	t    *testing.T
	sip  *net.UDPConn
	rtp  *net.UDPConn
	gw   netip.AddrPort
	user string
}

func newPhone(t *testing.T, o *office, dev int64) *phone {
	sip, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 3)})
	if err != nil {
		t.Fatal(err)
	}
	rtp, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 3)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sip.Close(); rtp.Close() })
	return &phone{t: t, sip: sip, rtp: rtp, gw: netip.AddrPortFrom(o.gatewayIP, uint16(o.sipPort)), user: fmt.Sprintf("dev-%d", dev)}
}

func (p *phone) send(msg string) {
	if _, err := p.sip.WriteToUDPAddrPort([]byte(msg), p.gw); err != nil {
		p.t.Fatal(err)
	}
}

func (p *phone) read() *sbc.Message {
	p.t.Helper()
	buf := make([]byte, 65536)
	p.sip.SetReadDeadline(time.Now().Add(10 * time.Second))
	n, from, err := p.sip.ReadFromUDPAddrPort(buf)
	if err != nil {
		p.t.Fatalf("the phone got nothing: %v", err)
	}
	if from != p.gw {
		p.t.Fatalf("a message came from %v, the gateway is %v", from, p.gw)
	}
	m, err := sbc.ParseMessage(buf[:n])
	if err != nil {
		p.t.Fatal(err)
	}
	return m
}

func (p *phone) register(callID string) string {
	return fmt.Sprintf("REGISTER sip:pbx.test SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bK%s;rport\r\nFrom: <sip:%s@pbx.test>;tag=1\r\n"+
		"To: <sip:%s@pbx.test>\r\nCall-ID: %s\r\nCSeq: 1 REGISTER\r\nContact: <sip:%s@%s>\r\nUser-Agent: Snom D385\r\nContent-Length: 0\r\n\r\n",
		p.sip.LocalAddr(), callID, p.user, p.user, callID, p.user, p.sip.LocalAddr())
}

// asteriskRead waits for a request at the fake Asterisk.
func (st *stack) asteriskRead(t *testing.T) (*sbc.Message, netip.AddrPort) {
	t.Helper()
	buf := make([]byte, 65536)
	st.asterisk.SetReadDeadline(time.Now().Add(10 * time.Second))
	n, from, err := st.asterisk.ReadFromUDPAddrPort(buf)
	if err != nil {
		t.Fatalf("Asterisk got nothing: %v", err)
	}
	m, err := sbc.ParseMessage(buf[:n])
	if err != nil {
		t.Fatal(err)
	}
	return m, from
}

func reply(req *sbc.Message, status int, extra, body string) string {
	ct := ""
	if body != "" {
		ct = "Content-Type: application/sdp\r\n"
	}
	return fmt.Sprintf("SIP/2.0 %d X\r\nVia: %s\r\nFrom: %s\r\nTo: %s;tag=ast\r\nCall-ID: %s\r\nCSeq: %s\r\n%s%sContent-Length: %d\r\n\r\n%s",
		status, req.Header("Via"), req.Header("From"), req.Header("To"), req.CallID(), req.Header("CSeq"), extra, ct, len(body), body)
}

func sdp(addr string, port int) string {
	return fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 %s\r\ns=-\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio %d RTP/AVP 0\r\n", addr, addr, port)
}

// TestAPhoneBehindTheGatewayRegistersCallsAndFetchesItsFiles runs the
// whole path in one process: a phone on 127.0.0.3 talks only to the
// gateway on 127.0.0.2, which talks only to the server's end through the
// tunnel, which talks to a fake Asterisk.
func TestAPhoneBehindTheGatewayRegistersCallsAndFetchesItsFiles(t *testing.T) {
	st := newStack(t, true)
	o := st.office(t)
	if l := st.svc.State(o.site.ID); l.Transport != "quic" {
		t.Fatalf("the tunnel took %q, want quic", l.Transport)
	}
	ph := newPhone(t, o, o.mine)

	// Registration through the gateway.
	ph.send(ph.register("reg-1"))
	req, flowAddr := st.asteriskRead(t)
	if req.Method != "REGISTER" || req.FromUser() != ph.user {
		t.Fatalf("Asterisk got %s %s", req.Method, req.FromUser())
	}
	st.asterisk.WriteToUDPAddrPort([]byte(reply(req, 200, "Contact: <sip:"+ph.user+"@127.0.0.1>;expires=300\r\n", "")), flowAddr)
	if m := ph.read(); m.Status != 200 {
		t.Fatalf("the phone got %d", m.Status)
	}

	// A call with audio both ways.
	astRTP, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer astRTP.Close()
	phoneRTP := ph.rtp.LocalAddr().(*net.UDPAddr).Port
	body := sdp("127.0.0.3", phoneRTP)
	ph.send(fmt.Sprintf("INVITE sip:202@pbx.test SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bKinv\r\nFrom: <sip:%s@pbx.test>;tag=2\r\n"+
		"To: <sip:202@pbx.test>\r\nCall-ID: call-1\r\nCSeq: 1 INVITE\r\nContact: <sip:%s@%s>\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s",
		ph.sip.LocalAddr(), ph.user, ph.user, ph.sip.LocalAddr(), len(body), body))
	inv, from := st.asteriskRead(t)
	if from != flowAddr {
		t.Fatalf("the INVITE came from %v, the REGISTER from %v", from, flowAddr)
	}
	relay := sbc.MediaLines(inv.Body)[0]
	if relay.Addr.String() != "127.0.0.1" || relay.Port == phoneRTP {
		t.Fatalf("Asterisk was told to send audio to %v:%d", relay.Addr, relay.Port)
	}
	st.asterisk.WriteToUDPAddrPort([]byte(reply(inv, 200, "", sdp("203.0.113.5", astRTP.LocalAddr().(*net.UDPAddr).Port))), from)
	ok := ph.read()
	gwMedia := sbc.MediaLines(ok.Body)[0]
	if ok.Status != 200 || gwMedia.Addr != o.gatewayIP {
		t.Fatalf("the phone was told to send audio to %v:%d (%d)", gwMedia.Addr, gwMedia.Port, ok.Status)
	}
	ph.rtp.WriteToUDPAddrPort([]byte("tone 1550"), netip.AddrPortFrom(gwMedia.Addr, uint16(gwMedia.Port)))
	buf := make([]byte, 1500)
	astRTP.SetReadDeadline(time.Now().Add(10 * time.Second))
	n, relayFrom, err := astRTP.ReadFromUDPAddrPort(buf)
	if err != nil || string(buf[:n]) != "tone 1550" || int(relayFrom.Port()) != relay.Port {
		t.Fatalf("Asterisk heard %q from %v: %v", buf[:n], relayFrom, err)
	}
	astRTP.WriteToUDPAddrPort([]byte("tone 1700"), relayFrom)
	ph.rtp.SetReadDeadline(time.Now().Add(10 * time.Second))
	n, gwFrom, err := ph.rtp.ReadFromUDPAddrPort(buf)
	if err != nil || string(buf[:n]) != "tone 1700" || int(gwFrom.Port()) != gwMedia.Port {
		t.Fatalf("the phone heard %q from %v: %v", buf[:n], gwFrom, err)
	}

	// A phone of the office that speaks for Munich's device is refused
	// before Asterisk.
	intruder := newPhone(t, o, o.foreign)
	intruder.send(intruder.register("reg-2"))
	if m := intruder.read(); m.Status != 403 {
		t.Fatalf("the foreign device got %d", m.Status)
	}
	st.asterisk.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, _, err := st.asterisk.ReadFromUDPAddrPort(buf); err == nil {
		t.Fatalf("Asterisk got the foreign request: %s", buf[:n])
	}

	// Provisioning through the gateway: the TLS session ends at the
	// server, which sees the phone's certificate and the site's address.
	_, ca, caKey := testCert(t, "Test Phones CA", true, nil, nil)
	phoneCert, _, _ := testCert(t, "000413aabbcc", false, ca, caKey)
	roots := x509.NewCertPool()
	roots.AddCert(st.serverCrt)
	tc, err := tls.Dial("tcp", net.JoinHostPort(o.gatewayIP.String(), fmt.Sprint(o.provPort)),
		&tls.Config{ServerName: "pbx.test", RootCAs: roots, Certificates: []tls.Certificate{phoneCert}})
	if err != nil {
		t.Fatalf("the phone's TLS through the gateway: %v", err)
	}
	if !tc.ConnectionState().PeerCertificates[0].Equal(st.serverCrt) {
		t.Fatal("the TLS session did not end at the server")
	}
	fmt.Fprintf(tc, "GET /provisioning/7/token/snom-000413AABBCC.xml HTTP/1.1\r\nHost: pbx.test\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(tc), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	tc.Close()
	want := fmt.Sprintf("/provisioning/7/token/snom-000413AABBCC.xml [%s]:1 000413aabbcc", ProvisioningAddress(o.site.ID))
	if string(got) != want {
		t.Fatalf("the server saw %q, want %q", got, want)
	}

	// The tunnel breaks and comes back; the phone keeps its flow toward
	// Asterisk, so its contact stays valid.
	st.svc.mu.Lock()
	sc := st.svc.live[o.site.ID]
	st.svc.mu.Unlock()
	before := o.gw.Status().Reconnects
	sc.current().Close("cut")
	waitFor(t, "the gateway reconnected", func() bool {
		return o.gw.Status().Reconnects > before && st.svc.State(o.site.ID).Connected && o.gw.Status().Connected
	})
	ph.send(ph.register("reg-3"))
	req, again := st.asteriskRead(t)
	if again != flowAddr || req.CallID() != "reg-3" {
		t.Fatalf("after the break the phone came from %v, before from %v", again, flowAddr)
	}
	phones, _, _ := Phones(st.ctx, st.db, o.site.ID)
	if len(phones) != 1 || phones[0].UserAgent != "Snom D385" {
		t.Fatalf("phones seen %+v", phones)
	}
}

func TestTheGatewayFallsBackToTheWebSocketAndAnswers503WhileDown(t *testing.T) {
	st := newStack(t, false)
	o := st.office(t)
	if l := st.svc.State(o.site.ID); l.Transport != "websocket" {
		t.Fatalf("the tunnel took %q, want websocket", l.Transport)
	}
	ph := newPhone(t, o, o.mine)
	ph.send(ph.register("reg-1"))
	req, from := st.asteriskRead(t)
	st.asterisk.WriteToUDPAddrPort([]byte(reply(req, 200, "", "")), from)
	if m := ph.read(); m.Status != 200 {
		t.Fatalf("the phone got %d", m.Status)
	}
	// The site is switched off: the server drops the tunnel and refuses
	// the gateway, which answers its phones itself.
	o.site.Enabled = false
	if err := st.tx(func(tx *store.Tx) error { _, err := Update(st.ctx, tx, o.site); return err }); err != nil {
		t.Fatal(err)
	}
	st.svc.Drop(o.site.ID)
	waitFor(t, "the gateway sees the tunnel down", func() bool { return !o.gw.Status().Connected })
	ph.send(ph.register("reg-2"))
	if m := ph.read(); m.Status != 503 {
		t.Fatalf("while down the phone got %d", m.Status)
	}
}

// tcpPhone is a phone's TCP connection to the gateway from 127.0.0.3.
type tcpPhone struct {
	t *testing.T
	c net.Conn
	r *bufio.Reader
}

func dialPhone(t *testing.T, o *office) *tcpPhone {
	t.Helper()
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 3)}}
	c, err := d.Dial("tcp", net.JoinHostPort(o.gatewayIP.String(), fmt.Sprint(o.sipPort)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &tcpPhone{t: t, c: c, r: bufio.NewReader(c)}
}

func (p *tcpPhone) send(s string) {
	p.t.Helper()
	if _, err := io.WriteString(p.c, s); err != nil {
		p.t.Fatal(err)
	}
}

// read reads one message.
func (p *tcpPhone) read() *sbc.Message {
	p.t.Helper()
	p.c.SetReadDeadline(time.Now().Add(10 * time.Second))
	head := ""
	for !strings.HasSuffix(head, "\r\n\r\n") {
		line, err := p.r.ReadString('\n')
		if err != nil {
			p.t.Fatalf("the phone got %q, then %v", head, err)
		}
		head += line
	}
	m, err := sbc.ParseMessage([]byte(head))
	if err != nil {
		p.t.Fatal(err)
	}
	n, _ := strconv.Atoi(m.Header("Content-Length"))
	m.Body = make([]byte, n)
	if _, err := io.ReadFull(p.r, m.Body); err != nil {
		p.t.Fatal(err)
	}
	return m
}

func (p *tcpPhone) register(user, callID string) string {
	return fmt.Sprintf("REGISTER sip:pbx.test SIP/2.0\r\nVia: SIP/2.0/TCP %s;branch=z9hG4bK%s;rport\r\nFrom: <sip:%s@pbx.test>;tag=1\r\n"+
		"To: <sip:%s@pbx.test>\r\nCall-ID: %s\r\nCSeq: 1 REGISTER\r\nContact: <sip:%s@%s;transport=tcp>\r\nContent-Length: 0\r\n\r\n",
		p.c.LocalAddr(), callID, user, user, callID, user, p.c.LocalAddr())
}

// TestAPhoneOnTCPRegistersAndIsCalledThroughTheGateway: a phone set to TCP
// registers through the gateway like one on UDP, Asterisk's requests reach
// it on its connection and name TCP, its answers reach Asterisk as on UDP.
// When the connection ends, a call that is up goes on over the phone's new
// connection, and a new call to the old one is refused at once. While the
// tunnel is down it gets 503 (#637).
func TestAPhoneOnTCPRegistersAndIsCalledThroughTheGateway(t *testing.T) {
	st := newStack(t, true)
	o := st.office(t)
	user := fmt.Sprintf("dev-%d", o.mine)
	ph := dialPhone(t, o)
	ph.send("\r\n\r\n") // a keep-alive, answered with one empty line
	if b, err := ph.r.Peek(2); err != nil || string(b) != "\r\n" {
		t.Fatalf("the keep-alive got %q, %v", b, err)
	}
	ph.r.Discard(2)
	// Two messages in one write
	ph.send(ph.register(user, "tcp-1") + ph.register(user, "tcp-2"))
	var flow netip.AddrPort
	for _, id := range []string{"tcp-1", "tcp-2"} {
		req, from := st.asteriskRead(t)
		flow = from
		if req.CallID() != id || !strings.HasPrefix(req.Header("Via"), "SIP/2.0/UDP ") {
			t.Fatalf("Asterisk got %s with Via %q", req.CallID(), req.Header("Via"))
		}
		st.asterisk.WriteToUDPAddrPort([]byte(reply(req, 200, "Contact: <sip:"+user+"@x>;expires=60\r\n", "")), from)
		if m := ph.read(); m.Status != 200 || !strings.HasPrefix(m.Header("Via"), "SIP/2.0/TCP ") {
			t.Fatalf("the phone got %d with Via %q", m.Status, m.Header("Via"))
		}
	}
	var lan string
	waitFor(t, "the phone is listed", func() bool {
		return st.db.QueryRow(st.ctx, `SELECT lan_address FROM site_phones WHERE device_id = ?`, o.mine).Scan(&lan) == nil
	})
	if lan != ph.c.LocalAddr().String() {
		t.Errorf("listed at %q, want %s", lan, ph.c.LocalAddr())
	}

	ask := func(method, callID, toTag string) {
		t.Helper()
		fmt.Fprintf(writerTo{st.asterisk, flow}, "%s sip:%s@x SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1:5060;branch=z9hG4bK%s\r\nFrom: <sip:203@pbx.test>;tag=a\r\n"+
			"To: <sip:%s@pbx.test>%s\r\nCall-ID: %s\r\nCSeq: 1 %s\r\nContact: <sip:asterisk@127.0.0.1:5060>\r\nContent-Length: 0\r\n\r\n",
			method, user, callID, user, toTag, callID, method)
	}
	ask("INVITE", "call-1", "")
	in := ph.read()
	want := fmt.Sprintf("<sip:asterisk@%s:%d;transport=tcp>", o.gatewayIP, o.sipPort)
	if in.Method != "INVITE" || !strings.HasPrefix(in.Header("Via"), "SIP/2.0/TCP ") || in.Header("Contact") != want {
		t.Fatalf("the phone got %s with Via %q and Contact %q, want %s", in.Method, in.Header("Via"), in.Header("Contact"), want)
	}
	ph.send(reply(in, 200, "", ""))
	if m, from := st.asteriskRead(t); m.Status != 200 || from != flow || !strings.HasPrefix(m.Header("Via"), "SIP/2.0/UDP ") {
		t.Fatalf("Asterisk got %d from %s with Via %q", m.Status, from, m.Header("Via"))
	}

	// The connection ends during the call
	ph.c.Close()
	waitFor(t, "the gateway sees the connection end", func() bool { return o.gw.Status().Stats.Phones == 0 })
	ask("INVITE", "call-2", "")
	if m, from := st.asteriskRead(t); m.Status != 480 || m.CallID() != "call-2" || from != flow {
		t.Fatalf("a call to a closed connection got %d (%s)", m.Status, m.CallID())
	}
	again := dialPhone(t, o)
	again.send(again.register(user, "tcp-3"))
	if req, from := st.asteriskRead(t); req.CallID() != "tcp-3" || from == flow {
		t.Fatalf("the new connection's request: %s from %s", req.CallID(), from)
	}
	ask("BYE", "call-1", ";tag=ast")
	if m := again.read(); m.Method != "BYE" || m.CallID() != "call-1" {
		t.Fatalf("the phone's new connection got %s of %s", m.Method, m.CallID())
	}

	o.site.Enabled = false
	if err := st.tx(func(tx *store.Tx) error { _, err := Update(st.ctx, tx, o.site); return err }); err != nil {
		t.Fatal(err)
	}
	st.svc.Drop(o.site.ID)
	waitFor(t, "the gateway sees the tunnel down", func() bool { return !o.gw.Status().Connected })
	again.send(again.register(user, "tcp-4"))
	if m := again.read(); m.Status != 503 || m.CallID() != "tcp-4" {
		t.Fatalf("while down the phone got %d", m.Status)
	}
}

// writerTo writes each message to one address.
type writerTo struct {
	c  *net.UDPConn
	to netip.AddrPort
}

func (w writerTo) Write(b []byte) (int, error) { return w.c.WriteToUDPAddrPort(b, w.to) }
