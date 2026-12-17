package limits

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// clock is a hand-moved clock in milliseconds.
type clock struct{ ms int64 }

func (c *clock) now() time.Time { return time.UnixMilli(c.ms) }

func ok(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

func request(method, target, ip string) *http.Request {
	r := httptest.NewRequest(method, target, nil)
	r.RemoteAddr = ip + ":40000"
	return r
}

func hit(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func counter(c *clock, windowMs, maximum int64) (*Limiter, http.Handler) {
	l := New(Config{Name: "test", WindowMs: windowMs, Max: maximum, Key: httpx.SocketIP, Now: c.now})
	return l, l.Middleware(http.HandlerFunc(ok))
}

func TestFixedWindow(t *testing.T) {
	c := &clock{ms: 1000}
	_, h := counter(c, 10_000, 2)
	at := func(ms int64) *httptest.ResponseRecorder {
		c.ms = ms
		return hit(h, request("GET", "/x", "203.0.113.1"))
	}
	check := func(rec *httptest.ResponseRecorder, status int, remaining, reset, retry string) {
		t.Helper()
		if rec.Code != status || rec.Header().Get("RateLimit-Remaining") != remaining || rec.Header().Get("RateLimit-Reset") != reset || rec.Header().Get("Retry-After") != retry {
			t.Errorf("at %d: %d remaining=%q reset=%q retry=%q; want %d %q %q %q", c.ms, rec.Code, rec.Header().Get("RateLimit-Remaining"),
				rec.Header().Get("RateLimit-Reset"), rec.Header().Get("Retry-After"), status, remaining, reset, retry)
		}
	}
	// The first request starts the window: it ends at 11000
	check(at(1000), 200, "1", "10", "")
	// Exactly the maximum passes
	check(at(4001), 200, "0", "7", "")
	check(at(4001), 429, "0", "7", "7")
	// A refused request counts, and does not move the window's end
	check(at(10_000), 429, "0", "1", "1")
	check(at(10_999), 429, "0", "1", "1")
	// At the window's end a new one starts with this request
	check(at(11_000), 200, "1", "10", "")
	check(at(20_999), 200, "0", "1", "")
	check(at(20_999), 429, "0", "1", "1")
	// A window starts with the first request after the old one ended, not on a grid
	check(at(35_500), 200, "1", "10", "")
	check(at(45_499), 200, "0", "1", "")
	check(at(45_500), 200, "1", "10", "")
}

func TestKeysCountApart(t *testing.T) {
	c := &clock{}
	_, h := counter(c, 60_000, 1)
	if hit(h, request("GET", "/x", "203.0.113.1")).Code != 200 || hit(h, request("GET", "/x", "203.0.113.1")).Code != 429 {
		t.Fatal("the second request of an address must be refused")
	}
	if hit(h, request("GET", "/x", "203.0.113.2")).Code != 200 {
		t.Error("another address has its own count")
	}
}

func TestSkippedRequestsAreNotCounted(t *testing.T) {
	c := &clock{}
	l := New(Config{Name: "test", WindowMs: 60_000, Max: 1, Key: httpx.SocketIP, Now: c.now,
		Skip: func(r *http.Request) bool { return r.Method == http.MethodGet }})
	h := l.Middleware(http.HandlerFunc(ok))
	for i := 0; i < 5; i++ {
		rec := hit(h, request("GET", "/x", "203.0.113.1"))
		if rec.Code != 200 || rec.Header().Get("RateLimit-Limit") != "" {
			t.Fatalf("a skipped request: %d, RateLimit-Limit %q", rec.Code, rec.Header().Get("RateLimit-Limit"))
		}
	}
	if hit(h, request("POST", "/x", "203.0.113.1")).Code != 200 {
		t.Error("the skipped requests used up the budget")
	}
	if hit(h, request("POST", "/x", "203.0.113.1")).Code != 429 {
		t.Error("the second counted request must be refused")
	}
}

func TestWindowAndResetRounding(t *testing.T) {
	for _, c := range []struct {
		windowMs      int64
		policy, reset string
	}{
		{60_000, "3;w=60", "60"},
		{1500, "3;w=2", "2"},
		{999, "3;w=1", "1"},
		{1, "3;w=1", "1"},
		{-500, "3;w=0", ""},
		{-1500, "3;w=-1", ""},
	} {
		clk := &clock{ms: 5000}
		_, h := counter(clk, c.windowMs, 3)
		rec := hit(h, request("GET", "/x", "203.0.113.1"))
		if rec.Header().Get("RateLimit-Policy") != c.policy || rec.Header().Get("RateLimit-Reset") != c.reset {
			t.Errorf("window %d: policy %q reset %q, want %q %q", c.windowMs, rec.Header().Get("RateLimit-Policy"), rec.Header().Get("RateLimit-Reset"), c.policy, c.reset)
		}
	}
	// A window that ends before it starts never refuses
	clk := &clock{ms: 5000}
	_, h := counter(clk, -500, 1)
	for i := 0; i < 5; i++ {
		if rec := hit(h, request("GET", "/x", "203.0.113.1")); rec.Code != 200 || rec.Header().Get("RateLimit-Remaining") != "0" {
			t.Fatalf("negative window, request %d: %d remaining %q", i, rec.Code, rec.Header().Get("RateLimit-Remaining"))
		}
	}
	// A negative maximum refuses everything
	_, h = counter(clk, 60_000, -3)
	rec := hit(h, request("GET", "/x", "203.0.113.1"))
	if rec.Code != 429 || rec.Header().Get("RateLimit-Policy") != "-3;w=60" || rec.Header().Get("RateLimit-Limit") != "-3" || rec.Header().Get("RateLimit-Remaining") != "0" {
		t.Errorf("negative maximum: %d %v", rec.Code, rec.Header())
	}
}

// keys is how many keys the limiter holds.

// keys is how many keys the limiter holds.
func (l *Limiter) keys() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.current) + len(l.previous)
}

func TestIdleKeysAreDropped(t *testing.T) {
	c := &clock{ms: 0}
	l, h := counter(c, 10_000, 5)
	for i := 0; i < 5000; i++ {
		hit(h, request("GET", "/x", fmt.Sprintf("10.%d.%d.%d", i>>16, (i>>8)&255, i&255)))
	}
	if l.keys() != 5000 {
		t.Fatalf("%d keys, want 5000", l.keys())
	}
	// One window later the idle keys are on their way out, two later they are gone
	c.ms = 10_000
	hit(h, request("GET", "/x", "203.0.113.1"))
	if l.keys() != 5001 {
		t.Errorf("after one window: %d keys, want 5001", l.keys())
	}
	c.ms = 20_000
	hit(h, request("GET", "/x", "203.0.113.2"))
	if l.keys() != 2 {
		t.Errorf("after two windows: %d keys, want 2", l.keys())
	}
	// A long pause drops everything at once
	c.ms = 500_000
	hit(h, request("GET", "/x", "203.0.113.3"))
	if l.keys() != 1 {
		t.Errorf("after a long pause: %d keys, want 1", l.keys())
	}
}

func TestActiveKeyKeepsItsWindowAcrossCleanups(t *testing.T) {
	c := &clock{ms: 0}
	l, h := counter(c, 10_000, 3)
	at := func(ms int64) *httptest.ResponseRecorder {
		c.ms = ms
		return hit(h, request("GET", "/x", "203.0.113.1"))
	}
	// The window starts late in the first cleanup period and runs into the second
	if rec := at(9000); rec.Header().Get("RateLimit-Remaining") != "2" {
		t.Fatalf("first: %v", rec.Header())
	}
	if rec := at(15_000); rec.Header().Get("RateLimit-Remaining") != "1" || rec.Header().Get("RateLimit-Reset") != "4" {
		t.Errorf("after one cleanup the count and the window must be kept: %v", rec.Header())
	}
	if rec := at(18_999); rec.Header().Get("RateLimit-Remaining") != "0" {
		t.Errorf("third: %v", rec.Header())
	}
	if rec := at(18_999); rec.Code != 429 {
		t.Errorf("fourth in the window: %d", rec.Code)
	}
	if rec := at(19_000); rec.Code != 200 || rec.Header().Get("RateLimit-Remaining") != "2" {
		t.Errorf("new window: %d %v", rec.Code, rec.Header())
	}
	if l.keys() != 1 {
		t.Errorf("%d keys", l.keys())
	}
}

func TestConcurrentRequests(t *testing.T) {
	c := &clock{}
	_, h := counter(c, 60_000, 100)
	var passed, refused atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < 20; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				switch hit(h, request("GET", "/x", "203.0.113.1")).Code {
				case 200:
					passed.Add(1)
				case 429:
					refused.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	if passed.Load() != 100 || refused.Load() != 900 {
		t.Errorf("%d passed and %d refused, want 100 and 900", passed.Load(), refused.Load())
	}
}

func TestRefusalIsTheAnswerEnvelope(t *testing.T) {
	c := &clock{}
	_, h := counter(c, 60_000, 0)
	rec := hit(h, request("GET", "/api/x", "203.0.113.1"))
	if rec.Code != 429 || !strings.Contains(rec.Body.String(), `"success":false`) || !strings.Contains(rec.Body.String(), `"code":"rate_limited"`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestAppLevelCountsEachRequestAgainstOneLimiter(t *testing.T) {
	c := &clock{}
	s := NewSet(Options{
		ClientIP: httpx.SocketIP,
		UserKey:  func(r *http.Request) string { return r.Header.Get("X-User") },
		API:      2, Read: 3, Write: 1, Login: 1,
		Now: c.now,
	})
	h := s.AppLevel(http.HandlerFunc(ok))
	as := func(method, user string) int {
		r := request(method, "/api/x", "203.0.113.1")
		if user != "" {
			r.Header.Set("X-User", user)
		}
		return hit(h, r).Code
	}
	if as("GET", "") != 200 || as("POST", "") != 200 || as("GET", "") != 429 {
		t.Error("the address budget without a sign-in")
	}
	if as("GET", "7") != 200 || as("GET", "7") != 200 || as("GET", "7") != 200 || as("GET", "7") != 429 {
		t.Error("the read budget of a person")
	}
	if as("POST", "7") != 200 || as("DELETE", "7") != 429 {
		t.Error("the write budget of a person")
	}
	if as("POST", "8") != 200 {
		t.Error("another person shares a budget")
	}
	for i := 0; i < 5; i++ {
		if hit(h, request("GET", "/extensions", "203.0.113.1")).Code != 200 {
			t.Fatal("a page outside /api was counted")
		}
	}
	login := s.Login.Middleware(http.HandlerFunc(ok))
	hit(login, request("POST", "/api/auth/login", "203.0.113.9"))
	if rec := hit(login, request("POST", "/api/auth/login", "203.0.113.9")); rec.Code != 429 || !strings.Contains(rec.Body.String(), "login_rate_limited") {
		t.Errorf("login: %d %s", rec.Code, rec.Body)
	}
}

func TestAppAssociationsCountAgainstTheAddressLimit(t *testing.T) {
	limits := NewSet(Options{ClientIP: httpx.SocketIP, API: 2, Read: 5, UserKey: func(r *http.Request) string { return r.Header.Get("X-User") }})
	handler := limits.AppLevel(http.HandlerFunc(ok))
	apple, android := "/.well-known/apple-app-site-association", "/.well-known/assetlinks.json"
	for _, path := range []string{apple, android} {
		req := request("GET", path, "192.0.2.1")
		req.Header.Set("X-User", "7")
		if hit(handler, req).Code != 200 {
			t.Fatal("an app association was refused before the limit")
		}
	}
	for _, path := range []string{apple, android, "/api/app/discovery"} {
		if hit(handler, request("GET", path, "192.0.2.1")).Code != 429 {
			t.Errorf("%s did not share the address limit", path)
		}
	}
	if hit(handler, request("GET", apple, "192.0.2.2")).Code != 200 || hit(handler, request("GET", "/.well-known-other", "192.0.2.1")).Code != 200 ||
		hit(handler, request("GET", "/.well-known/acme-challenge/token", "192.0.2.1")).Code != 200 {
		t.Fatal("the address limit affected another client or a regular page")
	}
}

func TestLimiterRefusedAllowAndCount(t *testing.T) {
	c := &clock{}
	l := New(Config{
		Name: "login", WindowMs: 60_000, Max: 2,
		Key:     func(r *http.Request) string { return httpx.SocketIP(r) },
		Message: refusal{Error: "Too many attempts.", Code: "login_rate_limited"},
		Now:     c.now,
	})
	req := func() *http.Request { return request("POST", "/api/app/sign-in/provider/exchange", "198.51.100.50") }

	// Before any hits and up to Max hits, Refused does not reject or increment.
	rec := httptest.NewRecorder()
	if l.Refused(rec, req()) {
		t.Fatal("Refused returned true with 0 hits")
	}
	if !l.Allow(httptest.NewRecorder(), req()) {
		t.Fatal("hit 1 should be allowed")
	}
	l.Count(req())
	// At hits == Max (2 == 2), Refused still lets an already-started exchange finish.
	rec = httptest.NewRecorder()
	if l.Refused(rec, req()) {
		t.Fatal("Refused returned true at hits == Max")
	}
	// One more failure pushes hits above Max (3 > 2) and writes 429.
	rec = httptest.NewRecorder()
	if l.Allow(rec, req()) || rec.Code != 429 || !strings.Contains(rec.Body.String(), "login_rate_limited") {
		t.Fatalf("hit 3 = %d %s, want 429 login_rate_limited", rec.Code, rec.Body)
	}
	// Once over Max, Refused rejects without needing another failure.
	rec = httptest.NewRecorder()
	if !l.Refused(rec, req()) || rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("Refused while over limit = %d %s", rec.Code, rec.Body)
	}
	// After the window expires, Refused returns false again.
	c.ms += 60_000
	if l.Refused(httptest.NewRecorder(), req()) {
		t.Fatal("Refused returned true after window reset")
	}
}

// An IPv6 client holds a whole /64 and can pick a new source address for
// every request, so the address limiters count per /64. IPv4 counts per
// address, and an IPv4-mapped IPv6 address as its IPv4 address.
func TestAddressLimitsCountIPv6PerSlash64(t *testing.T) {
	c := &clock{}
	s := NewSet(Options{ClientIP: httpx.SocketIP, API: 1, Read: 1, Write: 1, Login: 1, Now: c.now})
	for _, l := range []struct {
		name string
		h    http.Handler
	}{{"api", s.AppLevel(http.HandlerFunc(ok))}, {"login", s.Login.Middleware(http.HandlerFunc(ok))}} {
		code := func(ip string) int { return hit(l.h, request("POST", "/api/auth/login", ip)).Code }
		if code("[2001:db8:1:2::1]") != 200 || code("[2001:db8:1:2:ffff:ffff:ffff:ffff]") != 429 {
			t.Errorf("%s: two addresses of one /64 do not share a count", l.name)
		}
		if code("[2001:db8:1:3::1]") != 200 {
			t.Errorf("%s: another /64 shares the count", l.name)
		}
		if code("[fe80::1%eth0]") != 200 || code("[fe80::2%eth0]") != 429 || code("[fe80::3%eth1]") != 429 || code("[fe80::4]") != 429 {
			t.Errorf("%s: the zone changed a link-local address limit", l.name)
		}
		if code("198.51.100.1") != 200 || code("198.51.100.2") != 200 || code("[::ffff:198.51.100.1]") != 429 {
			t.Errorf("%s: IPv4 does not count per address, or a mapped address apart from it", l.name)
		}
	}
	for addr, want := range map[string]string{
		"2001:db8:1:2:3:4:5:6":  "2001:db8:1:2::/64",
		"fe80::1%eth0":          "fe80::/64",
		"::ffff:192.0.2.1%eth0": "192.0.2.1",
		"unknown%eth0":          "unknown%eth0",
		"::ffff:192.0.2.1":      "192.0.2.1",
		"192.0.2.1":             "192.0.2.1",
		"unknown":               "unknown",
	} {
		if got := AddressKey(addr); got != want {
			t.Errorf("AddressKey(%q) = %q, want %q", addr, got, want)
		}
	}
}

// The second factor limiter counts codes and step-ups per address: ten in
// five minutes unless the option says otherwise.
func TestSecondFactorLimitFollowsItsOption(t *testing.T) {
	for _, tc := range []struct {
		option, allowed int64
	}{{0, 10}, {3, 3}} {
		c := &clock{}
		s := NewSet(Options{ClientIP: httpx.SocketIP, API: 1000, Read: 1, Write: 1, Login: 1, SecondFactor: tc.option, Now: c.now})
		h := s.SecondFactor.Middleware(http.HandlerFunc(ok))
		code := func() int { return hit(h, request("POST", "/api/auth/step-up", "198.51.100.7")).Code }
		for i := int64(0); i < tc.allowed; i++ {
			if got := code(); got != 200 {
				t.Fatalf("option %d: request %d of %d answered %d", tc.option, i+1, tc.allowed, got)
			}
		}
		if got := code(); got != 429 {
			t.Errorf("option %d: request %d answered %d, want 429", tc.option, tc.allowed+1, got)
		}
	}
}

func TestForgiveTakesBackOneCountedRequest(t *testing.T) {
	l := New(Config{Name: "jobs", WindowMs: 60_000, Max: 2, Key: func(r *http.Request) string { return "one" }})
	handler := func() int {
		w := httptest.NewRecorder()
		if !l.Allow(w, httptest.NewRequest("POST", "/", nil)) {
			return w.Code
		}
		return 200
	}
	for range 5 {
		if code := handler(); code != 200 {
			t.Fatalf("a forgiven request still counted: %d", code)
		}
		l.Forgive(httptest.NewRequest("POST", "/", nil))
	}
	handler()
	handler()
	if code := handler(); code != 429 {
		t.Fatalf("over the limit: %d, want 429", code)
	}
}

// Behind a reverse proxy on the same host every visitor of the first-run
// setup comes from loopback; their tries must not lock out the installer's
// own request, which comes from loopback with no forwarding header (#135).
func TestVisitorsBehindAProxyDoNotLockTheInstallersSetupOut(t *testing.T) {
	c := &clock{}
	s := NewSet(Options{ClientIP: httpx.SocketIP, Login: 3, Now: c.now})
	setup := s.Setup.Middleware(http.HandlerFunc(ok))
	visitor := func() int {
		r := request("POST", "/api/setup", "127.0.0.1")
		r.Header.Set("X-Forwarded-For", "203.0.113.50")
		return hit(setup, r).Code
	}
	for i := 0; i < 3; i++ {
		if visitor() != 200 {
			t.Fatalf("try %d through the proxy refused", i)
		}
	}
	if code := visitor(); code != 429 {
		t.Fatalf("the proxy's visitors are not limited: %d", code)
	}
	if code := hit(setup, request("POST", "/api/setup", "127.0.0.1")).Code; code != 200 {
		t.Errorf("the installer's own setup on loopback is locked out: %d", code)
	}
	if code := hit(setup, request("POST", "/api/setup", "::1")).Code; code != 200 {
		t.Errorf("the installer's own setup on ::1 is locked out: %d", code)
	}
	// The installer's bucket is limited too
	for i := 0; i < 3; i++ {
		hit(setup, request("POST", "/api/setup", "127.0.0.1"))
	}
	if code := hit(setup, request("POST", "/api/setup", "127.0.0.1")).Code; code != 429 {
		t.Errorf("direct loopback tries are not limited: %d", code)
	}
	// Another address keeps its own bucket
	if code := hit(setup, request("POST", "/api/setup", "198.51.100.7")).Code; code != 200 {
		t.Errorf("another address shares a bucket: %d", code)
	}
}
