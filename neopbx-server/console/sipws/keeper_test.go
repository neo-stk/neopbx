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
