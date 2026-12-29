package sipws

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
)

// appsToo hands an app's session the devices of its account.
type appsToo struct {
	*MemoryDevices
	appDevices
}

func (d appsToo) AppDevice(ctx context.Context, sess appsession.Session, id string) (Device, error) {
	return d.Device(ctx, sess.AccountID, id)
}

// dialApp opens the socket of the device web1 as the phone app does.
func dialApp(t *testing.T, r *rig, onPing func(context.Context, []byte) bool) *websocket.Conn {
	t.Helper()
	r.proxy.devices = appsToo{MemoryDevices: r.devices}
	c, _, err := websocket.Dial(t.Context(), "ws"+r.srv.URL[len("http"):]+Path+"?device=web1", &websocket.DialOptions{
		HTTPHeader:     map[string][]string{"Cookie": {"neopbx_session=app-1"}, "Origin": {r.srv.URL}},
		Subprotocols:   []string{Subprotocol},
		OnPingReceived: onPing,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

// A resting app says nothing between two of Asterisk's checks. It counts as silent,
// and would get a wake besides the ringing, only when it missed one.
func TestARestingPhoneAppIsNotSilentBetweenTwoChecks(t *testing.T) {
	var ahead atomic.Int64
	r := newRigWith(t, func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) })
	c := dialApp(t, r, nil)
	send(t, c, "\r\n\r\n")
	r.waitArrived("\r\n\r\n")
	r.proxy.mu.Lock()
	conn := r.proxy.open["web1"].browser
	r.proxy.mu.Unlock()
	for _, s := range []struct {
		after  time.Duration
		rests  bool
		silent bool
	}{{59 * time.Second, false, true}, {90 * time.Second, true, false}, {110 * time.Second, true, true}} {
		conn.Rest(s.rests)
		ahead.Store(int64(s.after))
		if got := r.proxy.Silent("web1"); got != s.silent {
			t.Errorf("%s after its last word, resting %v: silent %v", s.after, s.rests, got)
		}
	}
}

// While the phone app rests, Asterisk's check reaches it with the socket's ping,
// and Asterisk's keep-alive does not (#3235).
func TestARestingPhoneAppIsWokenOnlyByAsterisksCheck(t *testing.T) {
	r := newRigBeating(t, nil, time.Hour)
	var pings atomic.Int32
	c := dialApp(t, r, func(context.Context, []byte) bool { pings.Add(1); return true })
	got := make(chan string, 8)
	go func() {
		for {
			_, b, err := c.Read(t.Context())
			if err != nil {
				return
			}
			got <- string(b)
		}
	}()
	arrives := func(want string) {
		t.Helper()
		select {
		case b := <-got:
			if b != want {
				t.Fatalf("the app got %q, want %q", b, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("the app did not get %q", want)
		}
	}
	const keepAlive, check = "\r\n\r\n", "OPTIONS sip:dev-web1@x SIP/2.0\r\nCall-ID: q\r\nCSeq: 1 OPTIONS\r\n\r\n"
	send(t, c, keepAlive)
	r.waitArrived(keepAlive)
	toBrowser(t, r, keepAlive)
	arrives(keepAlive)
	toBrowser(t, r, check)
	arrives(check)
	r.proxy.mu.Lock()
	conn := r.proxy.open["web1"].browser
	r.proxy.mu.Unlock()
	conn.Rest(true)
	toBrowser(t, r, keepAlive)
	toBrowser(t, r, check)
	arrives(check)
	waitFor(t, func() bool { return pings.Load() == 1 })
	conn.Rest(false)
	toBrowser(t, r, keepAlive)
	arrives(keepAlive)
}
