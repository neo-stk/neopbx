// Package ws holds the server's websockets: a registry of socket paths,
// the checks a socket runs before its handshake, and the accepted socket.
//
// A part registers each path once, with a handler that runs the checks
// and then answers the handshake:
//
//	reg.Handle("/ws/live", func(u *ws.Upgrade) {
//		if !u.CheckOrigin() { // 403, then nothing more
//			return
//		}
//		if u.Subject() == "" {
//			u.Refuse(http.StatusUnauthorized)
//			return
//		}
//		conn, ok := u.Accept(ws.AcceptOptions{Kind: "live"})
//		if !ok {
//			return
//		}
//		defer conn.Wait()
//		_ = conn.Discard()
//	})
//
// Patterns are written as for http.ServeMux: "/ws/chat/{id}". Upgrades to
// a registered path skip the request pipeline (Serves and ServeHTTP);
// every other request passes it like any other.
//
// Who is signed in comes from Options.Subject, a function the sign-in part
// sets: until then nobody is, and sockets that need a person refuse.
// An accepted socket is pinged every 30 seconds and dropped when two pings
// in a row got no answer. A person holds at most MaxPerSubject sockets of
// one kind; the oldest is closed for a new one.
package ws

import (
	"context"
	"hash/fnv"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// PingInterval is how often an accepted socket is pinged.
const PingInterval = 30 * time.Second

// MaxPerSubject is how many sockets of one kind a person may hold.
const MaxPerSubject = 10

// CloseReplaced is the close code a socket gets when a newer one of the
// same person and kind took its place.
const CloseReplaced = 4000

// Handler takes an upgrade to a registered path. It refuses with Refuse
// or answers the handshake with Accept, and returns when the socket has
// ended.
type Handler func(u *Upgrade)

// Options are what the checks of a socket use.
type Options struct {
	// Subject names who is signed in on an upgrade, "" for nobody (the
	// session check of the sign-in part). nil: nobody ever is.
	Subject func(r *http.Request) string
	// Origins is the origin policy of CheckOrigin.
	Origins OriginPolicy
	// Heartbeat overrides PingInterval, for tests.
	Heartbeat time.Duration
}

// Registry holds the server's sockets.
type Registry struct {
	opts   Options
	mux    *http.ServeMux
	ctx    context.Context
	cancel context.CancelFunc
	// late are the sockets of HandleLate
	late       sync.WaitGroup
	lateCtx    context.Context
	lateCancel context.CancelFunc

	mu      sync.Mutex
	stopped bool
	running sync.WaitGroup
	// open are the accepted sockets by subject and kind, oldest first.
	open map[string][]*Conn
	// sessions are the sockets of the phone apps' sessions, and resting the one
	// that said its app rests (rest.go)
	sessions map[string]map[*Conn]struct{}
	resting  map[string]*Conn
}

// New returns a registry without sockets.
func New(opts Options) *Registry {
	ctx, cancel := context.WithCancel(context.Background())
	late, lateCancel := context.WithCancel(context.Background())
	return &Registry{opts: opts, mux: http.NewServeMux(), ctx: ctx, cancel: cancel, lateCtx: late, lateCancel: lateCancel,
		open: map[string][]*Conn{}, sessions: map[string]map[*Conn]struct{}{}, resting: map[string]*Conn{}}
}

// Handle registers a socket path. It panics on a pattern ServeMux does not
// take or one that is registered already.
func (g *Registry) Handle(pattern string, h Handler) { g.handle(pattern, h, g.ctx, &g.running) }

// HandleLate registers a socket path whose sockets stay open at a stop until
// CloseLate, or until their handler ends them: they carry calls that go on.
func (g *Registry) HandleLate(pattern string, h Handler) { g.handle(pattern, h, g.lateCtx, &g.late) }

func (g *Registry) handle(pattern string, h Handler, ctx context.Context, running *sync.WaitGroup) {
	g.mux.HandleFunc("GET "+pattern, func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		if g.stopped {
			g.mu.Unlock()
			http.Error(w, "the server is stopping", http.StatusServiceUnavailable)
			return
		}
		running.Add(1)
		g.mu.Unlock()
		defer running.Done()
		h(&Upgrade{W: w, R: r, reg: g, ctx: ctx})
	})
}

// Serves reports whether r is a websocket upgrade to a registered path.
func (g *Registry) Serves(r *http.Request) bool {
	if !isUpgrade(r) {
		return false
	}
	_, pattern := g.mux.Handler(r)
	return pattern != ""
}

// ServeHTTP answers an upgrade to a registered path.
func (g *Registry) ServeHTTP(w http.ResponseWriter, r *http.Request) { g.mux.ServeHTTP(w, r) }

func isUpgrade(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.EqualFold(r.Header.Get("Upgrade"), "websocket") &&
		headerHasToken(r.Header, "Connection", "upgrade")
}

func headerHasToken(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// Close takes no new socket, ends every one but those of HandleLate and waits
// until their handlers returned, at most timeout. It reports whether they all
// did.
func (g *Registry) Close(timeout time.Duration) bool {
	g.mu.Lock()
	g.stopped = true
	g.mu.Unlock()
	return end(g.cancel, &g.running, timeout)
}

// CloseLate, after Close, waits until the handlers of HandleLate returned, and
// ends their sockets after timeout.
func (g *Registry) CloseLate(timeout time.Duration) bool {
	defer g.lateCancel()
	return end(func() {}, &g.late, timeout)
}

func end(cancel func(), running *sync.WaitGroup, timeout time.Duration) bool {
	cancel()
	done := make(chan struct{})
	go func() {
		running.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		logging.Logf("ws", "WARN: sockets still open %s after stop", timeout)
		return false
	}
}

// Count is the number of accepted sockets that are open.
func (g *Registry) Count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, list := range g.open {
		n += len(list)
	}
	return n
}

// Upgrade is one upgrade request to a registered socket, before the
// handshake is answered.
type Upgrade struct {
	W        http.ResponseWriter
	R        *http.Request
	reg      *Registry
	ctx      context.Context // ends the socket
	answered bool
	// originChecked says CheckOrigin ran and passed
	originChecked bool
}

// CheckOrigin refuses an upgrade from a page the origin policy does not
// allow with 403 and reports false. Accept runs it too when the handler
// did not, so no socket skips the origin policy.
func (u *Upgrade) CheckOrigin() bool {
	if ok, reason := u.reg.opts.Origins.Allow(u.R); !ok {
		logging.Logf("ws", "WARN: refused an upgrade to %s from %s: %s", u.R.URL.Path, u.R.RemoteAddr, reason)
		u.Refuse(http.StatusForbidden)
		return false
	}
	u.originChecked = true
	return true
}

// CheckOriginWith refuses an upgrade whose Origin allow does not take,
// with 403, in place of the server's policy. It is for a socket that pages
// of other sites open, each with its own list (the live chat widget's
// calls); an upgrade without an Origin is refused too.
func (u *Upgrade) CheckOriginWith(allow func(origin string) bool) bool {
	origin := u.R.Header.Get("Origin")
	if origin == "" || !allow(origin) {
		logging.Logf("ws", "WARN: refused an upgrade to %s from %s: origin %q", u.R.URL.Path, u.R.RemoteAddr, origin)
		u.Refuse(http.StatusForbidden)
		return false
	}
	u.originChecked = true
	return true
}

// Subject is who is signed in on the upgrade, "" for nobody.
func (u *Upgrade) Subject() string {
	if u.reg.opts.Subject == nil {
		return ""
	}
	return u.reg.opts.Subject(u.R)
}

// Refuse answers the upgrade with a status and no socket.
func (u *Upgrade) Refuse(status int) {
	if u.answered {
		return
	}
	u.answered = true
	u.W.Header().Set("Connection", "close")
	http.Error(u.W, http.StatusText(status), status)
}

// AcceptOptions configure an accepted socket.
type AcceptOptions struct {
	// Subject is the account already authenticated by the handler.
	Subject string
	// Kind names the socket for the per-person limit ("live", "chat").
	Kind string
	// Session names the phone app's session, "" for any other client: its
	// sockets rest together (Conn.Rest).
	Session string
	// MaxPayload is the largest message it takes; 0 is DefaultMaxPayload.
	MaxPayload int64
	// Subprotocols are the subprotocols it speaks, in order of preference.
	Subprotocols []string
}

// Accept answers the handshake. ok is false when the handshake failed or
// the origin policy refused it (CheckOrigin); either has then answered.
// The socket is pinged every PingInterval and dropped after two pings
// without an answer, so the handler must read it (Read or Discard). The
// handler calls Conn.Wait before it returns.
func (u *Upgrade) Accept(opts AcceptOptions) (*Conn, bool) {
	if u.answered || (!u.originChecked && !u.CheckOrigin()) {
		return nil, false
	}
	u.answered = true
	c, err := websocket.Accept(u.W, u.R, &websocket.AcceptOptions{
		// CheckOrigin applied the server's policy above
		InsecureSkipVerify: true,
		Subprotocols:       opts.Subprotocols,
	})
	if err != nil {
		return nil, false
	}
	conn := newConn(u.ctx, c, opts.MaxPayload, c.Subprotocol())
	if opts.Session != "" && !proxied(u.R) {
		u.reg.join(opts.Session, conn)
		go func() {
			<-conn.ctx.Done()
			u.reg.leave(conn)
		}()
	}
	interval := u.reg.opts.Heartbeat
	if interval <= 0 {
		interval = PingInterval
	}
	subject := opts.Subject
	if subject == "" {
		subject = u.Subject()
	}
	conn.HeartbeatFrom(firstPing(subject, time.Since(started), interval), interval)
	if subject != "" {
		u.reg.track(subject+"\x00"+opts.Kind, conn)
	}
	return conn, true
}

// started is what the moments of the pings count from.
var started = time.Now()

// firstPing is how long after now a socket's first ping goes out, at most
// one interval. All sockets of a person are pinged at the same moments: the
// phone app holds two while it rests, and each ping on its own wakes the
// phone. People have moments of their own, so the pings stay spread. now
// counts from the server's start.
func firstPing(subject string, now, interval time.Duration) time.Duration {
	if subject == "" {
		return interval
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(subject))
	moment := time.Duration(h.Sum64() % uint64(interval))
	return interval - (now-moment+interval)%interval
}

// track counts a person's socket of a kind, closes the oldest one over
// MaxPerSubject, and forgets the socket when it ends.
func (g *Registry) track(key string, conn *Conn) {
	g.mu.Lock()
	list := append(g.open[key], conn)
	var oldest *Conn
	if len(list) > MaxPerSubject {
		oldest, list = list[0], list[1:]
	}
	g.open[key] = list
	g.mu.Unlock()
	if oldest != nil {
		oldest.Close(CloseReplaced, "replaced by a newer connection")
	}
	go func() {
		<-conn.Context().Done()
		g.mu.Lock()
		defer g.mu.Unlock()
		list := g.open[key]
		for i, c := range list {
			if c == conn {
				g.open[key] = append(list[:i:i], list[i+1:]...)
				break
			}
		}
		if len(g.open[key]) == 0 {
			delete(g.open, key)
		}
	}()
}
