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

// A server restart does not end the web caller's connection to Asterisk
// when the SIP keeper runs (#2016): the stopping server leaves the Asterisk
// side to the keeper, Asterisk's message waits, and the browser's socket to
// the next server takes the same connection over. The browser leaving then
// closes it.
func TestASocketThroughTheKeeperOutlivesAServerRestart(t *testing.T) {
	ast := newFakeAsterisk(t)
	sock := filepath.Join(t.TempDir(), "keeper")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	k := &sipkeep.Keeper{Upstream: ast.url(), PeerUID: os.Getuid(), Logf: t.Logf}
	kctx, kstop := context.WithCancel(context.Background())
	kdone := make(chan struct{})
	go func() { _ = k.Serve(kctx, ln); close(kdone) }()
	t.Cleanup(func() { kstop(); <-kdone })

	devices := NewMemoryDevices(nil)
	devices.Add(1, "web1", "201", "Ada Lang", "pw-1")
	if _, err := devices.Issue(context.Background(), 1, Client{}, nil); err != nil {
		t.Fatal(err)
	}
	sessions := &fakeSessions{}
	// server starts one server process: its socket registry and proxy
	server := func() (*ws.Registry, *httptest.Server) {
		reg := ws.New(ws.Options{Subject: func(*http.Request) string { return "account:1" }})
		d := &kit.Deps{Router: kit.NewRouter(), Sockets: reg, Metrics: metrics.New(metrics.Settings{Asterisk: true})}
		Register(d, nil, Options{Devices: devices, Upstream: ast.url(), CheckEvery: time.Hour, Sessions: sessions, Keeper: sock})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if reg.Serves(req) {
				reg.ServeHTTP(w, req)
				return
			}
			http.NotFound(w, req)
		}))
		return reg, srv
	}
	browser := func(srv *httptest.Server) *websocket.Conn {
		h := http.Header{}
		h.Set("Origin", srv.URL)
		h.Set("Cookie", "neopbx_session=account-1")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+Path+"?device=web1",
			&websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{"sip"}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.CloseNow() })
		return c
	}
	arrived := func(want string) {
		t.Helper()
		select {
		case got := <-ast.arrived:
			if got != want {
				t.Fatalf("Asterisk got %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("nothing reached Asterisk")
		}
	}

	regA, srvA := server()
	c := browser(srvA)
	send(t, c, register("dev-web1"))
	arrived(register("dev-web1"))

	// The server stops for an update.
	regA.Close(5 * time.Second)
	srvA.Close()
	waitFor(t, func() bool { return k.Held() == 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	bye := "BYE sip:dev-web1@x.invalid SIP/2.0\r\nFrom: <sip:202@pbx.example>;tag=b\r\nTo: <sip:dev-web1@pbx.example>;tag=a\r\n\r\n"
	if err := ast.last().Write(ctx, websocket.MessageText, []byte(bye)); err != nil {
		t.Fatalf("Asterisk's side closed with the server: %v", err)
	}

	regB, srvB := server()
	t.Cleanup(func() { regB.Close(5 * time.Second); srvB.Close() })
	c2 := browser(srvB)
	if _, got, err := c2.Read(ctx); err != nil || string(got) != bye {
		t.Fatalf("the browser got %q, %v after the restart", got, err)
	}
	ok := "SIP/2.0 200 OK\r\nFrom: <sip:202@pbx.example>;tag=b\r\nTo: <sip:dev-web1@pbx.example>;tag=a\r\n\r\n"
	send(t, c2, ok)
	arrived(ok)
	ast.mu.Lock()
	n := len(ast.conns)
	ast.mu.Unlock()
	if n != 1 {
		t.Fatalf("Asterisk saw %d connections, want the one kept", n)
	}

	// The browser leaves: the keeper closes the Asterisk side.
	_ = c2.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { return k.Held() == 0 })
}

// keeperFor starts a SIP keeper for ast and returns its socket.
func keeperFor(t *testing.T, ast *fakeAsterisk) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "keeper")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	k := &sipkeep.Keeper{Upstream: ast.url(), PeerUID: os.Getuid(), Logf: t.Logf}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = k.Serve(ctx, ln); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	return sock
}

// rigWithKeeper is the rig of proxy_test.go with its socket going through
// a SIP keeper at sock.
func rigWithKeeper(t *testing.T, sock string, now ...func() time.Time) *rig {
	t.Helper()
	r := &rig{t: t, ast: newFakeAsterisk(t), devices: NewMemoryDevices(nil), sessions: &fakeSessions{}, metrics: metrics.New(metrics.Settings{Asterisk: true})}
	if sock == "" {
		sock = keeperFor(t, r.ast)
	}
	r.devices.Add(1, "web1", "201", "Ada Lang", "pw-1")
	if _, err := r.devices.Issue(context.Background(), 1, Client{}, nil); err != nil {
		t.Fatal(err)
	}
	reg := ws.New(ws.Options{Subject: func(*http.Request) string { return "account:1" }})
	d := &kit.Deps{Router: kit.NewRouter(), Sockets: reg, Metrics: r.metrics}
	r.proxy = Register(d, nil, Options{Devices: r.devices, Upstream: r.ast.url(), CheckEvery: time.Hour, Sessions: r.sessions, Keeper: sock, Now: firstOr(now)})
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if reg.Serves(req) {
			reg.ServeHTTP(w, req)
			return
		}
		http.NotFound(w, req)
	}))
	t.Cleanup(func() { reg.Close(5 * time.Second); r.srv.Close() })
	return r
}

// A second tab of the device through the keeper ends the older as
// replaced (4000), as without the keeper: the web caller takes that as
// final and does not take the device back.
func TestASecondTabThroughTheKeeperEndsTheOlderAsReplaced(t *testing.T) {
	r := rigWithKeeper(t, "")
	for i := range 5 {
		old, _ := r.dial("account-1", "web1")
		send(t, old, register("dev-web1"))
		r.waitArrived(register("dev-web1"))
		c, status := r.dial("account-1", "web1")
		if status != 101 {
			t.Fatalf("status %d", status)
		}
		if code := closeCode(t, old); code != CloseReplaced {
			t.Fatalf("try %d: the older tab ended with %d", i, code)
		}
		_ = c.Close(websocket.StatusNormalClosure, "")
		waitFor(t, func() bool { return r.proxy.Open() == 0 })
	}
}

// A keeper that takes no connection does not hold the web callers up: the
// socket goes straight to Asterisk after a short wait.
func TestAKeeperThatDoesNotAnswerFallsBackToAsterisk(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "stuck")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	r := rigWithKeeper(t, sock)
	start := time.Now()
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d after %s", status, time.Since(start))
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("the socket waited %s", d)
	}
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
}

// A socket that opens after the browser left (the desktop app closed for
// an install and started again) gets a new connection to Asterisk through
// the keeper and its REGISTER's answer at once, whatever the gap (#2311).
func TestASocketAfterTheBrowserLeftRegistersThroughTheKeeper(t *testing.T) {
	// The keeper has no timer for a closed connection; the longer gaps
	// (17 and 30 s, and a qualify of the left contact in between) are in
	// the farm test against the real Asterisk (calls/keeper_reopen_test.go)
	for _, gap := range []time.Duration{time.Second, 5 * time.Second} {
		t.Run(gap.String(), func(t *testing.T) {
			t.Parallel()
			r := rigWithKeeper(t, "")
			first, status := r.dial("account-1", "web1")
			if status != 101 {
				t.Fatalf("status %d", status)
			}
			send(t, first, register("dev-web1"))
			r.waitArrived(register("dev-web1"))
			_ = first.Close(websocket.StatusNormalClosure, "")
			waitFor(t, func() bool { return r.proxy.Open() == 0 })
			time.Sleep(gap)

			c, status := r.dial("account-1", "web1")
			if status != 101 {
				t.Fatalf("status %d after %s", status, gap)
			}
			start := time.Now()
			send(t, c, register("dev-web1"))
			r.waitArrived(register("dev-web1"))
			r.ast.mu.Lock()
			conns := len(r.ast.conns)
			r.ast.mu.Unlock()
			if conns != 2 {
				t.Fatalf("Asterisk saw %d connections, want a new one for the new socket", conns)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			reply := "SIP/2.0 200 OK\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: <sip:dev-web1@pbx.example>;tag=b\r\n\r\n"
			if err := r.ast.last().Write(ctx, websocket.MessageText, []byte(reply)); err != nil {
				t.Fatal(err)
			}
			_, got, err := c.Read(ctx)
			if err != nil || string(got) != reply {
				t.Fatalf("after %s the answer did not come: %q, %v", gap, got, err)
			}
			if d := time.Since(start); d > time.Second {
				t.Errorf("after %s the REGISTER took %s", gap, d)
			}
			_ = c.Close(websocket.StatusNormalClosure, "")
		})
	}
}

// firstOr is the clock a rig was given, nil for the real one.
func firstOr(now []func() time.Time) func() time.Time {
	if len(now) == 0 {
		return nil
	}
	return now[0]
}
