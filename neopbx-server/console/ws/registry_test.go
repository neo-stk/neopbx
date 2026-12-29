package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func server(t *testing.T, reg *Registry) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reg.Serves(r) {
			reg.ServeHTTP(w, r)
			return
		}
		http.Error(w, "pipeline", http.StatusTeapot)
	}))
	t.Cleanup(func() {
		reg.Close(5 * time.Second)
		srv.Close()
	})
	return srv
}

func echo(u *Upgrade) {
	if !u.CheckOrigin() {
		return
	}
	if u.Subject() == "" {
		u.Refuse(http.StatusUnauthorized)
		return
	}
	conn, ok := u.Accept(AcceptOptions{Kind: "echo"})
	if !ok {
		return
	}
	defer conn.Wait()
	for {
		binary, data, err := conn.Read()
		if err != nil {
			return
		}
		conn.Send(binary, data)
	}
}

func dial(t *testing.T, srv *httptest.Server, path string, header http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+path, &websocket.DialOptions{HTTPHeader: header})
}

func TestARegisteredSocketEchoesForASignedInPerson(t *testing.T) {
	reg := New(Options{Subject: func(r *http.Request) string { return r.Header.Get("X-Who") }})
	reg.Handle("/ws/echo/{id}", echo)
	srv := server(t, reg)

	c, _, err := dial(t, srv, "/ws/echo/1", http.Header{"X-Who": {"ada"}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	_, got, err := c.Read(ctx)
	if err != nil || string(got) != "hello" {
		t.Fatalf("read %q, %v", got, err)
	}
	if reg.Count() != 1 {
		t.Errorf("Count = %d", reg.Count())
	}
}

func TestRefusals(t *testing.T) {
	reg := New(Options{
		Subject: func(r *http.Request) string { return r.Header.Get("X-Who") },
		Origins: OriginPolicy{Allowed: []string{"https://wallboard.example.com"}},
	})
	reg.Handle("/ws/echo/{id}", echo)
	srv := server(t, reg)

	if _, res, err := dial(t, srv, "/ws/echo/1", nil); err == nil || res == nil || res.StatusCode != http.StatusUnauthorized {
		t.Errorf("nobody signed in: %v, %v", res, err)
	}
	bad := http.Header{"X-Who": {"ada"}, "Origin": {"https://evil.example.com"}}
	if _, res, err := dial(t, srv, "/ws/echo/1", bad); err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		t.Errorf("another site's page: %v, %v", res, err)
	}
	good := http.Header{"X-Who": {"ada"}, "Origin": {"https://wallboard.example.com"}}
	if c, _, err := dial(t, srv, "/ws/echo/1", good); err != nil {
		t.Errorf("an allowed origin: %v", err)
	} else {
		c.CloseNow()
	}
	// A path nobody registered goes on to the pipeline
	if _, res, err := dial(t, srv, "/ws/other", nil); err == nil || res == nil || res.StatusCode != http.StatusTeapot {
		t.Errorf("unregistered path: %v, %v", res, err)
	}
}

// A handler that accepts without calling CheckOrigin still gets the
// origin policy: a page of another site is refused.
func TestAcceptChecksTheOriginItself(t *testing.T) {
	reg := New(Options{Subject: func(*http.Request) string { return "ada" }})
	reg.Handle("/ws/plain", func(u *Upgrade) {
		conn, ok := u.Accept(AcceptOptions{Kind: "plain"})
		if !ok {
			return
		}
		defer conn.Wait()
		_ = conn.Discard()
	})
	srv := server(t, reg)
	bad := http.Header{"Origin": {"https://evil.example.com"}}
	if c, res, err := dial(t, srv, "/ws/plain", bad); err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		if c != nil {
			c.CloseNow()
		}
		t.Errorf("another site's page: %v, %v", res, err)
	}
	if c, _, err := dial(t, srv, "/ws/plain", nil); err != nil {
		t.Errorf("no origin: %v", err)
	} else {
		c.CloseNow()
	}
}

func TestOriginPolicy(t *testing.T) {
	p := OriginPolicy{Allowed: []string{"https://a.example.com/"}}
	for origin, want := range map[string]bool{
		"":                         true,
		"https://pbx.example.com":  true,
		"http://PBX.example.com":   true,
		"https://a.example.com":    true,
		"https://evil.example.com": false,
		"null":                     false,
	} {
		r := httptest.NewRequest("GET", "http://pbx.example.com/ws/live", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if got, _ := p.Allow(r); got != want {
			t.Errorf("origin %q: %v, want %v", origin, got, want)
		}
	}
}

// On a server browsers reach over https the page at http://<host> is another
// one. An https page always passes: behind a proxy the request may look like
// plain http.
func TestOriginPolicyOfAnHTTPSServer(t *testing.T) {
	over := func(yes bool) func(*http.Request, string) bool {
		return func(*http.Request, string) bool { return yes }
	}
	for name, c := range map[string]struct {
		url         string
		p           OriginPolicy
		http, https bool
	}{
		"TLS at the server":     {"https://pbx.example.com/ws/live", OriginPolicy{}, false, true},
		"TLS at a proxy":        {"http://pbx.example.com/ws/live", OriginPolicy{HTTPS: over(true)}, false, true},
		"plain http":            {"http://pbx.example.com/ws/live", OriginPolicy{HTTPS: over(false)}, true, true},
		"plain http in Allowed": {"https://pbx.example.com/ws/live", OriginPolicy{Allowed: []string{"http://pbx.example.com"}}, true, true},
	} {
		for origin, want := range map[string]bool{"http://pbx.example.com": c.http, "https://pbx.example.com": c.https} {
			r := httptest.NewRequest("GET", c.url, nil)
			r.Header.Set("Origin", origin)
			if got, _ := c.p.Allow(r); got != want {
				t.Errorf("%s, origin %s: %v, want %v", name, origin, got, want)
			}
		}
	}
}

func TestAPersonsOldestSocketOfAKindIsClosedOverTheLimit(t *testing.T) {
	reg := New(Options{Subject: func(r *http.Request) string { return "ada" }})
	reg.Handle("/ws/echo", echo)
	srv := server(t, reg)
	var conns []*websocket.Conn
	for i := 0; i <= MaxPerSubject; i++ {
		c, _, err := dial(t, srv, "/ws/echo", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		conns = append(conns, c)
		// The handler has to have taken the socket before the next one
		deadline := time.Now().Add(5 * time.Second)
		for reg.Count() < min(i+1, MaxPerSubject) && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := conns[0].Read(ctx)
	if websocket.CloseStatus(err) != CloseReplaced {
		t.Errorf("the oldest socket ended with %v, want close %d", err, CloseReplaced)
	}
}

func TestAPeerThatStopsAnsweringPingsIsDropped(t *testing.T) {
	ended := make(chan struct{})
	reg := New(Options{Subject: func(*http.Request) string { return "ada" }, Heartbeat: 50 * time.Millisecond})
	reg.Handle("/ws/quiet", func(u *Upgrade) {
		conn, ok := u.Accept(AcceptOptions{Kind: "quiet"})
		if !ok {
			return
		}
		_ = conn.Discard()
		conn.Wait()
		close(ended)
	})
	srv := server(t, reg)
	// The client never reads, so it never answers a ping
	c, _, err := dial(t, srv, "/ws/quiet", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the socket of a silent peer stayed open")
	}
}

// A resting phone holds two sockets, and each ping on its own wakes it.
func TestAPersonsSocketsArePingedAtTheSameMoments(t *testing.T) {
	const every = 30 * time.Second
	moments := map[time.Duration]bool{}
	for _, who := range []string{"account:1", "account:2", "account:3", "account:4"} {
		var first time.Duration
		for i, opened := range []time.Duration{0, 1, 7 * time.Second, every, 100*time.Hour + 29*time.Second} {
			wait := firstPing(who, opened, every)
			if wait <= 0 || wait > every {
				t.Errorf("%s, opened after %v: the first ping after %v, want within %v", who, opened, wait, every)
			}
			at := (opened + wait) % every
			if i == 0 {
				first = at
			}
			if at != first {
				t.Errorf("%s, opened after %v: pinged at %v of each %v, its other socket at %v", who, opened, at, every, first)
			}
		}
		moments[first] = true
	}
	if len(moments) != 4 {
		t.Errorf("4 people share %d moments, so everybody would be pinged at once", len(moments))
	}
}

func TestCloseEndsTheSockets(t *testing.T) {
	reg := New(Options{Subject: func(*http.Request) string { return "ada" }})
	reg.Handle("/ws/echo", echo)
	srv := httptest.NewServer(reg)
	defer srv.Close()
	c, _, err := dial(t, srv, "/ws/echo", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	time.Sleep(50 * time.Millisecond)
	if !reg.Close(5 * time.Second) {
		t.Fatal("Close did not end the handler")
	}
	if _, res, err := dial(t, srv, "/ws/echo", nil); err == nil || res == nil || res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("after Close: %v, %v", res, err)
	}
}

// A server that stops tells its clients so (1001, going away): the apps
// reconnect at once and keep the phone ready instead of taking it for a
// lost network (#2311).
func TestAStoppingServerSaysItGoesAway(t *testing.T) {
	reg := New(Options{Subject: func(*http.Request) string { return "ada" }})
	reg.Handle("/ws/echo", echo)
	srv := httptest.NewServer(reg)
	defer srv.Close()
	c, _, err := dial(t, srv, "/ws/echo", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	time.Sleep(50 * time.Millisecond)
	read := make(chan error, 1)
	go func() {
		_, _, err := c.Read(context.Background())
		read <- err
	}()
	start := time.Now()
	if !reg.Close(5 * time.Second) {
		t.Fatal("Close did not end the handler")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the stop waited %v for the socket", took)
	}
	select {
	case err := <-read:
		if got := websocket.CloseStatus(err); got != websocket.StatusGoingAway {
			t.Errorf("the client read %v (status %d), want going away (1001)", err, got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the client heard nothing")
	}
}

// A socket that carries calls stays open at a stop until its handler ends it,
// and the client still gets what the handler says last.
func TestALateSocketOutlivesClose(t *testing.T) {
	reg := New(Options{Subject: func(*http.Request) string { return "ada" }})
	last := make(chan struct{})
	reg.HandleLate("/ws/late", func(u *Upgrade) {
		conn, ok := u.Accept(AcceptOptions{Kind: "late"})
		if !ok {
			return
		}
		defer conn.Wait()
		go func() {
			<-last
			conn.Send(true, []byte("goodbye"))
			conn.Close(CloseNormal, "")
		}()
		for {
			binary, data, err := conn.Read()
			if err != nil {
				return
			}
			conn.Send(binary, data)
		}
	})
	srv := httptest.NewServer(reg)
	defer srv.Close()
	c, _, err := dial(t, srv, "/ws/late", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if !reg.Close(5 * time.Second) {
		t.Fatal("Close waited for the late socket")
	}
	if err := c.Write(ctx, websocket.MessageBinary, []byte("still here")); err != nil {
		t.Fatal(err)
	}
	if _, got, err := c.Read(ctx); string(got) != "still here" {
		t.Fatalf("after Close the client read %q, %v", got, err)
	}
	close(last)
	said := make(chan string, 1)
	go func() { _, got, _ := c.Read(ctx); said <- string(got); _, _, _ = c.Read(ctx) }()
	if !reg.CloseLate(2 * time.Second) {
		t.Error("the handler did not return")
	}
	if got := <-said; got != "goodbye" {
		t.Errorf("the client read %q last", got)
	}
}
