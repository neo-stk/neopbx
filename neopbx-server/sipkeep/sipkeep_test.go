package sipkeep

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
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
	ends   []chan struct{} // one for each of conns, closed when it ended
}

func newFakeAsterisk(t *testing.T) *fakeAsterisk {
	f := &fakeAsterisk{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{Subprotocol}})
		if err != nil {
			return
		}
		f.opened.Add(1)
		end := make(chan struct{})
		defer close(end)
		f.mu.Lock()
		f.conns, f.ends = append(f.conns, c), append(f.ends, end)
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

// newestEnd is closed when Asterisk's newest connection of now has ended.
func (f *fakeAsterisk) newestEnd() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ends[len(f.ends)-1]
}

func startKeeper(t *testing.T, ast *fakeAsterisk, peer int, park time.Duration) (*Keeper, string) {
	t.Helper()
	return startKeeperLogging(t, ast, peer, park, t.Logf)
}

func startKeeperLogging(t *testing.T, ast *fakeAsterisk, peer int, park time.Duration, logf func(string, ...any)) (*Keeper, string) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	k := &Keeper{Upstream: ast.url(), PeerUID: peer, ParkFor: park, Logf: logf}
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
			// This connection's own end: the one before it may still be
			// closing, so a count of all closes says nothing about it
			heldEnd := ast.newestEnd()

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
			select {
			case <-heldEnd:
			case <-time.After(30 * time.Second): // only against a hang
				t.Fatal("the held connection stays open")
			}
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

// logLines collects a keeper's log lines for a test.
type logLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *logLines) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

// has reports whether a line matches each pattern, in that order.
func (l *logLines) has(patterns ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := 0
	for _, line := range l.lines {
		if i < len(patterns) && regexp.MustCompile(patterns[i]).MatchString(line) {
			i++
		}
	}
	return i == len(patterns)
}

func (l *logLines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// The keeper names each of the server's sockets in its log: when it came,
// how long Asterisk took, its first message each way and how it ended, so
// a socket that hangs shows where (#2311).
func TestTheKeeperLogsEachSocketsWay(t *testing.T) {
	ast := newFakeAsterisk(t)
	var log logLines
	k, sock := startKeeperLogging(t, ast, os.Getuid(), time.Minute, log.logf)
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
	_ = c.Close(websocket.StatusNormalClosure, "")
	waitFor(t, "the keeper to forget the device", func() bool { return k.Held() == 0 })
	want := []string{`^device w1: socket 1 attached$`,
		`^device w1: socket 1: connected to Asterisk in \d+ ms$`,
		`^device w1: socket 1: first message to Asterisk after \d+ ms$`,
		`^device w1: socket 1: first message from Asterisk after \d+ ms$`,
		`^device w1: socket 1: the server side ended \(1000\) after \d+ ms$`,
		`^device w1: closed the connection to Asterisk: the browser left$`}
	// The lines are in this order whatever the timing: each is logged
	// before the step that can cause the next. Waits for them, bounded
	// only against a hang.
	for deadline := time.Now().Add(30 * time.Second); !log.has(want...); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the log of a socket:\n%s", log.String())
		}
	}
}

// An Asterisk that takes the connection but never answers the dial shows
// as such: the socket's "attached" line, then the give-up after the dial's
// time, never a silent wait (#2311).
func TestTheKeeperLogsADialThatHangs(t *testing.T) {
	stuck := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(stuck.Close)
	var log logLines
	_, sock := startKeeperLogging(t, &fakeAsterisk{srv: stuck}, os.Getuid(), time.Minute, log.logf)
	c, err := Dial(context.Background(), sock, "w1", "1:s1")
	if err != nil {
		t.Fatal(err)
	}
	if code := closeStatusOf(t, c); code != CloseAsterisk {
		t.Fatalf("the socket ended with %d", code)
	}
	if !log.has(`^device w1: socket 1 attached$`,
		`^WARN: device w1: socket 1: Asterisk's WebSocket transport does not answer after \d+ ms: `) {
		t.Errorf("the log of a hanging dial:\n%s", log.String())
	}
}

func closeStatusOf(t *testing.T, c *websocket.Conn) websocket.StatusCode {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		if _, _, err := c.Read(ctx); err != nil {
			return websocket.CloseStatus(err)
		}
	}
}

// startServing runs a keeper with a version and returns it, its socket and
// a channel closed when Serve returned.
func startServing(t *testing.T, ast *fakeAsterisk) (*Keeper, string, <-chan struct{}) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	k := &Keeper{Upstream: ast.url(), PeerUID: os.Getuid(), ParkFor: time.Minute, Logf: t.Logf, Version: "1.2.3"}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = k.Serve(ctx, ln); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	waitFor(t, "the keeper to answer", func() bool { _, err := StatusOf(context.Background(), sock); return err == nil })
	return k, sock, done
}

// The server asks its keepers every few seconds for as long as it runs.
func TestAskingAKeeperLeavesNoConnectionOpen(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var opened, open atomic.Int32
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) }),
		ConnState: func(_ net.Conn, s http.ConnState) {
			switch s {
			case http.StateNew:
				opened.Add(1)
				open.Add(1)
			case http.StateClosed:
				open.Add(-1)
			}
		},
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	for range 3 {
		if _, err := StatusOf(t.Context(), sock); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Drain(t.Context(), sock); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the connections to close", func() bool { return opened.Load() == 4 && open.Load() == 0 })
}

// The status says the build and the start, so the server can take the
// newest of two keepers (#2319).
func TestTheStatusSaysTheVersionAndTheStart(t *testing.T) {
	_, sock, _ := startServing(t, newFakeAsterisk(t))
	st, err := StatusOf(context.Background(), sock)
	if err != nil || st.Version != "1.2.3" || st.Started.IsZero() || st.Draining || st.Held != 0 {
		t.Fatalf("status %+v, %v", st, err)
	}
}

// The status says whether the keeper holds a device's connection for its
// owner, so the server attaches the device to that keeper (#2319).
func TestTheStatusSaysWhetherItHoldsADevice(t *testing.T) {
	_, sock, _ := startServing(t, newFakeAsterisk(t))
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
	for _, q := range []struct {
		device, owner string
		holds         bool
	}{{"w1", "1:s1", true}, {"w1", "1:s2", false}, {"w2", "1:s1", false}} {
		st, err := StatusFor(ctx, sock, q.device, q.owner)
		if err != nil || st.Holds != q.holds || st.Held != 1 {
			t.Errorf("%s for %s: %+v, %v", q.device, q.owner, st, err)
		}
	}
	if st, _ := StatusOf(ctx, sock); st.Holds {
		t.Errorf("a status without a device says it holds one: %+v", st)
	}
}

// After a restart the server learns which apps are to come back, and for how much
// longer their connection is held (#3247).
func TestTheKeeperSaysWhichAppsAreAway(t *testing.T) {
	k, sock, _ := startServing(t, newFakeAsterisk(t))
	ctx := context.Background()
	for _, device := range []string{"w1", "w2"} {
		c, err := Dial(ctx, sock, device, "1:s1")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Write(ctx, websocket.MessageText, []byte("REGISTER")); err != nil {
			t.Fatal(err)
		}
		read(t, c)
		if device == "w1" {
			if got := Parked(ctx, sock); len(got) != 0 {
				t.Errorf("an app that is there counts as away: %v", got)
			}
			_ = c.CloseNow()
		} else {
			defer c.CloseNow()
		}
	}
	waitFor(t, "the app that is away", func() bool { return len(Parked(ctx, sock)) == 1 })
	// The keeper of this test holds one for a minute; no server believes that
	if left := Parked(ctx, sock)["w1"]; left != ParkFor {
		t.Errorf("its connection is held for %v", left)
	}
	if left := k.parked()["w1"]; left < 50_000 || left > 60_000 {
		t.Errorf("the keeper says %d ms", left)
	}
	c, err := Dial(ctx, sock, "w1", "1:s1")
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	waitFor(t, "the app to be back", func() bool { return len(Parked(ctx, sock)) == 0 })
	if got := Parked(ctx, sock+"-none"); len(got) != 0 {
		t.Errorf("without a keeper: %v", got)
	}
}

// A keeper asked to drain while it holds nothing ends at once (#2319).
func TestADrainedKeeperWithoutConnectionsEnds(t *testing.T) {
	_, sock, done := startServing(t, newFakeAsterisk(t))
	st, err := Drain(context.Background(), sock)
	if err != nil || st.Held != 0 {
		t.Fatalf("drain %+v, %v", st, err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the drained keeper did not end")
	}
}

// A draining keeper keeps its connections, still takes an attach (the
// server falls back to it while the newer keeper does not answer), and
// ends once the last connection is gone (#2319).
func TestADrainingKeeperEndsWithItsLastConnection(t *testing.T) {
	ast := newFakeAsterisk(t)
	_, sock, done := startServing(t, ast)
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
	if st, err := Drain(ctx, sock); err != nil || st.Held != 1 || !st.Draining {
		t.Fatalf("drain %+v, %v", st, err)
	}
	// Still answering: another device attaches as a fallback
	c2, err := Dial(ctx, sock, "w2", "1:s1")
	if err != nil {
		t.Fatalf("a draining keeper refused an attach: %v", err)
	}
	if err := c2.Write(ctx, websocket.MessageText, []byte("REGISTER 2")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, c2); got != "ack REGISTER 2" {
		t.Fatalf("got %q", got)
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
	select {
	case <-done:
		t.Fatal("the keeper ended while it still held a connection")
	case <-time.After(300 * time.Millisecond):
	}
	_ = c2.Close(websocket.StatusNormalClosure, "")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the keeper did not end with its last connection")
	}
}

// A browser that goes again while the waiting messages are sent leaves the
// rest waiting, and only the rest counts.
func TestWhatWasSentWaitsNoMore(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_, _, _ = c.Read(r.Context())
		_ = c.CloseNow()
	}))
	defer srv.Close()
	c, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	// More than the sockets hold
	first, big := []byte("first"), make([]byte, 64<<20)
	h := &held{k: &Keeper{}, device: "w1", bufSize: len(first) + len(big),
		buf: []message{{websocket.MessageText, first}, {websocket.MessageBinary, big}}}
	h.attach(c, 1)
	if len(h.buf) != 1 || h.bufSize != len(big) {
		t.Errorf("%d messages with %d bytes wait, want 1 with %d", len(h.buf), h.bufSize, len(big))
	}
}
