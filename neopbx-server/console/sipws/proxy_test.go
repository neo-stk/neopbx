package sipws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ws"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// fakeAsterisk is Asterisk's WebSocket transport: it takes sockets with
// the subprotocol sip and records what arrives.
type fakeAsterisk struct {
	srv  *httptest.Server
	mu   sync.Mutex
	got  []string
	subs []string
	// conns are the open sockets, newest last
	conns   []*websocket.Conn
	arrived chan string
}

func newFakeAsterisk(t *testing.T) *fakeAsterisk {
	f := &fakeAsterisk{arrived: make(chan string, 100)}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" {
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"sip"}})
		if err != nil {
			return
		}
		f.mu.Lock()
		f.subs = append(f.subs, c.Subprotocol())
		f.conns = append(f.conns, c)
		f.mu.Unlock()
		for {
			_, data, err := c.Read(context.Background())
			if err != nil {
				return
			}
			f.mu.Lock()
			f.got = append(f.got, string(data))
			f.mu.Unlock()
			f.arrived <- string(data)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAsterisk) url() string { return "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/ws" }

// sockets is how many sockets came so far.
func (f *fakeAsterisk) sockets() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.conns)
}

func (f *fakeAsterisk) last() *websocket.Conn {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.conns[len(f.conns)-1]
}

func (f *fakeAsterisk) received() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.got...)
}

// fakeSessions knows one session per cookie value "account-<n>".
type fakeSessions struct {
	ended atomic.Bool
	// afterRead runs once, after the next check read the session
	afterRead atomic.Pointer[func()]

	mu sync.Mutex
	// ending is account 1's session once its person signed out during an
	// emergency call, and gone are the sessions that were ended for good
	ending *authn.EndingSession
	gone   []int64
}

func (s *fakeSessions) EndingSessions(context.Context) ([]authn.EndingSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ending == nil {
		return nil, nil
	}
	return []authn.EndingSession{*s.ending}, nil
}

func (s *fakeSessions) EndSession(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ending != nil && s.ending.SessionID == id {
		s.ending, s.gone = nil, append(s.gone, id)
	}
	return nil
}

// signOut is the sign-out of account 1 during an emergency call of device.
func (s *fakeSessions) signOut(device string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ending = &authn.EndingSession{SocketSession: authn.SocketSession{AccountID: 1, SessionID: 11}, Device: device}
}

func (s *fakeSessions) endedForGood() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.gone) == 1 && s.gone[0] == 11
}

func (s *fakeSessions) SessionOfSocket(r *http.Request) (authn.SocketSession, string, bool) {
	c, err := r.Cookie("neopbx_session")
	if err != nil || s.ended.Load() {
		return authn.SocketSession{}, authn.SocketSignedOut, false
	}
	switch c.Value {
	case "account-1":
		s.mu.Lock()
		defer s.mu.Unlock()
		ss := authn.SocketSession{AccountID: 1, SessionID: 11}
		if s.ending != nil {
			ss.Ending = s.ending.Device
		}
		if len(s.gone) > 0 {
			return authn.SocketSession{}, authn.SocketSignedOut, false
		}
		return ss, "", true
	case "app-1":
		return authn.SocketSession{AccountID: 1, SessionID: 11, App: &appsession.Session{ID: "s1", Kind: "mobile", AccountID: 1}}, "", true
	case "account-2":
		return authn.SocketSession{AccountID: 2, SessionID: 22}, "", true
	case "account-3":
		return authn.SocketSession{AccountID: 3, SessionID: 33}, "", true
	case "impersonating":
		return authn.SocketSession{}, authn.SocketImpersonating, false
	}
	return authn.SocketSession{}, authn.SocketSignedOut, false
}

func (s *fakeSessions) SocketSessionActive(context.Context, authn.SocketSession) bool {
	s.mu.Lock()
	active := !s.ended.Load() && s.ending == nil && len(s.gone) == 0
	s.mu.Unlock()
	if f := s.afterRead.Swap(nil); f != nil {
		(*f)()
	}
	return active
}

type rig struct {
	t        *testing.T
	ast      *fakeAsterisk
	devices  *MemoryDevices
	sessions *fakeSessions
	proxy    *Proxy
	srv      *httptest.Server
	metrics  *metrics.Collector
}

func newRig(t *testing.T) *rig { return newRigWith(t, nil) }

func newRigWith(t *testing.T, now func() time.Time) *rig {
	return newRigBeating(t, now, 0)
}

// newRigBeating is newRigWith with the time between two pings, 0 for the
// server's own.
func newRigBeating(t *testing.T, now func() time.Time, heartbeat time.Duration) *rig {
	t.Helper()
	r := &rig{t: t, ast: newFakeAsterisk(t), devices: NewMemoryDevices(nil), sessions: &fakeSessions{}, metrics: metrics.New(metrics.Settings{Asterisk: true})}
	r.devices.Add(1, "web1", "201", "Ada Lang", "pw-1")
	r.devices.Add(2, "web2", "202", "Ben Kohl", "pw-2")
	for _, id := range []int64{1, 2} {
		if _, err := r.devices.Issue(context.Background(), id, Client{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	reg := ws.New(ws.Options{Subject: func(*http.Request) string { return "account:1" }, Heartbeat: heartbeat})
	d := &kit.Deps{Router: kit.NewRouter(), Sockets: reg, Metrics: r.metrics}
	r.proxy = Register(d, nil, Options{Devices: r.devices, Upstream: r.ast.url(), CheckEvery: 20 * time.Millisecond, Sessions: r.sessions, Now: now,
		Keeper: filepath.Join(t.TempDir(), "no-keeper")})
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if reg.Serves(req) {
			reg.ServeHTTP(w, req)
			return
		}
		http.NotFound(w, req)
	}))
	t.Cleanup(func() {
		reg.Close(5 * time.Second)
		r.srv.Close()
	})
	return r
}

// dial opens the socket as a browser page of the server would.
func (r *rig) dial(cookie, device string, protocols ...string) (*websocket.Conn, int) {
	r.t.Helper()
	if protocols == nil {
		protocols = []string{"sip"}
	}
	h := http.Header{}
	h.Set("Origin", r.srv.URL)
	if cookie != "" {
		h.Set("Cookie", "neopbx_session="+cookie)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(r.srv.URL, "http")+Path+"?device="+device,
		&websocket.DialOptions{HTTPHeader: h, Subprotocols: protocols})
	if err != nil {
		if resp == nil {
			r.t.Fatal(err)
		}
		return nil, resp.StatusCode
	}
	c.SetReadLimit(MaxUpstreamBytes)
	r.t.Cleanup(func() { _ = c.CloseNow() })
	return c, http.StatusSwitchingProtocols
}

func register(user string) string {
	return "REGISTER sip:pbx.example SIP/2.0\r\nFrom: <sip:" + user + "@pbx.example>;tag=a\r\nTo: <sip:" + user + "@pbx.example>\r\nCall-ID: c\r\nCSeq: 1 REGISTER\r\n\r\n"
}

func send(t *testing.T, c *websocket.Conn, msg string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatal(err)
	}
}

// closeCode reads until the socket ends and returns its close code.
func closeCode(t *testing.T, c *websocket.Conn) websocket.StatusCode {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			return websocket.CloseStatus(err)
		}
	}
}

func (r *rig) waitArrived(want string) {
	r.t.Helper()
	select {
	case got := <-r.ast.arrived:
		if got != want {
			r.t.Fatalf("Asterisk got %q, want %q", got, want)
		}
	case <-time.After(5 * time.Second):
		r.t.Fatal("nothing reached Asterisk")
	}
}

func TestTheSocketCarriesSIPBothWays(t *testing.T) {
	r := newRig(t)
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	if c.Subprotocol() != "sip" {
		t.Fatalf("subprotocol %q", c.Subprotocol())
	}
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	if subs := r.ast.subs; len(subs) != 1 || subs[0] != "sip" {
		t.Fatalf("Asterisk saw subprotocols %v", subs)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reply := "SIP/2.0 200 OK\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: <sip:dev-web1@pbx.example>;tag=b\r\n\r\n"
	if err := r.ast.last().Write(ctx, websocket.MessageText, []byte(reply)); err != nil {
		t.Fatal(err)
	}
	_, got, err := c.Read(ctx)
	if err != nil || string(got) != reply {
		t.Fatalf("browser got %q, %v", got, err)
	}
	if r.proxy.Open() != 1 {
		t.Errorf("open %d", r.proxy.Open())
	}
	if v := value(r.metrics.SIPSockets().MessagesFor("to_asterisk")); v != 1 {
		t.Errorf("to_asterisk messages %v", v)
	}
	if v := value(r.metrics.SIPSockets().MessagesFor("to_browser")); v != 1 {
		t.Errorf("to_browser messages %v", v)
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	waitFor(t, func() bool { return value(r.metrics.SIPSockets().ClosedFor("browser")) == 1 })
}

func TestTheSocketRefusesWhatItMayNotCarry(t *testing.T) {
	r := newRig(t)
	for _, c := range []struct {
		name, cookie, device string
		protocols            []string
		status               int
	}{
		{"no session", "", "web1", nil, 401},
		{"signed in as someone else", "impersonating", "web1", nil, 403},
		{"another account's device", "account-1", "web2", nil, 404},
		{"no device", "account-1", "", nil, 404},
		{"without the subprotocol sip", "account-1", "web1", []string{"chat"}, 400},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, status := r.dial(c.cookie, c.device, c.protocols...); status != c.status {
				t.Errorf("status %d, want %d", status, c.status)
			}
		})
	}
	r.devices.SetDisabled(1, true)
	if _, status := r.dial("account-1", "web1"); status != 403 {
		t.Errorf("disabled device: status %d", status)
	}
	r.devices.SetDisabled(1, false)
	r.devices.Expire(1)
	if _, status := r.dial("account-1", "web1"); status != 401 {
		t.Errorf("expired credentials: status %d", status)
	}
	if got := r.ast.received(); len(got) != 0 {
		t.Errorf("Asterisk got %v", got)
	}
	if len(r.ast.subs) != 0 {
		t.Errorf("a refused socket reached Asterisk %d times", len(r.ast.subs))
	}
}

func TestAMessageThatBreaksARuleClosesTheSocket(t *testing.T) {
	r := newRig(t)
	c, _ := r.dial("account-1", "web1")
	send(t, c, register("dev-web2"))
	if code := closeCode(t, c); code != ClosePolicy {
		t.Fatalf("close %d", code)
	}
	if got := r.ast.received(); len(got) != 0 {
		t.Fatalf("Asterisk got %v", got)
	}

	c, _ = r.dial("account-1", "web1")
	send(t, c, register("dev-web1")+strings.Repeat("x", MaxMessageBytes))
	if code := closeCode(t, c); code != websocket.StatusMessageTooBig {
		t.Fatalf("too big: close %d", code)
	}
	if got := r.ast.received(); len(got) != 0 {
		t.Fatalf("Asterisk got %d messages", len(got))
	}
}

func TestTheSocketLimitsTheRateOfMessages(t *testing.T) {
	r := newRig(t)
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	r.proxy.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	c, _ := r.dial("account-1", "web1")
	for i := 0; i < Burst; i++ {
		send(t, c, register("dev-web1"))
		r.waitArrived(register("dev-web1"))
	}
	mu.Lock()
	now = now.Add(time.Second / MessagesPerSecond)
	mu.Unlock()
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	send(t, c, register("dev-web1"))
	if code := closeCode(t, c); code != ClosePolicy {
		t.Fatalf("close %d", code)
	}
	if n := len(r.ast.received()); n != Burst+1 {
		t.Fatalf("Asterisk got %d messages, want %d", n, Burst+1)
	}
}

// A socket whose client went quiet is told apart from one a client closed
// (#2467).
func TestAClientThatAnswersNoPingClosesAsHeartbeat(t *testing.T) {
	r := newRigBeating(t, nil, 50*time.Millisecond)
	// This client never reads, so it answers no ping
	c, status := r.dial("account-1", "web1")
	if c == nil {
		t.Fatalf("status %d", status)
	}
	waitFor(t, func() bool { return value(r.metrics.SIPSockets().ClosedFor("heartbeat")) == 1 })
	if v := value(r.metrics.SIPSockets().ClosedFor("browser")); v != 0 {
		t.Errorf("%v sockets closed as browser, want 0", v)
	}
}

func TestANewSocketOfTheDeviceReplacesTheOld(t *testing.T) {
	r := newRig(t)
	first, _ := r.dial("account-1", "web1")
	// The dial returns before the server holds the socket; without the
	// wait the second could be held first and the first replace it
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	second, _ := r.dial("account-1", "web1")
	if code := closeCode(t, first); code != CloseReplaced {
		t.Fatalf("first closed with %d", code)
	}
	send(t, second, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	other, _ := r.dial("account-2", "web2")
	send(t, other, register("dev-web2"))
	r.waitArrived(register("dev-web2"))
	if r.proxy.Open() != 2 {
		t.Fatalf("open %d", r.proxy.Open())
	}
}

func TestSigningOutClosesTheSocket(t *testing.T) {
	r := newRig(t)
	c, _ := r.dial("account-1", "web1")
	r.sessions.ended.Store(true)
	if code := closeCode(t, c); code != CloseSignedOut {
		t.Fatalf("close %d", code)
	}
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
}

func TestDisablingTheDeviceClosesTheSocket(t *testing.T) {
	r := newRig(t)
	c, _ := r.dial("account-1", "web1")
	r.devices.SetDisabled(1, true)
	if code := closeCode(t, c); code != CloseDeviceGone {
		t.Fatalf("close %d", code)
	}
}

func TestRemovingTheDeviceClosesTheSocket(t *testing.T) {
	r := newRig(t)
	c, _ := r.dial("account-1", "web1")
	r.devices.mu.Lock()
	delete(r.devices.accounts, 1)
	r.devices.mu.Unlock()
	if code := closeCode(t, c); code != CloseDeviceRemoved {
		t.Fatalf("close %d", code)
	}
}

// Removing an app session removes its device in the same transaction. A
// check that read the session just before and the device just after sees
// only the device gone; the socket still closes as signed out (#786).
func TestASessionEndingWithItsDeviceClosesAsSignedOut(t *testing.T) {
	r := newRig(t)
	c, _ := r.dial("account-1", "web1")
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	end := func() {
		r.devices.mu.Lock()
		delete(r.devices.accounts, 1)
		r.devices.mu.Unlock()
		r.sessions.ended.Store(true)
	}
	r.sessions.afterRead.Store(&end)
	if code := closeCode(t, c); code != CloseSignedOut {
		t.Fatalf("close %d, want %d", code, CloseSignedOut)
	}
}

func TestExpiringCredentialsKeepAnOpenSocket(t *testing.T) {
	r := newRig(t)
	c, _ := r.dial("account-1", "web1")
	r.devices.Expire(1)
	time.Sleep(100 * time.Millisecond) // five checks
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
}

func TestAsteriskClosingItsSideClosesTheBrowsers(t *testing.T) {
	r := newRig(t)
	c, _ := r.dial("account-1", "web1")
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	_ = r.ast.last().Close(websocket.StatusGoingAway, "shutting down")
	if code := closeCode(t, c); code != CloseAsterisk {
		t.Fatalf("close %d", code)
	}
}

func TestWithoutAsteriskTheSocketIsRefused(t *testing.T) {
	r := newRig(t)
	r.proxy.upstream = ""
	if _, status := r.dial("account-1", "web1"); status != 503 {
		t.Fatalf("status %d", status)
	}
	r.proxy.upstream = "ws://127.0.0.1:1/ws"
	if _, status := r.dial("account-1", "web1"); status != 503 {
		t.Fatalf("status %d", status)
	}
	if v := value(r.metrics.SIPSockets().RefusedFor("unavailable")); v != 2 {
		t.Errorf("refused unavailable %v", v)
	}
}

func TestDropAllEndsEverySocketWithoutAHandshake(t *testing.T) {
	r := newRig(t)
	c, _ := r.dial("account-1", "web1")
	r.proxy.DropAll()
	if code := closeCode(t, c); code != -1 {
		t.Fatalf("close %d, want none", code)
	}
}

func TestRefuseForDropsEverySocketAndRefusesNewOnesForAWhile(t *testing.T) {
	r := newRig(t)
	now := time.Now()
	// The sockets' goroutines read the clock while the test moves it.
	var mu sync.Mutex
	r.proxy.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	c, _ := r.dial("account-1", "web1")
	// The proxy counts the socket once its link to Asterisk is up.
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	if n := r.proxy.RefuseFor(10 * time.Second); n != 1 {
		t.Fatalf("dropped %d sockets", n)
	}
	if code := closeCode(t, c); code != -1 {
		t.Fatalf("close %d, want none", code)
	}
	if _, status := r.dial("account-1", "web1"); status != 503 {
		t.Fatalf("during the cut: %d", status)
	}
	mu.Lock()
	now = now.Add(10 * time.Second)
	mu.Unlock()
	if _, status := r.dial("account-1", "web1"); status != 101 {
		t.Fatalf("after the cut: %d", status)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestMemoryDevicesHandOutTheSamePasswordUntilHalfItsTime(t *testing.T) {
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	m := NewMemoryDevices(func() time.Time { return now })
	ctx := context.Background()
	if _, err := m.Issue(ctx, 1, Client{}, nil); err != ErrNoExtension {
		t.Fatalf("no device: %v", err)
	}
	m.Add(1, "web1", "201", "Ada", "pw")
	if _, err := m.Device(ctx, 1, "web1"); err != ErrExpired {
		t.Fatalf("never issued: %v", err)
	}
	c, err := m.Issue(ctx, 1, Client{}, nil)
	if err != nil || !c.Issued || !c.ExpiresAt.Equal(now.Add(CredentialTTL)) || c.Username != "dev-web1" {
		t.Fatalf("first: %+v %v", c, err)
	}
	now = now.Add(ReuseAbove - time.Minute)
	if c, _ := m.Issue(ctx, 1, Client{}, nil); c.Issued {
		t.Fatal("issued again with more than half the time left")
	}
	now = now.Add(2 * time.Minute)
	if c, _ := m.Issue(ctx, 1, Client{}, nil); !c.Issued || !c.ExpiresAt.Equal(now.Add(CredentialTTL)) {
		t.Fatalf("not renewed: %+v", c)
	}
	if _, err := m.Device(ctx, 2, "web1"); err != ErrNotYours {
		t.Fatalf("other account: %v", err)
	}
	now = now.Add(CredentialTTL)
	if _, err := m.Device(ctx, 1, "web1"); err != ErrExpired {
		t.Fatalf("expired: %v", err)
	}
}

// value reads a counter.
func value(c prometheus.Counter) float64 {
	var m dto.Metric
	if err := c.Write(&m); err != nil {
		return -1
	}
	return m.GetCounter().GetValue()
}

// Two browsers of one person are two devices: both sockets stay open and
// both register (#270). Drop closes one of them at once, as removing the
// device does.
func TestTwoBrowsersOfOnePersonStayConnected(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.devices.AddClient(1, "office-browser-0001", "web7", "201", "Ada Lang", "pw-7")
	r.devices.AddClient(1, "laptop-browser-0002", "web8", "201", "Ada Lang", "pw-8")
	for _, client := range []string{"office-browser-0001", "laptop-browser-0002"} {
		if _, err := r.devices.Issue(ctx, 1, Client{ID: client, Kind: "web"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	office, _ := r.dial("account-1", "web7")
	laptop, _ := r.dial("account-1", "web8")
	send(t, office, register("dev-web7"))
	r.waitArrived(register("dev-web7"))
	send(t, laptop, register("dev-web8"))
	r.waitArrived(register("dev-web8"))
	if !r.proxy.Connected("web7") || !r.proxy.Connected("web8") || r.proxy.Open() != 2 {
		t.Fatalf("open %d", r.proxy.Open())
	}
	r.proxy.Drop("web8")
	if code := closeCode(t, laptop); code != CloseDeviceRemoved {
		t.Fatalf("the removed device's socket closed with %d", code)
	}
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	if !r.proxy.Connected("web7") {
		t.Fatal("the other browser lost its socket")
	}
	// An attacker or another account dialing a removed or unknown device still gets HTTP 404, never 4404.
	if _, status := r.dial("account-2", "web8"); status != 404 {
		t.Fatalf("other account dialing removed device got HTTP %d, want 404", status)
	}
	if _, status := r.dial("account-1", "unknown-device"); status != 404 {
		t.Fatalf("own account dialing unknown device got HTTP %d, want 404", status)
	}
}

func TestCheckNowClosesADisabledDevicesSocketAtOnce(t *testing.T) {
	r := newRig(t)
	r.proxy.every = time.Hour
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	r.devices.SetDisabled(1, true)
	r.proxy.CheckNow()
	if code := closeCode(t, c); code != CloseDeviceGone {
		t.Fatalf("close %d, want %d", code, CloseDeviceGone)
	}
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
}

func TestASocketThatCarriesNothingForALongTimeIsSilent(t *testing.T) {
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC).UnixNano())
	r := newRigWith(t, func() time.Time { return time.Unix(0, clock.Load()) })
	if r.proxy.Silent("web1") {
		t.Fatal("a device without a socket is silent")
	}
	c, _ := r.dial("account-1", "web1")
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	clock.Add(int64(SilentAfter - time.Second))
	if r.proxy.Silent("web1") {
		t.Fatal("silent before SilentAfter")
	}
	// The app's keep-alive counts as being heard.
	send(t, c, "\r\n\r\n")
	r.waitArrived("\r\n\r\n")
	clock.Add(int64(SilentAfter - time.Second))
	if r.proxy.Silent("web1") {
		t.Fatal("silent although the keep-alive came")
	}
	clock.Add(int64(2 * time.Second))
	if !r.proxy.Silent("web1") {
		t.Fatal("a socket that carried nothing for SilentAfter is not silent")
	}
	if r.proxy.Silent("web2") {
		t.Fatal("another device is silent")
	}
}

// slowSeen are devices whose last seen time is saved only once go is closed.
type slowSeen struct {
	*MemoryDevices
	saving chan string
	goOn   chan struct{}
}

func (d *slowSeen) Seen(_ context.Context, deviceID string) {
	d.saving <- deviceID
	<-d.goOn
}

// A phone's messages pass at once while the store is slow to save when the phone
// was last seen, and one that connects again meanwhile adds no second save.
func TestTheSocketDoesNotWaitForTheLastSeenTime(t *testing.T) {
	r := newRig(t)
	d := &slowSeen{MemoryDevices: r.devices, saving: make(chan string, 8), goOn: make(chan struct{})}
	r.proxy.devices = d
	free := sync.OnceFunc(func() { close(d.goOn) })
	t.Cleanup(free)
	for i := range 2 {
		c, status := r.dial("account-1", "web1")
		if status != 101 {
			t.Fatalf("socket %d: status %d", i, status)
		}
		send(t, c, register("dev-web1"))
		r.waitArrived(register("dev-web1"))
	}
	if n := len(d.saving); n != 1 || <-d.saving != "web1" {
		t.Errorf("%d saves wait, want one", n)
	}
	free()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		r.proxy.mu.Lock()
		n := len(r.proxy.noting)
		r.proxy.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the save never ended")
		}
	}
	if _, status := r.dial("account-1", "web1"); status != 101 {
		t.Fatal(status)
	}
	select {
	case <-d.saving:
	case <-time.After(5 * time.Second):
		t.Error("the next connection saves nothing")
	}
}
