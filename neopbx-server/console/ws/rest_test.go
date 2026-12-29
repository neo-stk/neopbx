package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// beat is these tests' PingInterval: at rest a socket is silent for 2.5 of it,
// and an unanswered check ends it after one.
const beat = 200 * time.Millisecond

// phone is one client's socket: what the server holds of it, and its pings.
type phone struct {
	conn   *Conn
	client *websocket.Conn
	pings  atomic.Int32
	// held, while set, is a line that stands still: what comes waits until it is closed
	held atomic.Pointer[chan struct{}]
}

type restRig struct {
	t     *testing.T
	srv   *httptest.Server
	conns chan *Conn
}

func newRestRig(t *testing.T) *restRig {
	r := &restRig{t: t, conns: make(chan *Conn, 1)}
	reg := New(Options{Subject: func(*http.Request) string { return "ada" }, Heartbeat: beat})
	reg.Handle("/ws/{session}", func(u *Upgrade) {
		conn, ok := u.Accept(AcceptOptions{Kind: "phone", Session: strings.TrimPrefix(u.R.PathValue("session"), "none")})
		if !ok {
			return
		}
		defer conn.Wait()
		r.conns <- conn
		_ = conn.Discard()
	})
	r.srv = server(t, reg)
	return r
}

func (r *restRig) open(session string, header http.Header) *phone {
	r.t.Helper()
	p := &phone{}
	c, _, err := websocket.Dial(r.t.Context(), "ws"+strings.TrimPrefix(r.srv.URL, "http")+"/ws/"+session, &websocket.DialOptions{
		HTTPHeader: header,
		OnPingReceived: func(context.Context, []byte) bool {
			p.pings.Add(1)
			if held := p.held.Load(); held != nil {
				select {
				case <-*held:
				case <-r.t.Context().Done():
				}
			}
			return true
		},
	})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _ = c.CloseNow() })
	c.CloseRead(context.Background())
	p.client, p.conn = c, <-r.conns
	return p
}

// during counts each phone's pings while f runs and for d after it.
func during(d time.Duration, f func(), phones ...*phone) []int32 {
	before := make([]int32, len(phones))
	for i, p := range phones {
		before[i] = p.pings.Load()
	}
	f()
	time.Sleep(d)
	for i, p := range phones {
		before[i] = p.pings.Load() - before[i]
	}
	return before
}

func TestARestingAppIsPingedOnlyWithAsterisksCheck(t *testing.T) {
	r := newRestRig(t)
	live, sip, other := r.open("app-1", nil), r.open("app-1", nil), r.open("app-2", nil)
	proxied := r.open("app-1", http.Header{"X-Forwarded-For": {"203.0.113.7"}})
	live.conn.Rest(true)
	late := r.open("app-1", nil)

	n := during(2*beat+beat/4, func() {}, live, sip, late, other, proxied)
	if n[0]+n[1]+n[2] != 0 {
		t.Errorf("at rest the app's sockets got %v pings without a check", n[:3])
	}
	if n[3] == 0 || n[4] == 0 {
		t.Errorf("another app got %d pings, a socket behind a proxy %d: want them as ever", n[3], n[4])
	}
	if n := during(beat, sip.conn.Checked, live, sip, late); n[0] != 1 || n[1] != 1 || n[2] != 1 {
		t.Errorf("with a check: %v pings, want one each", n)
	}
	// Without a check for longer than between two, each asks by itself
	if n := during(2*beat, func() {}, live, sip); n[0] == 0 || n[1] == 0 {
		t.Errorf("no check for long: %v pings", n)
	}
	if n := during(2*beat+beat/2, func() { live.conn.Rest(false) }, live, sip); n[0] < 2 || n[1] < 2 {
		t.Errorf("no longer at rest: %v pings, want one every interval", n)
	}
}

func TestARestingAppWhoseLineIsGoneIsDroppedAfterTwoIntervals(t *testing.T) {
	r := newRestRig(t)
	live, gone, back := r.open("app-1", nil), r.open("app-1", nil), r.open("app-1", nil)
	live.conn.Rest(true)
	never, soon := make(chan struct{}), make(chan struct{})
	gone.held.Store(&never)
	back.held.Store(&soon)
	gone.conn.Checked()
	// Without reception for longer than one interval: it keeps its connection
	time.Sleep(beat + beat/4)
	back.held.Store(nil)
	close(soon)
	select {
	case <-gone.conn.Context().Done():
	case <-time.After(beat + beat/2):
		t.Fatal("still there after more than two intervals")
	}
	if !gone.conn.HeartbeatLost() {
		t.Error("it did not end for its silence")
	}
	if n := during(beat/2, func() { live.conn.Checked() }, back); !back.conn.Open() || n[0] == 0 {
		t.Errorf("the one that answers again: open %v, %v pings", back.conn.Open(), n)
	}
}

func TestTheRestEndsWithTheSocketThatSaidIt(t *testing.T) {
	r := newRestRig(t)
	live, sip, plain := r.open("app-1", nil), r.open("app-1", nil), r.open("none", nil)
	live.conn.Rest(true)
	plain.conn.Rest(true)

	// The app's next connection takes it back, while the one before is still there
	next := r.open("app-1", nil)
	next.conn.Rest(false)
	if n := during(2*beat+beat/2, func() {}, live, sip); n[0] < 2 || n[1] < 2 {
		t.Errorf("taken back by a newer socket: %v pings, want one every interval", n)
	}
	// And one that says it after another did so holds it alone
	live.conn.Rest(true)
	next.conn.Rest(true)
	_ = live.client.CloseNow()
	<-live.conn.Context().Done()
	if n := during(beat+beat/2, func() {}, sip); n[0] != 0 || !sip.conn.Resting() {
		t.Errorf("the older socket's end ended the rest the newer one said: %v pings", n)
	}
	live = next
	_ = live.client.CloseNow()
	<-live.conn.Context().Done()
	if n := during(2*beat+beat/2, func() {}, sip, plain); n[0] < 2 || n[1] < 2 {
		t.Errorf("%v pings, want one every interval", n)
	}
}
