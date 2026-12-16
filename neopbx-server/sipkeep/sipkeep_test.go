package sipkeep

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeAsterisk is Asterisk's WebSocket transport: it answers each message
// with "ack <message>", lets the test send its own, and counts its
// connections and closes.
type fakeAsterisk struct {
	srv    *httptest.Server
	opened atomic.Int32
	closed atomic.Int32
	mu     sync.Mutex
	conns  []*websocket.Conn
}

func newFakeAsterisk(t *testing.T) *fakeAsterisk {
	f := &fakeAsterisk{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{Subprotocol}})
		if err != nil {
			return
		}
		f.opened.Add(1)
		f.mu.Lock()
		f.conns = append(f.conns, c)
		f.mu.Unlock()
		for {
			_, data, err := c.Read(context.Background())
			if err != nil {
				f.closed.Add(1)
				return
			}
			_ = c.Write(context.Background(), websocket.MessageText, append([]byte("ack "), data...))
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAsterisk) url() string { return "ws" + strings.TrimPrefix(f.srv.URL, "http") }

// say sends a message from Asterisk on its newest connection.
func (f *fakeAsterisk) say(t *testing.T, msg string) {
	t.Helper()
	f.mu.Lock()
	c := f.conns[len(f.conns)-1]
	f.mu.Unlock()
	if err := c.Write(context.Background(), websocket.MessageText, []byte(msg)); err != nil {
		t.Fatal(err)
	}
}

func startKeeper(t *testing.T, ast *fakeAsterisk, peer int, park time.Duration) (*Keeper, string) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	k := &Keeper{Upstream: ast.url(), PeerUID: peer, ParkFor: park, Logf: t.Logf}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = k.Serve(ctx, ln); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return k, sock
}

func read(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(data)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain for %s", what)
		}
	}
}

// A server side that drops without a normal close is parked: Asterisk's
// message waits, and the next attach for the device gets it on the same
// Asterisk connection. A normal close then ends the Asterisk side.
func TestTheKeeperParksADroppedSideAndTheBrowserComesBack(t *testing.T) {
	ast := newFakeAsterisk(t)
	k, sock := startKeeper(t, ast, os.Getuid(), time.Minute)
	ctx := context.Background()

	c, err := Dial(ctx, sock, "w1", "1:s1")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write(ctx, websocket.MessageText, []byte("REGISTER")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, c); got != "ack REGISTER" {
		t.Fatalf("got %q", got)
	}

	// The server process stops: its side drops without a close.
	_ = c.CloseNow()
	waitFor(t, "the park", func() bool {
		k.mu.Lock()
		defer k.mu.Unlock()
		h := k.held["w1"]
		if h == nil {
			return false
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.server == nil
	})
	ast.say(t, "BYE while away")
	if n := ast.closed.Load(); n != 0 {
		t.Fatalf("the Asterisk side closed %d times while parked", n)
	}

	c2, err := Dial(ctx, sock, "w1", "1:s1")
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, c2); got != "BYE while away" {
		t.Fatalf("the waiting message: %q", got)
	}
	if err := c2.Write(ctx, websocket.MessageText, []byte("200 OK")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, c2); got != "ack 200 OK" {
		t.Fatalf("got %q", got)
	}
	if n := ast.opened.Load(); n != 1 {
		t.Fatalf("%d Asterisk connections, want the one kept", n)
	}
	if n, err := Status(ctx, sock); err != nil || n != 1 {
		t.Fatalf("status %d %v", n, err)
	}

	// The browser leaves: a normal close ends the Asterisk side.
	_ = c2.Close(websocket.StatusNormalClosure, "")
	waitFor(t, "the Asterisk side to close", func() bool { return ast.closed.Load() == 1 })
	waitFor(t, "the keeper to forget the device", func() bool { return k.Held() == 0 })
}

// A browser that does not come back within the park ends as before: the
// keeper closes the Asterisk side.
func TestAParkedConnectionEndsWhenTheBrowserDoesNotComeBack(t *testing.T) {
	ast := newFakeAsterisk(t)
	k, sock := startKeeper(t, ast, os.Getuid(), 200*time.Millisecond)
	c, err := Dial(context.Background(), sock, "w1", "1:s1")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write(context.Background(), websocket.MessageText, []byte("REGISTER")); err != nil {
		t.Fatal(err)
	}
	read(t, c)
	_ = c.CloseNow()
	waitFor(t, "the Asterisk side to close", func() bool { return ast.closed.Load() == 1 })
	if k.Held() != 0 {
		t.Fatal("the keeper still holds the device")
	}
}

// A newer attach for the device takes the connection over from an older
// one that is still there.
func TestANewerAttachReplacesTheOlder(t *testing.T) {
	ast := newFakeAsterisk(t)
	_, sock := startKeeper(t, ast, os.Getuid(), time.Minute)
	ctx := context.Background()
	old, err := Dial(ctx, sock, "w1", "1:s1")
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Write(ctx, websocket.MessageText, []byte("REGISTER")); err != nil {
		t.Fatal(err)
	}
	read(t, old)
	c, err := Dial(ctx, sock, "w1", "1:s1")
	if err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, _, err := old.Read(rctx); websocket.CloseStatus(err) != CloseReplaced {
		t.Fatalf("the older side ended with %v", err)
	}
	ast.say(t, "INVITE")
	if got := read(t, c); got != "INVITE" {
		t.Fatalf("got %q", got)
	}
	if n := ast.opened.Load(); n != 1 {
		t.Fatalf("%d Asterisk connections", n)
	}
}

// The keeper answers the server's user alone.
func TestTheKeeperAnswersTheServersUserAlone(t *testing.T) {
	ast := newFakeAsterisk(t)
	k, sock := startKeeper(t, ast, os.Getuid()+1, time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := Dial(ctx, sock, "w1", "1:s1"); err == nil {
		t.Fatal("another user attached")
	}
	if _, err := Status(ctx, sock); err == nil {
		t.Fatal("another user read the status")
	}
	if ast.opened.Load() != 0 || k.Held() != 0 {
		t.Fatal("another user's attach reached Asterisk")
	}
}

// A held connection goes on only to an attach for the same device, account
// and sign-in session. Any other attach ends it and gets a new connection,
// without the messages that waited.
func TestAHeldConnectionGoesOnlyToTheSameSignIn(t *testing.T) {
	ast := newFakeAsterisk(t)
	k, sock := startKeeper(t, ast, os.Getuid(), time.Minute)
	ctx := context.Background()
	for _, other := range []string{"2:web:22", "1:web:12"} {
		t.Run(other, func(t *testing.T) {
			c, err := Dial(ctx, sock, "w1", "1:web:11")
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Write(ctx, websocket.MessageText, []byte("REGISTER")); err != nil {
				t.Fatal(err)
			}
			read(t, c)
			opened := ast.opened.Load()
			_ = c.CloseNow()
			waitFor(t, "the park", func() bool {
				k.mu.Lock()
				defer k.mu.Unlock()
				h := k.held["w1"]
				if h == nil {
					return false
				}
				h.mu.Lock()
				defer h.mu.Unlock()
				return h.server == nil
			})
			ast.say(t, "waiting")
			closed := ast.closed.Load()

			c2, err := Dial(ctx, sock, "w1", other)
			if err != nil {
				t.Fatal(err)
			}
			if err := c2.Write(ctx, websocket.MessageText, []byte("REGISTER again")); err != nil {
				t.Fatal(err)
			}
			if got := read(t, c2); got != "ack REGISTER again" {
				t.Fatalf("the other sign-in got %q", got)
			}
			if ast.opened.Load() != opened+1 {
				t.Fatal("the other sign-in took the held connection")
			}
			waitFor(t, "the held connection to close", func() bool { return ast.closed.Load() == closed+1 })
			_ = c2.Close(websocket.StatusNormalClosure, "")
			waitFor(t, "the keeper to forget the device", func() bool { return k.Held() == 0 })
		})
	}
}

// A second keeper does not take the socket of one that answers.
func TestASecondKeeperLeavesALiveSocketAlone(t *testing.T) {
	ast := newFakeAsterisk(t)
	_, sock := startKeeper(t, ast, os.Getuid(), time.Minute)
	if !Answering(sock) {
		t.Fatal("the first keeper does not answer")
	}
	dead := filepath.Join(t.TempDir(), "dead")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: dead, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	_ = ln.Close()
	if Answering(dead) {
		t.Fatal("a dead socket file answers")
	}
}
