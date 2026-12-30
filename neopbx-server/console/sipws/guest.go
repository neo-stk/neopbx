package sipws

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ws"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// GuestPath is the guest socket's address on the console's origin.
const GuestPath = "/ws/widget-sip"

// GuestCall is a grant the socket opened: the live chat widget's
// (widget.GuestCall).
type GuestCall interface {
	// ID names the call. A grant opened again for a visitor who came back
	// has the same.
	ID() string
	// SIPUser is the only From the socket lets through.
	SIPUser() string
	// Ended is closed when the call ended or the grant was dropped.
	Ended() <-chan struct{}
	// Longest is the longest the call may last.
	Longest() time.Duration
	// Away says whether the visitor's page is gone while the call goes on.
	Away(away bool)
	// Release frees the grant's slot.
	Release()
}

// GuestCalls is the part of the server's link to Asterisk that ends the call
// of a visitor who is gone (engine.HangUpGuest).
type GuestCalls interface {
	HangUpGuest(ctx context.Context, id string) (bool, error)
}

// GuestGrants opens grants: once per token, for an origin the grant's
// widget lists, when the address is not blocked in the widget's department.
type GuestGrants interface {
	OpenGuest(ctx context.Context, token, origin, address string) (GuestCall, error)
}

// The guest socket carries the SIP of a website visitor's call through a
// live chat widget (docs/live-chat.md). It differs from the web caller's
// socket in who may open it and what may pass:
//
//   - no session: the upgrade carries a one-time grant (?grant=) the
//     widget's call route issued, and its Origin must be one of the
//     widget's allowed origins;
//   - the browser may send only what one outgoing call needs: INVITE to
//     the guest target, and ACK, BYE, CANCEL, UPDATE and PRACK inside it,
//     with From naming its slot and no credentials; responses pass;
//   - the socket ends with the call, when the grant is dropped, when no
//     INVITE came within GuestInviteWithin, and at the call's longest
//     time plus GuestRingAllowance;
//   - a socket that closes during the call leaves it up for GuestAwayFor.
//     The visitor may have reloaded the page or changed the network, and
//     comes back with a new token for the same call (widget.CallBack):
//     the connection to Asterisk is still there and goes on with the new
//     socket. Else the server hangs the call up, so nobody rings for, waits
//     for or talks to a visitor who is gone.

// The guest socket's limits.
const (
	GuestInviteWithin  = 30 * time.Second
	GuestRingAllowance = 2 * time.Minute
	// guestLinger is how long the socket stays after the call ended, so
	// the BYE of either side gets its answer.
	guestLinger = 2 * time.Second
	// GuestAwayFor is how long a call waits for its visitor to come back.
	GuestAwayFor = 10 * time.Second
	// guestHeartbeat is how often a guest's socket is pinged: a browser
	// that is gone without a word is noticed after two of them.
	guestHeartbeat = 5 * time.Second
	// guestKept is how many of Asterisk's messages wait for a visitor who
	// is away: an answer, a hold and what else the other side may do.
	guestKept = 32
)

// guestMethods are the requests a guest's browser sends.
var guestMethods = map[string]bool{"INVITE": true, "ACK": true, "BYE": true, "CANCEL": true, "UPDATE": true, "PRACK": true}

var (
	errGuestOutside = errors.New("a request outside the call that is no INVITE to the guest target")
	errGuestCreds   = errors.New("credentials on a guest socket")
)

// checkFromGuest decides whether a message of a guest's browser may go to
// Asterisk on the socket of slot user.
func checkFromGuest(msg []byte, user string) error {
	if len(msg) > 0 && len(bytes.Trim(msg, "\r\n")) == 0 && len(msg) <= 4 {
		return nil
	}
	first, headers, err := oneMessage(msg)
	if err != nil {
		return err
	}
	if strings.HasPrefix(first, "SIP/2.0 ") {
		return nil
	}
	parts := strings.Split(first, " ")
	if len(parts) != 3 || parts[2] != "SIP/2.0" {
		return errNotSIP
	}
	method, ruri := parts[0], parts[1]
	if !guestMethods[method] {
		return errMethod
	}
	var from, to string
	var haveFrom, haveTo bool
	for _, line := range headers {
		if line == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			return errHeaderFolded
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			return errNotSIP
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "from", "f":
			if haveFrom {
				return errTwice
			}
			from, haveFrom = value, true
		case "to", "t":
			if haveTo {
				return errTwice
			}
			to, haveTo = value, true
		case "authorization", "proxy-authorization":
			return errGuestCreds
		}
	}
	if !haveFrom {
		return errMissingFrom
	}
	if !haveTo {
		return errMissingTo
	}
	if uriUser(from) != user {
		return errFromUser
	}
	if hasTag(to) {
		return nil
	}
	// Outside a dialog only the INVITE to the target, and the CANCEL of
	// it, which carries the INVITE's To without a tag.
	if method != "INVITE" && method != "CANCEL" {
		return errGuestOutside
	}
	if uriUser("<"+ruri+">") != engine.GuestTarget || uriUser(to) != engine.GuestTarget {
		return errGuestOutside
	}
	return nil
}

// Guests is the guest socket.
type Guests struct {
	grants   GuestGrants
	upstream string
	now      func() time.Time
	// inviteWithin and awayFor override GuestInviteWithin and GuestAwayFor,
	// for tests.
	inviteWithin time.Duration
	awayFor      time.Duration

	mu    sync.Mutex
	calls GuestCalls
	// open are the calls by their ID.
	open map[string]*guestLink
}

// RegisterGuests adds the guest socket. upstream is Asterisk's WebSocket
// transport; empty takes the web caller proxy's.
func RegisterGuests(p *Proxy, grants GuestGrants, upstream string) *Guests {
	if upstream == "" {
		upstream = p.upstream
	}
	g := &Guests{grants: grants, upstream: upstream, now: time.Now, inviteWithin: GuestInviteWithin, awayFor: GuestAwayFor, open: map[string]*guestLink{}}
	if p.d.Sockets != nil && grants != nil {
		p.d.Sockets.Handle(GuestPath, g.socket)
	}
	return g
}

// SetInviteWithin changes GuestInviteWithin, for tests.
func (g *Guests) SetInviteWithin(d time.Duration) { g.inviteWithin = d }

// SetAwayFor changes GuestAwayFor, for tests.
func (g *Guests) SetAwayFor(d time.Duration) { g.awayFor = d }

// EndCallsThrough sets how the call of a visitor who is gone ends.
func (g *Guests) EndCallsThrough(calls GuestCalls) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = calls
}

func (g *Guests) socket(u *ws.Upgrade) {
	token := u.R.URL.Query().Get("grant")
	var call GuestCall
	if !u.CheckOriginWith(func(origin string) bool {
		c, err := g.grants.OpenGuest(u.R.Context(), token, origin, kit.ClientIP(u.R))
		call = c
		return err == nil
	}) {
		return
	}
	g.mu.Lock()
	l := g.open[call.ID()]
	g.mu.Unlock()
	if l != nil {
		g.back(u, l)
		return
	}
	release := sync.OnceFunc(call.Release)
	defer release()
	if !offersSIP(u.R) {
		u.Refuse(http.StatusBadRequest)
		return
	}
	if g.upstream == "" {
		u.Refuse(http.StatusServiceUnavailable)
		return
	}
	dctx, cancel := context.WithTimeout(u.R.Context(), dialTimeout)
	ast, resp, err := websocket.Dial(dctx, g.upstream, &websocket.DialOptions{Subprotocols: []string{Subprotocol}})
	cancel()
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil || ast.Subprotocol() != Subprotocol {
		if err == nil {
			_ = ast.CloseNow()
		}
		logging.Logf("sipws", "WARN: guest %s: Asterisk's WebSocket transport does not answer: %v", call.SIPUser(), err)
		u.Refuse(http.StatusServiceUnavailable)
		return
	}
	ast.SetReadLimit(MaxUpstreamBytes)
	conn, ok := g.accept(u)
	if !ok {
		_ = ast.CloseNow()
		return
	}
	defer conn.Wait()
	logging.Logf("sipws", "guest %s: socket open", call.SIPUser())
	l = &guestLink{g: g, call: call, ast: ast, conn: conn, bucket: newBucket(g.now(), MessagesPerSecond, Burst),
		next: make(chan *ws.Conn, 1), invited: make(chan struct{}), done: make(chan struct{})}
	g.mu.Lock()
	g.open[call.ID()] = l
	g.mu.Unlock()
	l.run()
	// The grant goes first: nobody comes back then, and a late INVITE finds
	// none
	release()
	g.mu.Lock()
	delete(g.open, call.ID())
	g.mu.Unlock()
	l.hangUp()
	logging.Logf("sipws", "guest %s: socket closed (%s)%s", call.SIPUser(), l.reason, endDetail(l.reason))
}

func (g *Guests) accept(u *ws.Upgrade) (*ws.Conn, bool) {
	return u.Accept(ws.AcceptOptions{Kind: "guest", MaxPayload: MaxMessageBytes, Subprotocols: []string{Subprotocol}, Heartbeat: guestHeartbeat})
}

// back gives a call the new socket of its visitor. The one before may still
// look open here, as after a change of the network.
func (g *Guests) back(u *ws.Upgrade, l *guestLink) {
	if !offersSIP(u.R) {
		u.Refuse(http.StatusBadRequest)
		return
	}
	conn, ok := g.accept(u)
	if !ok {
		return
	}
	defer conn.Wait()
	select {
	case l.next <- conn:
	case <-l.done:
		conn.Close(int(websocket.StatusNormalClosure), "the call ended")
		return
	}
	l.mu.Lock()
	old := l.conn
	l.mu.Unlock()
	if old != nil && old != conn {
		// Without a goodbye: nobody may be there to answer it
		old.CloseNow()
	}
	select {
	case <-l.done:
		conn.Close(int(websocket.StatusNormalClosure), "the call ended")
	case <-conn.Context().Done():
	}
}

// guestLink is a visitor's call: one connection to Asterisk, and the
// browser's socket, which another one may follow.
type guestLink struct {
	g      *Guests
	call   GuestCall
	ast    *websocket.Conn
	bucket *bucket
	// next is the socket of a visitor who came back.
	next chan *ws.Conn
	// invited is closed with the first INVITE, done when the call is over
	// for the socket.
	invited chan struct{}
	done    chan struct{}
	once    sync.Once
	reason  string

	mu sync.Mutex
	// conn is the browser's socket, nil while the visitor is away.
	conn *ws.Conn
	// kept are Asterisk's messages for a visitor who is away; answer is the
	// answer to the INVITE until the browser confirmed it, because one sent
	// into a socket that was gone already is lost.
	kept   []guestMessage
	answer *guestMessage
	// left is true once the browser ended the call itself.
	left bool
}

type guestMessage struct {
	binary bool
	data   []byte
}

// end is the end of the link; the first reason counts.
func (l *guestLink) end(reason string, code int, text string) {
	l.once.Do(func() {
		l.reason = reason
		close(l.done)
		l.mu.Lock()
		conn := l.conn
		l.mu.Unlock()
		if conn != nil {
			conn.Close(code, text)
		}
	})
}

func (l *guestLink) over() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

// run carries the call until it is over or its visitor is gone for good.
func (l *guestLink) run() {
	actx, acancel := context.WithCancel(context.Background())
	defer acancel()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); l.fromAsterisk(actx) }()
	go func() { defer wg.Done(); l.limits() }()
	conn := l.conn
	for conn != nil {
		why := l.fromBrowser(conn)
		conn = l.await(conn, why)
	}
	_ = l.ast.Close(websocket.StatusNormalClosure, "")
	acancel()
	wg.Wait()
	_ = l.ast.CloseNow()
}

// await waits for the visitor whose socket closed and answers the new one,
// or nil when the link ended.
func (l *guestLink) await(old *ws.Conn, why string) *ws.Conn {
	l.mu.Lock()
	l.conn = nil
	left := l.left
	l.mu.Unlock()
	select {
	case <-l.invited:
	default:
		left = true // nothing to come back to
	}
	if l.over() {
		return nil
	}
	if left || old.ServerStopping() {
		l.end(why, int(websocket.StatusNormalClosure), "")
		return nil
	}
	l.call.Away(true)
	t := time.NewTimer(l.g.awayFor)
	defer t.Stop()
	select {
	case conn := <-l.next:
		if !l.attach(conn) {
			return nil
		}
		logging.Logf("sipws", "guest %s: back in the call", l.call.SIPUser())
		return conn
	case <-t.C:
		l.end(why, int(websocket.StatusNormalClosure), "")
	case <-old.ServerDone():
		l.end(why, int(websocket.StatusNormalClosure), "")
	case <-l.done:
	}
	return nil
}

// attach goes on with a visitor's new socket: what Asterisk said meanwhile
// comes first.
func (l *guestLink) attach(conn *ws.Conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.over() {
		conn.Close(int(websocket.StatusNormalClosure), "the call ended")
		return false
	}
	l.call.Away(false)
	if l.answer != nil {
		conn.Send(l.answer.binary, l.answer.data)
	}
	for _, m := range l.kept {
		if l.answer == nil || !bytes.Equal(m.data, l.answer.data) {
			conn.Send(m.binary, m.data)
		}
	}
	l.kept = nil
	l.conn = conn
	return true
}

// fromAsterisk passes Asterisk's messages to the browser, or keeps them.
func (l *guestLink) fromAsterisk(ctx context.Context) {
	for {
		typ, data, err := l.ast.Read(ctx)
		if err != nil {
			l.end("asterisk", CloseAsterisk, "the phone system closed the connection")
			return
		}
		m := guestMessage{binary: typ == websocket.MessageBinary, data: data}
		l.mu.Lock()
		if answersInvite(data) {
			l.answer = &m
		}
		conn := l.conn
		if conn == nil && len(l.kept) < guestKept {
			l.kept = append(l.kept, m)
		}
		l.mu.Unlock()
		for conn != nil && !conn.SendWait(m.binary, m.data) {
			// This socket is gone: keep it, or give it to the next one
			l.mu.Lock()
			next := l.conn
			if next == conn {
				next = nil
			}
			if next == nil && len(l.kept) < guestKept {
				l.kept = append(l.kept, m)
			}
			l.mu.Unlock()
			conn = next
		}
	}
}

// answersInvite reports a 2xx to an INVITE.
func answersInvite(msg []byte) bool {
	if !bytes.HasPrefix(msg, []byte("SIP/2.0 2")) {
		return false
	}
	_, headers, err := oneMessage(msg)
	if err != nil {
		return false
	}
	for _, h := range headers {
		name, value, _ := strings.Cut(h, ":")
		if strings.EqualFold(strings.TrimSpace(name), "CSeq") {
			return strings.HasSuffix(strings.TrimSpace(value), "INVITE")
		}
	}
	return false
}

// limits ends the link at its times and with the call.
func (l *guestLink) limits() {
	first := time.NewTimer(l.g.inviteWithin)
	defer first.Stop()
	longest := time.NewTimer(l.call.Longest() + GuestRingAllowance)
	defer longest.Stop()
	invited := l.invited
	for {
		select {
		case <-l.done:
			return
		case <-invited:
			invited = nil
			first.Stop()
		case <-first.C:
			l.end("no_call", int(websocket.StatusNormalClosure), "no call")
			return
		case <-longest.C:
			l.end("too_long", int(websocket.StatusNormalClosure), "the call took too long")
			return
		case <-l.call.Ended():
			select {
			case <-time.After(guestLinger):
			case <-l.done:
				return
			}
			l.end("ended", int(websocket.StatusNormalClosure), "the call ended")
			return
		}
	}
}

// fromBrowser passes the browser's messages to Asterisk until its socket
// closes, and says why it did.
func (l *guestLink) fromBrowser(conn *ws.Conn) string {
	user := l.call.SIPUser()
	for {
		binary, data, err := conn.Read()
		if err != nil {
			if conn.HeartbeatLost() {
				return "heartbeat"
			}
			return "browser"
		}
		if !l.bucket.take(l.g.now()) {
			l.end("rate", ClosePolicy, "too many messages")
			return ""
		}
		if err := checkFromGuest(data, user); err != nil {
			logging.Logf("sipws", "WARN: guest %s sent %v; closing its socket", user, err)
			l.end("refused_message", ClosePolicy, "message refused")
			return ""
		}
		l.sent(data)
		typ := websocket.MessageText
		if binary {
			typ = websocket.MessageBinary
		}
		// Not the socket's own context: a write that is cut off closes the
		// connection to Asterisk
		wctx, wcancel := context.WithTimeout(context.Background(), 10*time.Second)
		err = l.ast.Write(wctx, typ, data)
		wcancel()
		if err != nil {
			l.end("asterisk", CloseAsterisk, "the phone system closed the connection")
			return ""
		}
	}
}

// sent notes what the browser's message means for the link.
func (l *guestLink) sent(data []byte) {
	method, _, _ := bytes.Cut(data, []byte(" "))
	switch string(method) {
	case "INVITE":
		select {
		case <-l.invited:
		default:
			close(l.invited)
		}
	case "ACK":
		l.mu.Lock()
		l.answer = nil
		l.mu.Unlock()
	case "BYE", "CANCEL":
		l.mu.Lock()
		l.left = true
		l.mu.Unlock()
	}
}

// hangUp ends the call in Asterisk when its visitor is gone and it is up.
func (l *guestLink) hangUp() {
	select {
	case <-l.invited:
	default:
		return
	}
	l.g.mu.Lock()
	calls := l.g.calls
	l.g.mu.Unlock()
	if calls == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), endCallsTimeout)
	defer cancel()
	up, err := calls.HangUpGuest(ctx, l.call.ID())
	if err != nil {
		logging.Logf("sipws", "WARN: guest %s is gone (%s) and the call could not be hung up; Asterisk ends it once it hears no audio: %v", l.call.SIPUser(), l.reason, err)
	}
	if up {
		logging.Logf("sipws", "guest %s is gone (%s); hung up the call", l.call.SIPUser(), l.reason)
	}
}
