package console

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
)

// noSignIn are seams that let every request through as nobody, so a bearer
// token only tells the CSRF gate that the write is not a browser's. The
// tests here are about the order of the steps, not about sign-in.
var noSignIn = Seams{Identify: func(next http.Handler) http.Handler { return next }}

// countingBody is a request body of n bytes that counts what was read.
type countingBody struct {
	left int
	read atomic.Int64
}

func (b *countingBody) Read(p []byte) (int, error) {
	if b.left == 0 {
		return 0, io.EOF
	}
	n := min(len(p), b.left)
	for i := range p[:n] {
		p[i] = 'x'
	}
	b.left -= n
	b.read.Add(int64(n))
	return n, nil
}

// A JSON body is read only for a request a route takes, and only after
// the rate limits: a client over its limit, a path without a route and a
// write without the CSRF token get their answer without the body being
// read.
func TestBodiesAreReadOnlyForARouteAndAfterTheLimits(t *testing.T) {
	h := newHarness(t, map[string]string{"NEOPBX_RATE_LIMIT_API": "2"}, noSignIn)
	h.srv.Deps().Router.Post("/api/test/echo", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		if kit.Bind(w, r, &in) {
			kit.OK(w, r, in)
		}
	})
	post := func(target string, headers map[string]string) (int, int64) {
		body := &countingBody{left: 1 << 20}
		r := httptest.NewRequest("POST", target, body)
		r.ContentLength = 1 << 20
		r.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.srv.ServeHTTP(rec, r)
		return rec.Code, body.read.Load()
	}
	bearer := map[string]string{"Authorization": "Bearer npt_x"}
	if code, read := post("/no/route/here", bearer); code != 404 || read != 0 {
		t.Errorf("a path without a route: %d, %d bytes read", code, read)
	}
	if code, read := post("/api/test/echo", nil); code != 403 || read != 0 {
		t.Errorf("a write without the CSRF token: %d, %d bytes read", code, read)
	}
	// The route reads the body: 1 MiB of x is no JSON
	if code, read := post("/api/test/echo", bearer); code != 400 || read == 0 {
		t.Errorf("a write the route takes: %d, %d bytes read", code, read)
	}
	if code, read := post("/api/test/echo", bearer); code != 429 || read != 0 {
		t.Errorf("a client over its limit: %d, %d bytes read", code, read)
	}
}

// slowServer serves the harness on a real listener with bodyTimeout set
// to d, so the connection's deadlines apply.
func slowServer(t *testing.T, d time.Duration) (*harness, string) {
	t.Helper()
	old := bodyTimeout
	bodyTimeout = d
	t.Cleanup(func() { bodyTimeout = old })
	h := newHarness(t, nil, noSignIn)
	srv := httptest.NewUnstartedServer(h.srv)
	srv.Config.ReadHeaderTimeout = 10 * time.Second
	srv.Start()
	t.Cleanup(srv.Close)
	return h, srv.Listener.Addr().String()
}

// A body sent one byte at a time, slower than the body deadline allows,
// gets the connection closed: on a route and on a path without one.
func TestASlowBodyGetsTheConnectionClosed(t *testing.T) {
	h, addr := slowServer(t, 300*time.Millisecond)
	h.srv.Deps().Router.Post("/api/test/echo", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		if kit.Bind(w, r, &in) {
			kit.OK(w, r, in)
		}
	})
	for _, target := range []string{"/api/test/echo", "/api/nothing", "/elsewhere"} {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nAuthorization: Bearer npt_x\r\nContent-Length: 1000\r\n\r\n", target)
		stop := make(chan struct{})
		go func() {
			for {
				select {
				case <-stop:
					return
				case <-time.After(50 * time.Millisecond):
				}
				if _, err := conn.Write([]byte(" ")); err != nil {
					return
				}
			}
		}()
		start := time.Now()
		_ = conn.SetReadDeadline(start.Add(4 * time.Second))
		_, err = io.Copy(io.Discard, conn)
		close(stop)
		conn.Close()
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Errorf("%s: the connection was still open after %v", target, time.Since(start).Round(time.Millisecond))
		}
	}
}

// The deadline covers the body only: a route that runs longer than it
// after the body is read, or a request without a body, is not cut off.
func TestARouteMayRunLongerThanTheBodyDeadline(t *testing.T) {
	h, addr := slowServer(t, 200*time.Millisecond)
	slow := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(700 * time.Millisecond):
			kit.OK(w, r, "done")
		case <-r.Context().Done():
			kit.FailCode(w, r, 500, "cancelled", "cancelled")
		}
	}
	h.srv.Deps().Router.Get("/api/test/slow", slow)
	h.srv.Deps().Router.Post("/api/test/slow", slow)
	for _, method := range []string{"GET", "POST"} {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		if method == "GET" {
			fmt.Fprint(conn, "GET /api/test/slow HTTP/1.1\r\nHost: x\r\n\r\n")
		} else {
			fmt.Fprint(conn, "POST /api/test/slow HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nAuthorization: Bearer npt_x\r\nContent-Length: 2\r\n\r\n{}")
		}
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		conn.Close()
		if res.StatusCode != 200 || !strings.Contains(string(b), "done") {
			t.Errorf("%s: %d %s", method, res.StatusCode, b)
		}
	}
}
