package sipws

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
	"github.com/neo-stk/neopbx/neopbx-server/console/ws"
)

const guestUser = "gst-w1-1"

func invite(from, to, ruri string) string {
	return "INVITE " + ruri + " SIP/2.0\r\nVia: SIP/2.0/WSS x.invalid;branch=z9hG4bK1\r\nFrom: \"Pia\" <sip:" + from + "@pbx.example>;tag=f1\r\n" +
		"To: <sip:" + to + "@pbx.example>\r\nCall-ID: g1\r\nCSeq: 1 INVITE\r\nContent-Length: 0\r\n\r\n"
}

func TestGuestMessagesAreOnlyOneCall(t *testing.T) {
	ok := []string{
		"\r\n\r\n",
		invite(guestUser, "call", "sip:call@pbx.example"),
		"CANCEL sip:call@pbx.example SIP/2.0\r\nFrom: <sip:" + guestUser + "@pbx.example>;tag=f1\r\nTo: <sip:call@pbx.example>\r\nCall-ID: g1\r\n\r\n",
		"ACK sip:call@127.0.0.1 SIP/2.0\r\nFrom: <sip:" + guestUser + "@pbx.example>;tag=f1\r\nTo: <sip:call@pbx.example>;tag=a7\r\nCall-ID: g1\r\n\r\n",
		"BYE sip:call@127.0.0.1 SIP/2.0\r\nFrom: <sip:" + guestUser + "@pbx.example>;tag=f1\r\nTo: <sip:call@pbx.example>;tag=a7\r\nCall-ID: g1\r\n\r\n",
		"SIP/2.0 200 OK\r\nFrom: <sip:x@y>\r\nTo: <sip:" + guestUser + "@y>\r\n\r\n",
	}
	for _, m := range ok {
		if err := checkFromGuest([]byte(m), guestUser); err != nil {
			t.Errorf("refused %q: %v", m, err)
		}
	}
	bad := map[string]string{
		"another number":        invite(guestUser, "200", "sip:200@pbx.example"),
		"a number in the R-URI": invite(guestUser, "call", "sip:+493023125000@pbx.example"),
		"another slot":          invite("gst-w1-2", "call", "sip:call@pbx.example"),
		"a device":              invite("dev-7", "call", "sip:call@pbx.example"),
		"REGISTER":              "REGISTER sip:pbx.example SIP/2.0\r\nFrom: <sip:" + guestUser + "@pbx.example>;tag=a\r\nTo: <sip:" + guestUser + "@pbx.example>\r\n\r\n",
		"SUBSCRIBE":             "SUBSCRIBE sip:200@pbx.example SIP/2.0\r\nFrom: <sip:" + guestUser + "@pbx.example>;tag=a\r\nTo: <sip:200@pbx.example>\r\n\r\n",
		"MESSAGE":               "MESSAGE sip:200@pbx.example SIP/2.0\r\nFrom: <sip:" + guestUser + "@pbx.example>;tag=a\r\nTo: <sip:200@pbx.example>\r\n\r\n",
		"REFER in the call":     "REFER sip:call@127.0.0.1 SIP/2.0\r\nFrom: <sip:" + guestUser + "@pbx.example>;tag=f1\r\nTo: <sip:call@pbx.example>;tag=a7\r\nRefer-To: <sip:200@pbx.example>\r\n\r\n",
		"credentials":           strings.Replace(invite(guestUser, "call", "sip:call@pbx.example"), "Content-Length", "Authorization: Digest username=\""+guestUser+"\"\r\nContent-Length", 1),
		"a bare LF":             "INVITE sip:call@pbx.example SIP/2.0\r\nFrom: <sip:" + guestUser + "@pbx.example>;tag=f1\nTo: <sip:200@pbx.example>\r\nTo: <sip:call@pbx.example>\r\n\r\n",
		"To twice":              "INVITE sip:call@pbx.example SIP/2.0\r\nFrom: <sip:" + guestUser + "@pbx.example>;tag=f1\r\nTo: <sip:call@pbx.example>\r\nt: <sip:200@pbx.example>\r\n\r\n",
		"a BYE of another From": "BYE sip:call@127.0.0.1 SIP/2.0\r\nFrom: <sip:dev-7@pbx.example>;tag=f1\r\nTo: <sip:call@pbx.example>;tag=a7\r\n\r\n",
	}
	for what, m := range bad {
		if err := checkFromGuest([]byte(m), guestUser); err == nil {
			t.Errorf("%s passed", what)
		}
	}
}

// grantsFake hands out one grant for one token and origin.
type grantsFake struct {
	mu       sync.Mutex
	token    string
	origin   string
	opened   bool
	done     chan struct{}
	released chan struct{}
}

type fakeCall struct{ g *grantsFake }

func (c fakeCall) SIPUser() string        { return guestUser }
func (c fakeCall) Ended() <-chan struct{} { return c.g.done }
func (c fakeCall) Longest() time.Duration { return time.Minute }
func (c fakeCall) Release()               { close(c.g.released) }

func (g *grantsFake) OpenGuest(_ context.Context, token, origin, _ string) (GuestCall, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if token != g.token || g.opened {
		return nil, errors.New("no grant")
	}
	if origin != g.origin {
		return nil, errors.New("other origin")
	}
	g.opened = true
	return fakeCall{g}, nil
}

type guestRig struct {
	t      *testing.T
	ast    *fakeAsterisk
	grants *grantsFake
	srv    *httptest.Server
	guests *Guests
}

func newGuestRig(t *testing.T) *guestRig {
	r := &guestRig{t: t, ast: newFakeAsterisk(t), grants: &grantsFake{token: "npv_grant", origin: "https://www.fernhill.example",
		done: make(chan struct{}), released: make(chan struct{})}}
	reg := ws.New(ws.Options{})
	d := &kit.Deps{Router: kit.NewRouter(), Sockets: reg}
	p := Register(d, nil, Options{Upstream: r.ast.url(), Sessions: &fakeSessions{}})
	r.guests = RegisterGuests(p, r.grants, "")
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

func (r *guestRig) dial(origin, token string) (*websocket.Conn, int) {
	r.t.Helper()
	h := http.Header{}
	if origin != "" {
		h.Set("Origin", origin)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(r.srv.URL, "http")+GuestPath+"?grant="+token,
		&websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{"sip"}})
	if err != nil {
		if resp == nil {
			r.t.Fatal(err)
		}
		return nil, resp.StatusCode
	}
	r.t.Cleanup(func() { _ = c.CloseNow() })
	return c, http.StatusSwitchingProtocols
}

func TestGuestSocketOpensOnceForItsOrigin(t *testing.T) {
	r := newGuestRig(t)
	for _, origin := range []string{"", "https://evil.example", r.srv.URL} {
		if _, status := r.dial(origin, "npv_grant"); status != http.StatusForbidden {
			t.Errorf("origin %q: %d", origin, status)
		}
	}
	if _, status := r.dial("https://www.fernhill.example", "npv_other"); status != http.StatusForbidden {
		t.Errorf("another token: %d", status)
	}
	c, status := r.dial("https://www.fernhill.example", "npv_grant")
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("the grant: %d", status)
	}
	if _, status := r.dial("https://www.fernhill.example", "npv_grant"); status != http.StatusForbidden {
		t.Errorf("the grant a second time: %d", status)
	}
	msg := invite(guestUser, "call", "sip:call@pbx.example")
	send(t, c, msg)
	select {
	case got := <-r.ast.arrived:
		if got != msg {
			t.Fatalf("Asterisk got %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the INVITE did not reach Asterisk")
	}
	// A request for another number closes the socket.
	send(t, c, invite(guestUser, "200", "sip:200@pbx.example"))
	if code := closeCode(t, c); code != ClosePolicy {
		t.Errorf("close %d", code)
	}
	select {
	case <-r.grants.released:
	case <-time.After(5 * time.Second):
		t.Fatal("the grant was not released")
	}
	if got := r.ast.received(); len(got) != 1 {
		t.Errorf("Asterisk got %d messages", len(got))
	}
}

func TestGuestSocketEndsWithTheCallAndWithoutOne(t *testing.T) {
	r := newGuestRig(t)
	c, _ := r.dial("https://www.fernhill.example", "npv_grant")
	send(t, c, invite(guestUser, "call", "sip:call@pbx.example"))
	<-r.ast.arrived
	close(r.grants.done)
	if code := closeCode(t, c); code != websocket.StatusNormalClosure {
		t.Errorf("close after the call %d", code)
	}

	r2 := newGuestRig(t)
	r2.guests.SetInviteWithin(100 * time.Millisecond)
	c2, _ := r2.dial("https://www.fernhill.example", "npv_grant")
	if code := closeCode(t, c2); code != websocket.StatusNormalClosure {
		t.Errorf("close without a call %d", code)
	}
	if got := r2.ast.received(); len(got) != 0 {
		t.Errorf("Asterisk got %v", got)
	}
}
