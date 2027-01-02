package sipws

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// hangUps records the devices whose calls the proxy ended.
type hangUps struct {
	mu        sync.Mutex
	got       []string
	invites   []string
	others    int
	emergency map[string]engine.EmergencyDevice
	// lost are the devices whose calls wait on hold
	lost []string
	// back are the devices whose socket was attached
	back []string
}

func (h *hangUps) HangUpDevice(_ context.Context, id string, invites []string) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.got = append(h.got, id)
	h.invites = append(h.invites, invites...)
	return 1, nil
}

func (h *hangUps) HoldLost(_ context.Context, id string) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lost = append(h.lost, id)
	return 1, nil
}

func (h *hangUps) EndOtherCalls(context.Context, string, []string) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.others++
	return 1, nil
}

// otherEnds is how often the other calls of a kept device were ended.
func (h *hangUps) otherEnds() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.others
}

func (h *hangUps) EmergencyDevices(context.Context) (map[string]engine.EmergencyDevice, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return maps.Clone(h.emergency), nil
}

func (h *hangUps) KeptLogin(context.Context, string) (pbx.KeptLogin, bool) {
	return pbx.KeptLogin{}, false
}

func (h *hangUps) DeviceBack(deviceID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.back = append(h.back, deviceID)
}

// setEmergency says which devices stay for an emergency call.
func (h *hangUps) setEmergency(devices map[string]engine.EmergencyDevice) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.emergency = devices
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
		{"the page unloaded", func(_ *testing.T, _ *rig, c *websocket.Conn) { _ = c.Close(CloseLeaving, "") }, 1},
		{"the client went away", func(_ *testing.T, _ *rig, c *websocket.Conn) { _ = c.Close(websocket.StatusGoingAway, "") }, 1},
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
			r.proxy.leavingWait, r.proxy.goingAwayWait = time.Millisecond, time.Millisecond
			conn, _ := r.dial("account-1", "web1")
			send(t, conn, register("dev-web1"))
			r.waitArrived(register("dev-web1"))
			// Answers the server's close
			go func() { _, _, _ = conn.Read(context.Background()) }()
			c.end(t, r, conn)
			waitFor(t, func() bool { return r.proxy.Open() == 0 })
			if c.want > 0 {
				waitFor(t, func() bool { return calls.count() > 0 })
			}
			time.Sleep(20 * time.Millisecond)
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
	// The dial returns before the server holds the socket; without the
	// wait the second could be held first and the first replace it
	waitFor(t, func() bool { return r.proxy.Open() == 1 })
	_, _ = r.dial("account-1", "web1")
	if code := closeCode(t, first); code != CloseReplaced {
		t.Fatalf("close %d", code)
	}
	time.Sleep(50 * time.Millisecond)
	if n := calls.count(); n != 0 {
		t.Fatalf("hung up %d times", n)
	}
}

// A reload closes with 4014 or 1001, and so does a page that stays: Firefox
// sends 1001 when a link turns into a download, and Caddy for every socket
// when it reloads. A device that is back in time keeps its calls, also when
// its new socket then drops.
func TestADeviceThatComesBackKeepsItsCalls(t *testing.T) {
	for _, code := range []websocket.StatusCode{CloseLeaving, websocket.StatusGoingAway} {
		r := newRig(t)
		calls := &hangUps{}
		r.proxy.EndCallsThrough(calls)
		r.proxy.leavingWait, r.proxy.goingAwayWait = 300*time.Millisecond, 300*time.Millisecond
		first, _ := r.dial("account-1", "web1")
		// Held by the server, or the wait for its end below is over at once
		waitFor(t, func() bool { return r.proxy.Open() == 1 })
		_ = first.Close(code, "")
		waitFor(t, func() bool { return r.proxy.Open() == 0 })
		second, _ := r.dial("account-1", "web1")
		_ = second.CloseNow()
		time.Sleep(500 * time.Millisecond)
		if n := calls.count(); n != 0 {
			t.Errorf("close %d: hung up %d times", code, n)
		}
		// Only a page that says it goes has its calls wait on hold: another may
		// be there still, with its sound
		calls.mu.Lock()
		if want := map[websocket.StatusCode]int{CloseLeaving: 1}[code]; len(calls.lost) != want {
			t.Errorf("close %d: calls on hold for %v, want %d", code, calls.lost, want)
		}
		calls.mu.Unlock()
	}
}

// The web caller tries for 30 seconds to bring a call back; a page that
// unloaded cannot. An app says itself when it ends a call.
func TestHowLongACallWaitsForItsDevice(t *testing.T) {
	p := newRig(t).proxy
	for _, c := range []struct {
		code websocket.StatusCode
		app  bool
		want time.Duration
	}{
		{CloseLeaving, false, 5 * time.Second},
		{websocket.StatusGoingAway, false, 30 * time.Second},
		{websocket.StatusGoingAway, true, 0},
		{websocket.StatusNormalClosure, false, 0},
		{-1, false, 0},
	} {
		if got := p.awayWait(c.code, c.app); got != c.want {
			t.Errorf("close %d, app %v: waits %s, want %s", c.code, c.app, got, c.want)
		}
	}
}

// A call that went out just before its client left may not be in the engine
// yet: the engine gets the Call-ID of each INVITE nobody answered (#2599).
func TestTheEngineHearsOfTheINVITEsThatWereOnTheirWay(t *testing.T) {
	r := newRig(t)
	calls := &hangUps{}
	r.proxy.EndCallsThrough(calls)
	r.proxy.leavingWait = time.Millisecond
	conn, _ := r.dial("account-1", "web1")
	for _, id := range []string{"refused", "open"} {
		msg := "INVITE sip:202@pbx.example SIP/2.0\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: <sip:202@pbx.example>\r\nCall-ID: " + id + "\r\nCSeq: 1 INVITE\r\n\r\n"
		send(t, conn, msg)
		r.waitArrived(msg)
	}
	answer := "SIP/2.0 486 Busy Here\r\nCall-ID: refused\r\nCSeq: 1 INVITE\r\n\r\n"
	if err := r.ast.last().Write(context.Background(), websocket.MessageText, []byte(answer)); err != nil {
		t.Fatal(err)
	}
	if _, got, err := conn.Read(context.Background()); err != nil || string(got) != answer {
		t.Fatalf("%q, %v", got, err)
	}
	_ = conn.Close(CloseLeaving, "")
	waitFor(t, func() bool { return calls.count() == 1 })
	if len(calls.invites) != 1 || calls.invites[0] != "open" {
		t.Fatalf("the engine heard of %v", calls.invites)
	}
}

// A page that stays after a bare 1001 (a download in Firefox, a proxy that
// reloads) or a reload is back in time: the call it is still setting up is
// not hung up, neither at the close nor later.
func TestADeviceThatComesBackKeepsTheCallItIsSettingUp(t *testing.T) {
	for _, code := range []websocket.StatusCode{CloseLeaving, websocket.StatusGoingAway} {
		r := newRig(t)
		calls := &hangUps{}
		r.proxy.EndCallsThrough(calls)
		r.proxy.leavingWait, r.proxy.goingAwayWait = 300*time.Millisecond, 300*time.Millisecond
		first, _ := r.dial("account-1", "web1")
		msg := "INVITE sip:202@pbx.example SIP/2.0\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: <sip:202@pbx.example>\r\nCall-ID: open\r\nCSeq: 1 INVITE\r\n\r\n"
		send(t, first, msg)
		r.waitArrived(msg)
		_ = first.Close(code, "")
		waitFor(t, func() bool { return r.proxy.Open() == 0 })
		if n := calls.count(); n != 0 {
			t.Fatalf("close %d: hung up at the close", code)
		}
		_, _ = r.dial("account-1", "web1")
		time.Sleep(500 * time.Millisecond)
		if n := calls.count(); n != 0 || len(calls.invites) != 0 {
			t.Errorf("close %d: hung up %d times, the engine heard of %v", code, n, calls.invites)
		}
	}
}

// Each socket that reached Asterisk says that its device is back, so Asterisk
// checks an app it gave up while the server was away (#3247).
func TestASocketThatIsAttachedSaysItsDeviceIsBack(t *testing.T) {
	r := newRig(t)
	calls := &hangUps{}
	r.proxy.EndCallsThrough(calls)
	for n := 1; n <= 2; n++ {
		c, _ := r.dial("account-1", "web1")
		waitFor(t, func() bool {
			calls.mu.Lock()
			defer calls.mu.Unlock()
			return slices.Equal(calls.back, slices.Repeat([]string{"web1"}, n))
		})
		_ = c.CloseNow()
	}
}

// Asterisk's check went to a device whose line stood still, and gave up after 3
// seconds. Its answer says that the line goes on, with the same socket and the
// same registration, so the device is back then and not a minute later (#3299).
func TestADeviceThatAnswersACheckTooLateIsBack(t *testing.T) {
	var ahead atomic.Int64
	r := newRigWith(t, func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) })
	calls := &hangUps{}
	r.proxy.EndCallsThrough(calls)
	c, status := r.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	back := func() int {
		calls.mu.Lock()
		defer calls.mu.Unlock()
		return len(calls.back)
	}
	waitFor(t, func() bool { return back() == 1 && r.ast.sockets() > 0 })
	for i, s := range []struct {
		name string
		wait time.Duration // from the check to its answer
		ask  bool          // the server saw the check
		want int
	}{
		{"in time", 2 * time.Second, true, 1},
		{"too late", 50 * time.Second, true, 2},
		{"too late again, right after", 4 * time.Second, true, 2},
		{"in time, later", time.Second, true, 2},
		{"to a check it was asked before this socket", 40 * time.Second, false, 3},
	} {
		tail := fmt.Sprintf("Call-ID: q%d\r\nCSeq: %d OPTIONS\r\n\r\n", i, i+1)
		if s.ask {
			check := "OPTIONS sip:dev-web1@x SIP/2.0\r\n" + tail
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			if err := r.ast.last().Write(ctx, websocket.MessageText, []byte(check)); err != nil {
				t.Fatal(err)
			}
			if _, got, err := c.Read(ctx); err != nil || string(got) != check {
				t.Fatalf("%s: the client got %q, %v", s.name, got, err)
			}
			cancel()
		}
		ahead.Add(int64(s.wait))
		answer := "SIP/2.0 200 OK\r\n" + tail
		send(t, c, answer)
		r.waitArrived(answer)
		// What follows the answer is handled after it
		send(t, c, "\r\n\r\n")
		r.waitArrived("\r\n\r\n")
		if n := back(); n != s.want {
			t.Errorf("%s: said %d times that it is back, want %d", s.name, n, s.want)
		}
	}
}
