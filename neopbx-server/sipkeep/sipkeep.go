// Package sipkeep is the SIP keeper: a small process that holds the web
// callers' WebSocket connections to Asterisk while the server restarts or
// updates, so their calls go on (#2016).
//
// The browser's SIP socket ends at the server (/ws/sip, package sipws),
// which checks the session, the device and every message. Without the
// keeper the server opens Asterisk's WebSocket transport itself, so a
// server restart closes it: Asterisk keeps the call, but the dialog stays
// bound to the closed transport and its requests no longer reach the
// browser. With the keeper the server attaches each browser socket to the
// keeper instead, which holds the Asterisk side, keyed by the device:
//
//   - A server side that closes normally (1000) means the browser left:
//     the keeper closes the Asterisk side at once, as the server did.
//   - A server side that drops otherwise (the server stopped or died) is
//     parked for ParkFor: Asterisk's messages wait in a small buffer, and
//     the browser's reconnect, checked again by the new server, attaches
//     to the same Asterisk connection, so Asterisk never sees a new
//     transport. A browser that does not come back within ParkFor ends as
//     before: the keeper closes the Asterisk side and the call ends.
//
// The keeper answers the server's user alone on its Unix socket
// (SO_PEERCRED) and holds nothing of a browser but its messages in flight:
// no session, no token, only the Asterisk connection, the device it is
// for and the owner the server attached it for: the account and the id of
// its sign-in session. Only an attach for the same device, account and
// session takes a held connection over; any other attach ends it and gets
// a new one, so a connection, and the dialogs on it, never moves to
// another account or to another sign-in of the same account (after a
// sign-out, or in another browser). GET /status says how many connections
// it holds, so an update replaces the keeper only while it holds none.
package sipkeep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

// DefaultSocket is where the server looks for the keeper.
const DefaultSocket = "/run/neopbx-sip-keeper/sock"

// Sockets are where the two keepers of a server answer for a socket base
// such as DefaultSocket: an update that finds the keeper holding calls
// starts the newer one on the other and drains the older (#2319).
func Sockets(base string) []string { return []string{base, base + "-b"} }

// Subprotocol is SIP over WebSocket (RFC 7118).
const Subprotocol = "sip"

// ParkFor is how long a connection whose server side dropped waits for its
// browser to come back.
const ParkFor = 30 * time.Second

// The parked buffer: Asterisk's messages to a browser that is away.
const (
	maxParked      = 64
	maxParkedBytes = 256 << 10
	// MaxMessage is the largest message either way, as the server's
	// limit for Asterisk's messages.
	MaxMessage   = 1 << 20
	writeTimeout = 10 * time.Second
	dialTimeout  = 5 * time.Second
)

// The close codes the keeper sends the server.
const (
	// CloseReplaced: a newer attach for the device took the connection.
	CloseReplaced websocket.StatusCode = 4000
	// CloseAsterisk: Asterisk closed or could not be reached.
	CloseAsterisk websocket.StatusCode = 4001
)

var reDevice = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Keeper holds the Asterisk connections.
type Keeper struct {
	// Upstream is Asterisk's WebSocket transport, "ws://127.0.0.1:8088/ws".
	Upstream string
	// PeerUID is the only user whose connections the keeper answers.
	PeerUID int
	// ParkFor overrides ParkFor, for tests.
	ParkFor time.Duration
	// Logf logs; nil logs nothing.
	Logf func(format string, args ...any)
	// Version is the build the keeper runs, which /status says (#2319).
	Version string

	mu   sync.Mutex
	held map[string]*held
	// started is when Serve began; draining says an update asked the
	// keeper to end once it holds nothing (#2319), and stop ends Serve.
	started  time.Time
	draining bool
	// drained: the keeper drained and held nothing, so Serve ends
	drained bool
	stop    context.CancelFunc
	// attaches numbers the server's sockets in the log
	attaches atomic.Int64
	// handlers counts the attaches being served, so Serve returns after
	// the last.
	handlers sync.WaitGroup
}

type message struct {
	typ  websocket.MessageType
	data []byte
}

// held is one device's Asterisk connection.
type held struct {
	k      *Keeper
	device string
	// owner is who the server attached the connection for: the account
	// and its sign-in session, never a token.
	owner string
	ast   *websocket.Conn

	mu     sync.Mutex
	server *websocket.Conn // nil while parked
	// serverN is the log number of the server side, attached the time
	// attachedAt; heard says Asterisk's first message to it was logged
	serverN    int64
	attachedAt time.Time
	heard      bool
	buf        []message
	bufSize    int
	park       *time.Timer
	// parkedUntil is when park fires
	parkedUntil time.Time
	parks       int // counts the parks, so a late timer of an earlier one does nothing
	ended       bool
}

func (k *Keeper) logf(format string, args ...any) {
	if k.Logf != nil {
		k.Logf(format, args...)
	}
}

func (k *Keeper) parkFor() time.Duration {
	if k.ParkFor > 0 {
		return k.ParkFor
	}
	return ParkFor
}

// Held is the number of Asterisk connections the keeper holds.
func (k *Keeper) Held() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.held)
}

// State is what GET /status answers: how many connections the keeper
// holds, the build it runs, when it started, and whether it drains (an
// update started a newer keeper beside it, #2319).
type State struct {
	Held     int       `json:"held"`
	Version  string    `json:"version"`
	Started  time.Time `json:"started"`
	Draining bool      `json:"draining"`
	// Holds says whether the keeper holds the connection of the device
	// asked about, for that owner (GET /status?device=&owner=)
	Holds bool `json:"holds,omitempty"`
	// Parked are the devices whose app is away, and for how many more
	// milliseconds the keeper holds their connection (GET /status?parked=1)
	Parked map[string]int64 `json:"parked,omitempty"`
}

// parked lists the devices without a server side with the time that is left.
func (k *Keeper) parked() map[string]int64 {
	k.mu.Lock()
	all := slices.Collect(maps.Values(k.held))
	k.mu.Unlock()
	out := map[string]int64{}
	for _, h := range all {
		h.mu.Lock()
		if left := time.Until(h.parkedUntil); !h.ended && h.park != nil && left > 0 {
			out[h.device] = left.Milliseconds()
		}
		h.mu.Unlock()
	}
	return out
}

func (k *Keeper) state() State {
	k.mu.Lock()
	defer k.mu.Unlock()
	return State{Held: len(k.held), Version: k.Version, Started: k.started, Draining: k.draining}
}

// holds reports whether the keeper holds device's connection for owner.
func (k *Keeper) holds(device, owner string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	h, ok := k.held[device]
	return ok && h.owner == owner
}

// drain makes the keeper end once it holds nothing: at once when it holds
// nothing now. It still takes attaches meanwhile, so the server can fall
// back to it while the newer keeper does not answer.
func (k *Keeper) drain() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.draining {
		k.draining = true
		k.logf("draining: a newer keeper runs beside this one; it ends once it holds no connection (%d now)", len(k.held))
	}
}

// stopIfDrained ends Serve when the keeper drains and holds nothing.
func (k *Keeper) stopIfDrained() {
	k.mu.Lock()
	done := k.draining && len(k.held) == 0 && k.stop != nil
	stop := k.stop
	if done {
		k.drained = true
	}
	k.mu.Unlock()
	if done {
		k.logf("drained: no connection is left, the keeper ends")
		stop()
	}
}

// Serve answers on ln until ctx ends, then closes every connection.
func (k *Keeper) Serve(ctx context.Context, ln *net.UnixListener) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	k.mu.Lock()
	k.started, k.stop = time.Now(), stop
	k.mu.Unlock()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /attach", k.attach)
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		st := k.state()
		if device := r.URL.Query().Get("device"); device != "" {
			st.Holds = k.holds(device, r.URL.Query().Get("owner"))
		}
		if r.URL.Query().Get("parked") != "" {
			st.Parked = k.parked()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(st)
	})
	mux.HandleFunc("POST /drain", func(w http.ResponseWriter, r *http.Request) {
		k.drain()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(k.state())
		// After the answer: the keeper may end right away
		go k.stopIfDrained()
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		<-ctx.Done()
		k.mu.Lock()
		drained := k.drained
		k.mu.Unlock()
		if !drained {
			_ = srv.Close()
			return
		}
		// Drained: the drain's answer may still be on its way, and a
		// lost answer makes the update leave the unit enabled (review
		// 107). Shutdown lets running requests finish; a connection a
		// keeper holds is hijacked and none is left anyway.
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	err := srv.Serve(peerListener{ln, k})
	// Serve ends only when every connection is closed and its handler
	// returned.
	k.closeAll()
	k.handlers.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// peerListener accepts the connections of PeerUID only.
type peerListener struct {
	*net.UnixListener
	k *Keeper
}

func (l peerListener) Accept() (net.Conn, error) {
	for {
		c, err := l.AcceptUnix()
		if err != nil {
			return nil, err
		}
		uid, err := peerUID(c)
		if err == nil && uid == l.k.PeerUID {
			return c, nil
		}
		l.k.logf("WARN: refused a connection of uid %d: only the server's user may use this socket", uid)
		_ = c.Close()
	}
}

func peerUID(c *net.UnixConn) (int, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return -1, err
	}
	uid := -1
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		if err != nil {
			cerr = err
			return
		}
		uid = int(cred.Uid)
	}); err != nil {
		return -1, err
	}
	return uid, cerr
}

func (k *Keeper) attach(w http.ResponseWriter, r *http.Request) {
	k.handlers.Add(1)
	defer k.handlers.Done()
	device := r.URL.Query().Get("device")
	if !reDevice.MatchString(device) || r.URL.Query().Get("owner") == "" {
		http.Error(w, "device", http.StatusBadRequest)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{Subprotocol}})
	if err != nil {
		return
	}
	c.SetReadLimit(MaxMessage)
	owner := r.URL.Query().Get("owner")
	// Each socket of the server gets a number, so its lines can be read
	// together: when it came, how long Asterisk took, its first message
	// each way, and how it ended (#2311)
	n := k.attaches.Add(1)
	start := time.Now()
	k.logf("device %s: socket %d attached", device, n)
	h, fresh, err := k.take(r.Context(), device, owner)
	if err != nil {
		k.logf("WARN: device %s: socket %d: Asterisk's WebSocket transport does not answer after %s: %v", device, n, ms(time.Since(start)), err)
		_ = c.Close(CloseAsterisk, "the phone system does not answer")
		return
	}
	how := "took over the held connection to Asterisk"
	if fresh {
		how = "connected to Asterisk"
	}
	k.logf("device %s: socket %d: %s in %s", device, n, how, ms(time.Since(start)))
	h.attach(c, n)
	ctx := context.Background()
	sent := false
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			k.logf("device %s: socket %d: the server side ended (%s) after %s", device, n, statusText(websocket.CloseStatus(err)), ms(time.Since(start)))
			h.detach(c, websocket.CloseStatus(err))
			return
		}
		// Logged before the write: Asterisk's answer, and its line, can
		// come before the write returns
		if !sent {
			sent = true
			k.logf("device %s: socket %d: first message to Asterisk after %s", device, n, ms(time.Since(start)))
		}
		wctx, cancel := context.WithTimeout(ctx, writeTimeout)
		began := time.Now()
		err = h.ast.Write(wctx, typ, data)
		cancel()
		if err != nil {
			h.end("Asterisk did not take a message")
			return
		}
		if d := time.Since(began); d > slowWrite {
			k.logf("WARN: device %s: socket %d: Asterisk took %s to take a message", device, n, ms(d))
		}
	}
}

// slowWrite is how long a write to Asterisk may take before it is logged.
const slowWrite = time.Second

// ms is a duration in whole milliseconds, for the log.
func ms(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) + " ms" }

// take returns the device's held connection when it was attached for the
// same owner, or ends it and dials Asterisk for a new one.
func (k *Keeper) take(ctx context.Context, device, owner string) (*held, bool, error) {
	k.mu.Lock()
	if h, ok := k.held[device]; ok {
		k.mu.Unlock()
		if h.owner == owner {
			return h, false, nil
		}
		h.end("the device was attached for another owner")
	} else {
		k.mu.Unlock()
	}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	ast, resp, err := websocket.Dial(dctx, k.Upstream, &websocket.DialOptions{Subprotocols: []string{Subprotocol}})
	cancel()
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, false, err
	}
	if ast.Subprotocol() != Subprotocol {
		_ = ast.CloseNow()
		return nil, false, errors.New("Asterisk did not take the subprotocol sip")
	}
	ast.SetReadLimit(MaxMessage)
	h := &held{k: k, device: device, owner: owner, ast: ast}
	k.mu.Lock()
	if k.held == nil {
		k.held = map[string]*held{}
	}
	if other, ok := k.held[device]; ok {
		// Another attach for the device dialled at the same time.
		k.mu.Unlock()
		_ = ast.CloseNow()
		if other.owner != owner {
			return nil, false, errors.New("another owner attached the device at the same time")
		}
		return other, false, nil
	}
	k.held[device] = h
	k.mu.Unlock()
	go h.fromAsterisk()
	return h, true, nil
}

// attach makes c, the server's socket n, the device's server side and
// sends it what waited.
func (h *held) attach(c *websocket.Conn, n int64) {
	h.mu.Lock()
	if h.ended {
		h.mu.Unlock()
		h.k.logf("device %s: socket %d: the connection to Asterisk ended meanwhile", h.device, n)
		_ = c.Close(CloseAsterisk, "the phone system closed the connection")
		return
	}
	old := h.server
	h.server = c
	h.serverN, h.attachedAt, h.heard = n, time.Now(), false
	if h.park != nil {
		h.park.Stop()
		h.park = nil
		h.k.logf("device %s: the browser is back; %d messages waited", h.device, len(h.buf))
	}
	var unsent []message
	for i, m := range h.buf {
		if h.send(c, m) != nil {
			// The new side failed already: keep the rest for the next.
			unsent = h.buf[i:]
			break
		}
	}
	h.buf, h.bufSize = unsent, 0
	for _, m := range unsent {
		h.bufSize += len(m.data)
	}
	h.mu.Unlock()
	if old != nil {
		_ = old.Close(CloseReplaced, "replaced by a newer connection")
	}
}

// detach handles the end of server side c: a normal close ends the
// connection, anything else parks it.
func (h *held) detach(c *websocket.Conn, status websocket.StatusCode) {
	h.mu.Lock()
	if h.server != c || h.ended {
		h.mu.Unlock()
		return
	}
	h.server = nil
	if status == websocket.StatusNormalClosure {
		h.mu.Unlock()
		h.end("the browser left")
		return
	}
	h.parks++
	n := h.parks
	h.parkedUntil = time.Now().Add(h.k.parkFor())
	h.park = time.AfterFunc(h.k.parkFor(), func() {
		h.mu.Lock()
		still := h.server == nil && h.parks == n
		h.mu.Unlock()
		if still {
			h.end("the browser did not come back")
		}
	})
	h.mu.Unlock()
	h.k.logf("device %s: the server side dropped (%s); keeping the connection to Asterisk for %s", h.device, statusText(status), h.k.parkFor())
}

// send writes m to c; h.mu is held, so messages keep their order.
func (h *held) send(c *websocket.Conn, m message) error {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	return c.Write(ctx, m.typ, m.data)
}

// fromAsterisk passes Asterisk's messages to the server side, or keeps
// them while the browser is away.
func (h *held) fromAsterisk() {
	for {
		typ, data, err := h.ast.Read(context.Background())
		if err != nil {
			h.end("Asterisk closed the connection")
			return
		}
		h.mu.Lock()
		// Logged before the send: the server may answer it, or close,
		// and log that before the send returns
		if h.server != nil && !h.heard {
			h.heard = true
			h.k.logf("device %s: socket %d: first message from Asterisk after %s", h.device, h.serverN, ms(time.Since(h.attachedAt)))
		}
		if h.server != nil && h.send(h.server, message{typ, data}) == nil {
			h.mu.Unlock()
			continue
		}
		// No server side, or its write failed as the server went away:
		// the message waits for the reconnect.
		if len(h.buf) >= maxParked || h.bufSize+len(data) > maxParkedBytes {
			h.mu.Unlock()
			h.end("too much waited for the browser")
			return
		}
		h.buf = append(h.buf, message{typ, data})
		h.bufSize += len(data)
		h.mu.Unlock()
	}
}

// end closes both sides once and forgets the connection.
func (h *held) end(why string) {
	h.mu.Lock()
	if h.ended {
		h.mu.Unlock()
		return
	}
	h.ended = true
	if h.park != nil {
		h.park.Stop()
	}
	server := h.server
	h.server, h.buf = nil, nil
	h.mu.Unlock()
	h.k.mu.Lock()
	if h.k.held[h.device] == h {
		delete(h.k.held, h.device)
	}
	h.k.mu.Unlock()
	defer h.k.stopIfDrained()
	if server != nil {
		_ = server.Close(CloseAsterisk, "the phone system closed the connection")
	}
	_ = h.ast.Close(websocket.StatusNormalClosure, "")
	h.k.logf("device %s: closed the connection to Asterisk: %s", h.device, why)
}

func (k *Keeper) closeAll() {
	k.mu.Lock()
	all := make([]*held, 0, len(k.held))
	for _, h := range k.held {
		all = append(all, h)
	}
	k.mu.Unlock()
	for _, h := range all {
		h.end("the keeper stops")
	}
}

func statusText(s websocket.StatusCode) string {
	if s < 0 {
		return "no close"
	}
	return strconv.Itoa(int(s))
}

// Dial attaches a browser socket of device to the keeper at socket, for the
// server, on behalf of owner (the account and its sign-in session, see the
// package comment). The keeper must run as the server's own user.
func Dial(ctx context.Context, socket, device, owner string) (*websocket.Conn, error) {
	hc := &http.Client{Transport: &http.Transport{DialContext: ownUserDial(socket)}}
	c, resp, err := websocket.Dial(ctx, "ws://keeper/attach?device="+url.QueryEscape(device)+"&owner="+url.QueryEscape(owner),
		&websocket.DialOptions{HTTPClient: hc, Subprotocols: []string{Subprotocol}})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("sip keeper: %w", err)
	}
	return c, nil
}

// Status asks the keeper at socket how many connections it holds.
func Status(ctx context.Context, socket string) (int, error) {
	st, err := StatusOf(ctx, socket)
	return st.Held, err
}

// StatusOf asks the keeper at socket for its state.
func StatusOf(ctx context.Context, socket string) (State, error) {
	var st State
	err := keeperCall(ctx, socket, http.MethodGet, "/status", &st)
	return st, err
}

// StatusFor asks the keeper at socket for its state and whether it holds
// device's connection for owner: the server attaches a device to the
// keeper that holds it (#2319).
func StatusFor(ctx context.Context, socket, device, owner string) (State, error) {
	var st State
	q := url.Values{"device": {device}, "owner": {owner}}
	err := keeperCall(ctx, socket, http.MethodGet, "/status?"+q.Encode(), &st)
	return st, err
}

// Parked asks the keepers of a server for the devices they hold whose app is
// away, and for how much longer: after a restart of the server, the apps that
// are to come back (#3247). base is as in Sockets. A keeper that does not
// answer, or is from before this question, names none.
func Parked(ctx context.Context, base string) map[string]time.Duration {
	out := map[string]time.Duration{}
	for _, socket := range Sockets(base) {
		if _, err := os.Stat(socket); err != nil {
			continue
		}
		var st State
		if err := keeperCall(ctx, socket, http.MethodGet, "/status?parked=1", &st); err != nil {
			continue
		}
		for device, ms := range st.Parked {
			// Never longer than a keeper holds one, whatever it says
			if left := time.Duration(min(ms, ParkFor.Milliseconds())) * time.Millisecond; left > 0 {
				out[device] = max(out[device], left)
			}
		}
	}
	return out
}

// Drain asks the keeper at socket to end once it holds no connection
// (an update started a newer one beside it, #2319).
func Drain(ctx context.Context, socket string) (State, error) {
	var st State
	err := keeperCall(ctx, socket, http.MethodPost, "/drain", &st)
	return st, err
}

func keeperCall(ctx context.Context, socket, method, path string, out *State) error {
	// Each call has a client of its own, so nobody would use an idle connection again
	hc := &http.Client{Transport: &http.Transport{DialContext: ownUserDial(socket), DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(ctx, method, "http://keeper"+path, nil)
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sip keeper: %s %s answered %d", method, path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// ownUserDial dials socket and keeps the connection only when the process
// at its other end runs as this process's user: the server trusts no other
// keeper.
func ownUserDial(socket string) func(ctx context.Context, _, _ string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		c, err := d.DialContext(ctx, "unix", socket)
		if err != nil {
			return nil, err
		}
		uid, err := peerUID(c.(*net.UnixConn))
		if err != nil || uid != os.Getuid() {
			_ = c.Close()
			return nil, fmt.Errorf("the process at %s runs as uid %d, not as this server's user", socket, uid)
		}
		return c, nil
	}
}

// Answering reports whether a keeper answers at socket, so a second one
// does not take a live socket from the first.
func Answering(socket string) bool {
	c, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
