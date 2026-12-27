package limits

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// A limiter that refuses a person writes one log line a minute for them,
// with how many it refused and the route asked most, and tells the metric
// of every refusal (#802).
func TestRefusalsAreLoggedOnceAMinutePerKey(t *testing.T) {
	var lines []string
	was := logf
	logf = func(component, format string, args ...any) {
		lines = append(lines, component+": "+fmt.Sprintf(format, args...))
	}
	t.Cleanup(func() { logf = was })

	c := &clock{ms: 1_000}
	refused := map[string]int{}
	person := "7"
	l := New(Config{Name: "read", WindowMs: 60_000, Max: 2, Now: c.now, KeyKind: "person",
		Key:       func(*http.Request) string { return person },
		OnRefused: func(limit string) { refused[limit]++ }})
	h := l.Middleware(http.HandlerFunc(ok))
	ask := func(path string) int { return hit(h, request("GET", path, "203.0.113.5")).Code }

	// Two pass, then a page asks in a loop: one line for the first refusal
	ask("/api/presence")
	ask("/api/presence")
	for i := 0; i < 40; i++ {
		c.ms += 100
		if code := ask(fmt.Sprintf("/api/presence/%d", 100+i%3)); code != 429 {
			t.Fatalf("request %d: %d", i, code)
		}
	}
	ask("/api/me")
	if len(lines) != 1 || !strings.Contains(lines[0], "limits: WARN: the read limit (2 per 1m0s) refuses person 7: 1 refused") ||
		!strings.Contains(lines[0], "most to GET /api/presence/{id} (1)") {
		t.Fatalf("after the first refusal: %q", lines)
	}
	if refused["read"] != 41 {
		t.Fatalf("the metric was told of %d refusals, want 41", refused["read"])
	}

	// Another person gets their own line at once
	person = "8"
	ask("/api/a")
	ask("/api/a")
	ask("/api/calls/live")
	if len(lines) != 2 || !strings.Contains(lines[1], "refuses person 8: 1 refused") {
		t.Fatalf("a second person: %q", lines)
	}

	// A minute after person 7's line, their next refusal writes the count
	// since then and the busiest route, with the id left out
	person = "7"
	c.ms += 61_000
	ask("/api/presence/5")
	ask("/api/presence/5")
	ask("/api/presence/6")
	if len(lines) != 3 || !strings.Contains(lines[2], "refuses person 7: 41 refused since the last line, most to GET /api/presence/{id} (40)") {
		t.Fatalf("a minute later: %q", lines)
	}
}

// The refused keys a limiter remembers stay bounded when more are refused
// than it has room for: the rest share one line, and once the old keys are
// two minutes old a new one gets its own again.
func TestTheRefusedKeysStayBounded(t *testing.T) {
	var lines []string
	was := logf
	logf = func(_, format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	t.Cleanup(func() { logf = was })
	c := &clock{ms: 1_000_000}
	l := New(Config{Name: "sign-in", WindowMs: 60_000, Max: 0, Now: c.now, KeyKind: "address"})
	r := request("POST", "/api/auth/login", "203.0.113.5")
	for i := range maxRefusalKeys + 500 {
		l.noteRefusal(r, fmt.Sprintf("key-%d", i), c.ms)
	}
	if n := len(l.refusals); n > maxRefusalKeys+1 {
		t.Errorf("%d keys remembered, want at most %d", n, maxRefusalKeys+1)
	}
	if n := len(lines); n != maxRefusalKeys+1 || !strings.Contains(lines[n-1], "refuses address (others): 1 refused") {
		t.Errorf("%d lines, the last %q", n, lines[n-1])
	}
	c.ms += 121_000
	l.noteRefusal(r, "later", c.ms)
	if last := lines[len(lines)-1]; len(l.refusals) != 1 || !strings.Contains(last, "refuses address later: 1 refused") {
		t.Errorf("two minutes later: %d keys, the last line %q", len(l.refusals), last)
	}
}

func TestRouteOfLeavesOutIDsAndTokens(t *testing.T) {
	for path, want := range map[string]string{
		"/api/users/15/sessions":                                "GET /api/users/{id}/sessions",
		"/api/auth/password-links/AbCdEf0123456789xyzQ":         "GET /api/auth/password-links/{id}",
		"/api/presence":                                         "GET /api/presence",
		"/api/supervisor/live":                                  "GET /api/supervisor/live",
		"/api/numbers/+493023125301":                            "GET /api/numbers/{id}",
		"/api/users/Lena":                                       "GET /api/users/{id}",
		"/api/x%0A2026-12-08T10:00:00.000Z%20%5Bauth%5D%20fake": "GET /api/{id}",
		"/" + strings.Repeat("a/", 100):                         "GET " + ("/" + strings.Repeat("a/", 100))[:120] + "...",
	} {
		if got := routeOf(request("GET", path, "203.0.113.5")); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
}
