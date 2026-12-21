package sipws

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// hangUps records the devices whose calls the proxy ended.
type hangUps struct {
	mu  sync.Mutex
	got []string
}

func (h *hangUps) HangUpDevice(_ context.Context, id string) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.got = append(h.got, id)
	return 1, nil
}

func (h *hangUps) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.got)
}

// A client that is gone for good leaves no call up; one that may come back
// keeps it (#1834).
func TestOnlyAClientGoneForGoodHasItsCallsHungUp(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(t *testing.T, r *rig, c *websocket.Conn)
		want int
	}{
		{"the page went away", func(_ *testing.T, _ *rig, c *websocket.Conn) { _ = c.Close(websocket.StatusGoingAway, "") }, 1},
		{"the session ended", func(_ *testing.T, r *rig, _ *websocket.Conn) { r.sessions.ended.Store(true) }, 1},
		{"the device was disabled", func(_ *testing.T, r *rig, _ *websocket.Conn) { r.devices.SetDisabled(1, true) }, 1},
		{"the device was removed", func(_ *testing.T, r *rig, _ *websocket.Conn) { r.proxy.Drop("web1") }, 1},
		{"a refused message", func(t *testing.T, _ *rig, c *websocket.Conn) { send(t, c, "no SIP") }, 1},
		{"the client renews its socket", func(_ *testing.T, _ *rig, c *websocket.Conn) { _ = c.Close(CloseComingBack, "") }, 0},
		{"the client stops and hangs up itself", func(_ *testing.T, _ *rig, c *websocket.Conn) { _ = c.Close(websocket.StatusNormalClosure, "") }, 0},
		{"the network went away", func(_ *testing.T, _ *rig, c *websocket.Conn) { _ = c.CloseNow() }, 0},
		{"the server dropped it", func(_ *testing.T, r *rig, _ *websocket.Conn) { r.proxy.DropAll() }, 0},
		{"Asterisk closed its side", func(_ *testing.T, r *rig, _ *websocket.Conn) {
			_ = r.ast.last().Close(websocket.StatusNormalClosure, "")
		}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			calls := &hangUps{}
			r.proxy.EndCallsThrough(calls)
			conn, _ := r.dial("account-1", "web1")
			send(t, conn, register("dev-web1"))
			r.waitArrived(register("dev-web1"))
			// Answers the server's close
			go func() { _, _, _ = conn.Read(context.Background()) }()
			c.end(t, r, conn)
			// The socket leaves the open ones only after its calls were ended
			waitFor(t, func() bool { return r.proxy.Open() == 0 })
			if n := calls.count(); n != c.want {
				t.Fatalf("hung up %d times, want %d", n, c.want)
			}
		})
	}
}

// A newer socket of the device may carry the call already: the end of the
// older one touches nothing.
func TestAReplacedSocketLeavesTheCalls(t *testing.T) {
	r := newRig(t)
	calls := &hangUps{}
	r.proxy.EndCallsThrough(calls)
	first, _ := r.dial("account-1", "web1")
	_, _ = r.dial("account-1", "web1")
	if code := closeCode(t, first); code != CloseReplaced {
		t.Fatalf("close %d", code)
	}
	time.Sleep(50 * time.Millisecond)
	if n := calls.count(); n != 0 {
		t.Fatalf("hung up %d times", n)
	}
}

// An app says itself when it ends a call: its 1001 is a lost connection,
// while a session the server ended is final for it as for a browser.
func TestAnAppGoingAwayKeepsItsCalls(t *testing.T) {
	if got := goneReason("browser", true, true); got {
		t.Error("an app that goes away has its calls hung up")
	}
	if !goneReason("browser", true, false) || goneReason("browser", false, false) {
		t.Error("a browser's calls end when its page went away, and only then")
	}
	if !goneReason("signed_out", false, true) {
		t.Error("an app whose session ended keeps its calls up")
	}
}
