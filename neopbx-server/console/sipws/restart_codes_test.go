package sipws

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ws"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
)

// restartRig is one device's socket through a server whose SIP keeper (or
// none, with keeper "") holds its connection to a fake Asterisk (#2311).
type restartRig struct {
	t       *testing.T
	ast     *fakeAsterisk
	keeper  *sipkeep.Keeper
	sock    string
	devices *MemoryDevices
	proxy   *Proxy
}

func newRestartRig(t *testing.T, withKeeper bool, park time.Duration) *restartRig {
	t.Helper()
	r := &restartRig{t: t, ast: newFakeAsterisk(t), devices: NewMemoryDevices(nil)}
	r.sock = filepath.Join(t.TempDir(), "keeper")
	if withKeeper {
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: r.sock, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		r.keeper = &sipkeep.Keeper{Upstream: r.ast.url(), PeerUID: os.Getuid(), ParkFor: park, Logf: t.Logf}
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { _ = r.keeper.Serve(ctx, ln); close(done) }()
		t.Cleanup(func() { stop(); <-done })
	}
	r.devices.Add(1, "web1", "201", "Ada Lang", "pw-1")
	if _, err := r.devices.Issue(context.Background(), 1, Client{}, nil); err != nil {
		t.Fatal(err)
	}
	return r
}

// server starts one server process: its socket registry and proxy.
func (r *restartRig) server() (*ws.Registry, *httptest.Server) {
	reg := ws.New(ws.Options{Subject: func(*http.Request) string { return "account:1" }})
	d := &kit.Deps{Router: kit.NewRouter(), Sockets: reg, Metrics: metrics.New(metrics.Settings{Asterisk: true})}
	r.proxy = Register(d, nil, Options{Devices: r.devices, Upstream: r.ast.url(), CheckEvery: time.Hour, Sessions: &fakeSessions{}, Keeper: r.sock})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if reg.Serves(req) {
			reg.ServeHTTP(w, req)
			return
		}
		http.NotFound(w, req)
	}))
	r.t.Cleanup(func() { reg.Close(5 * time.Second); srv.Close() })
	return reg, srv
}

func (r *restartRig) client(srv *httptest.Server) *websocket.Conn {
	r.t.Helper()
	h := http.Header{}
	h.Set("Origin", srv.URL)
	h.Set("Cookie", "neopbx_session=account-1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+Path+"?device=web1",
		&websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{"sip"}})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = c.CloseNow() })
	send(r.t, c, register("dev-web1"))
	select {
	case <-r.ast.arrived:
	case <-time.After(5 * time.Second):
		r.t.Fatal("the REGISTER did not reach Asterisk")
	}
	return c
}

// A stopping server tells a client whose connection the SIP keeper holds so
// (4012): the apps then keep the phone ready and reconnect at once.
func TestAStopTellsAClientTheKeeperHoldsItsConnection(t *testing.T) {
	r := newRestartRig(t, true, 0)
	reg, srv := r.server()
	c := r.client(srv)
	code := stopAndRead(t, reg, c)
	if code != CloseRestartHeld {
		t.Fatalf("the client read %d, want %d (the keeper holds it)", code, CloseRestartHeld)
	}
	waitFor(t, func() bool { return r.keeper.Held() == 1 })
}

// Without the keeper (the Helm chart, or a keeper that did not answer) a
// stop is going away (1001): the connection to Asterisk ends with it, and the
// apps handle it as a lost connection.
func TestAStopWithoutTheKeeperIsGoingAway(t *testing.T) {
	r := newRestartRig(t, false, 0)
	reg, srv := r.server()
	c := r.client(srv)
	if code := stopAndRead(t, reg, c); code != websocket.StatusGoingAway {
		t.Fatalf("the client read %d, want going away (1001)", code)
	}
}

// A client that gives up a stalled socket says it comes back (4010): the
// keeper keeps its connection to Asterisk, with what Asterisk sends meanwhile,
// for the new socket, which takes it over. A client that leaves (1000) ends
// it.
func TestAClientComingBackOnANewSocketKeepsItsConnection(t *testing.T) {
	r := newRestartRig(t, true, 5*time.Second)
	_, srv := r.server()
	c := r.client(srv)
	if err := c.Close(CloseComingBack, "a new socket follows"); err != nil {
		t.Logf("close: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if n := r.keeper.Held(); n != 1 {
		t.Fatalf("the keeper holds %d connections after the client said it comes back", n)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	bye := "BYE sip:dev-web1@x.invalid SIP/2.0\r\nFrom: <sip:202@pbx.example>;tag=b\r\nTo: <sip:dev-web1@pbx.example>;tag=a\r\n\r\n"
	if err := r.ast.last().Write(ctx, websocket.MessageText, []byte(bye)); err != nil {
		t.Fatalf("Asterisk's side closed when the client came back: %v", err)
	}
	c2 := r.client(srv)
	if _, got, err := c2.Read(ctx); err != nil || string(got) != bye {
		t.Fatalf("the new socket got %q, %v", got, err)
	}
	r.ast.mu.Lock()
	n := len(r.ast.conns)
	r.ast.mu.Unlock()
	if n != 1 {
		t.Fatalf("Asterisk saw %d connections, want the one kept", n)
	}
	_ = c2.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { return r.keeper.Held() == 0 })
}

// A client that says it comes back and does not is let go when the keeper's
// time is up.
func TestAClientThatSaysItComesBackAndDoesNotIsLetGo(t *testing.T) {
	r := newRestartRig(t, true, 700*time.Millisecond)
	_, srv := r.server()
	c := r.client(srv)
	_ = c.Close(CloseComingBack, "a new socket follows")
	time.Sleep(200 * time.Millisecond)
	if n := r.keeper.Held(); n != 1 {
		t.Fatalf("the keeper holds %d connections right after", n)
	}
	waitFor(t, func() bool { return r.keeper.Held() == 0 })
}

// stopAndRead stops the server while the client reads, as an app does, and
// returns the close the client read. The stop must not wait for the client.
func stopAndRead(t *testing.T, reg *ws.Registry, c *websocket.Conn) websocket.StatusCode {
	t.Helper()
	read := make(chan websocket.StatusCode, 1)
	go func() { read <- closeCode(t, c) }()
	start := time.Now()
	if !reg.Close(5 * time.Second) {
		t.Fatal("the server did not stop")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the stop took %v", took)
	}
	return <-read
}

// A client that answers the server's own close (the device disabled) with
// "coming back" does not keep its connection to Asterisk: only a client's own
// close parks it (#2311 review 93).
func TestComingBackInAnswerToTheServersCloseEndsTheConnection(t *testing.T) {
	r := newRestartRig(t, true, 5*time.Second)
	_, srv := r.server()
	c := r.client(srv)
	r.devices.SetDisabled(1, true)
	r.proxy.CheckNow()
	// The server's close (4403) is on its way; the client answers it with 4010
	time.Sleep(300 * time.Millisecond)
	_ = c.Close(CloseComingBack, "a new socket follows")
	// At once, not after the keeper's 5 s park
	deadline := time.Now().Add(time.Second)
	for r.keeper.Held() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the keeper parked the connection of a device the server had closed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
