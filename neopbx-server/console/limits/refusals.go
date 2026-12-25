package limits

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// A limiter that refuses a person or an address says so in the server's
// log, at most once a minute per key: the first refusal at once, then on
// the first refusal after a minute, with how many it refused since its
// last line and the route asked most. A page that asks in a loop shows as
// one line a minute instead of one per request, and an admin can tell
// which person, address and page it is (#802).

// refusalEvery is how often one key gets a line.
const refusalEvery = time.Minute

// maxRefusalKeys bounds the keys the journal remembers; past it, keys
// without a line in the last two minutes are dropped, once a minute at
// most, and the keys there is no room for share the line of otherKeys.
const maxRefusalKeys = 4096

// otherKeys stands for the keys past maxRefusalKeys; no person or address
// is called this.
const otherKeys = "(others)"

type refusalLog struct {
	// loggedAt is when the key's last line was written (ms)
	loggedAt int64
	// count and routes are the refusals since that line
	count  int64
	routes map[string]int64
}

// noteRefusal counts a refusal of key and writes the line when one is due.
func (l *Limiter) noteRefusal(r *http.Request, key string, now int64) {
	if l.cfg.OnRefused != nil {
		l.cfg.OnRefused(l.cfg.Name)
	}
	line := ""
	l.mu.Lock()
	if l.refusals == nil {
		l.refusals = map[string]*refusalLog{}
	}
	e, ok := l.refusals[key]
	if !ok && len(l.refusals) >= maxRefusalKeys {
		if now-l.refusalsSwept >= refusalEvery.Milliseconds() {
			l.refusalsSwept = now
			for k, old := range l.refusals {
				if now-old.loggedAt > 2*refusalEvery.Milliseconds() {
					delete(l.refusals, k)
				}
			}
		}
		if len(l.refusals) >= maxRefusalKeys {
			key = otherKeys
			e, ok = l.refusals[key]
		}
	}
	if !ok {
		e = &refusalLog{loggedAt: now - refusalEvery.Milliseconds(), routes: map[string]int64{}}
		l.refusals[key] = e
	}
	e.count++
	e.routes[routeOf(r)]++
	if now-e.loggedAt >= refusalEvery.Milliseconds() {
		line = l.refusalLine(key, e)
		e.loggedAt = now
		e.count = 0
		e.routes = map[string]int64{}
	}
	l.mu.Unlock()
	if line != "" {
		logf("limits", "%s", line)
	}
}

// logf is logging.Logf; tests read the lines.
var logf = logging.Logf

func (l *Limiter) refusalLine(key string, e *refusalLog) string {
	type route struct {
		name  string
		count int64
	}
	var routes []route
	for name, n := range e.routes {
		routes = append(routes, route{name, n})
	}
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].count != routes[j].count {
			return routes[i].count > routes[j].count
		}
		return routes[i].name < routes[j].name
	})
	who := l.cfg.KeyKind
	if who == "" {
		who = "key"
	}
	busiest := ""
	if len(routes) > 0 {
		busiest = ", most to " + routes[0].name + " (" + strconv.FormatInt(routes[0].count, 10) + ")"
	}
	return "WARN: the " + l.cfg.Name + " limit (" + strconv.FormatInt(l.cfg.Max, 10) + " per " + l.Window().String() +
		") refuses " + who + " " + key + ": " + strconv.FormatInt(e.count, 10) + " refused since the last line" + busiest
}

// routeOf is the request's method and path with values left out, so one
// page's requests count as one route and the line carries no ids, numbers,
// codes or tokens. Only a segment that reads as a name stays (lower case
// letters, digits, dot, dash and underscore, starting with a letter, under
// 20 characters); anything else, and anything a client could use to write
// its own text into the log, is {id}. The route is at most 120 characters.
func routeOf(r *http.Request) string {
	method := r.Method
	if !isName(strings.ToLower(method)) {
		method = "{method}"
	}
	parts := strings.Split(r.URL.Path, "/")
	for i, p := range parts {
		if p != "" && !isName(p) {
			parts[i] = "{id}"
		}
	}
	route := strings.Join(parts, "/")
	if len(route) > maxRouteLen {
		route = route[:maxRouteLen] + "..."
	}
	return method + " " + route
}

// maxRouteLen bounds the route a log line names.
const maxRouteLen = 120

// isName says whether a path segment is a name rather than a value.
func isName(s string) bool {
	if len(s) == 0 || len(s) >= 20 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
