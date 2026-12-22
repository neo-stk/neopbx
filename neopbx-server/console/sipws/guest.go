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
	// SIPUser is the only From the socket lets through.
	SIPUser() string
	// Ended is closed when the call ended or the grant was dropped.
	Ended() <-chan struct{}
	// Longest is the longest the call may last.
	Longest() time.Duration
	// Release frees the grant's slot.
	Release()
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
//     time plus GuestRingAllowance.

// The guest socket's limits.
const (
	GuestInviteWithin  = 30 * time.Second
	GuestRingAllowance = 2 * time.Minute
	// guestLinger is how long the socket stays after the call ended, so
	// the BYE of either side gets its answer.
	guestLinger = 2 * time.Second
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
	head, _, _ := bytes.Cut(msg, []byte("\r\n\r\n"))
	lines := strings.Split(string(head), "\r\n")
	first := lines[0]
	if strings.HasPrefix(first, "SIP/2.0 ") {
		if n := bytes.Count(head, []byte("\r\n")); bytes.Count(head, []byte("\n")) != n || bytes.Count(head, []byte("\r")) != n {
			return errLineEnd
		}
		return nil
	}
	if n := bytes.Count(head, []byte("\r\n")); bytes.Count(head, []byte("\n")) != n || bytes.Count(head, []byte("\r")) != n {
		return errLineEnd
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
	for _, line := range lines[1:] {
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
	// inviteWithin overrides GuestInviteWithin, for tests.
	inviteWithin time.Duration
}

// RegisterGuests adds the guest socket. upstream is Asterisk's WebSocket
// transport; empty takes the web caller proxy's.
func RegisterGuests(p *Proxy, grants GuestGrants, upstream string) *Guests {
	if upstream == "" {
		upstream = p.upstream
	}
	g := &Guests{grants: grants, upstream: upstream, now: time.Now, inviteWithin: GuestInviteWithin}
	if p.d.Sockets != nil && grants != nil {
		p.d.Sockets.Handle(GuestPath, g.socket)
	}
	return g
}

// SetInviteWithin changes GuestInviteWithin, for tests.
func (g *Guests) SetInviteWithin(d time.Duration) { g.inviteWithin = d }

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
	defer call.Release()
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
	conn, ok := u.Accept(ws.AcceptOptions{Kind: "guest", MaxPayload: MaxMessageBytes, Subprotocols: []string{Subprotocol}})
	if !ok {
		_ = ast.CloseNow()
		return
	}
	defer conn.Wait()
	logging.Logf("sipws", "guest %s: socket open", call.SIPUser())
	reason := g.run(conn, ast, call)
	logging.Logf("sipws", "guest %s: socket closed (%s)%s", call.SIPUser(), reason, endDetail(reason))
}

func (g *Guests) run(conn *ws.Conn, ast *websocket.Conn, call GuestCall) string {
	ctx, cancel := context.WithCancel(conn.Context())
	defer cancel()
	actx, acancel := context.WithCancel(context.Background())
	defer acancel()
	var once sync.Once
	reason := ""
	end := func(r string, code int, text string) {
		once.Do(func() {
			reason = r
			conn.Close(code, text)
			cancel()
		})
	}
	var wg sync.WaitGroup
	wg.Add(2)
	// Asterisk to the browser
	go func() {
		defer wg.Done()
		for {
			typ, data, err := ast.Read(actx)
			if err != nil {
				end("asterisk", CloseAsterisk, "the phone system closed the connection")
				return
			}
			if !conn.SendWait(typ == websocket.MessageBinary, data) {
				return
			}
		}
	}()
	invited := make(chan struct{})
	// The time limits and the end of the call
	go func(invited chan struct{}) {
		defer wg.Done()
		first := time.NewTimer(g.inviteWithin)
		defer first.Stop()
		longest := time.NewTimer(call.Longest() + GuestRingAllowance)
		defer longest.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-invited:
				invited = nil
				first.Stop()
			case <-first.C:
				end("no_call", int(websocket.StatusNormalClosure), "no call")
				return
			case <-longest.C:
				end("too_long", int(websocket.StatusNormalClosure), "the call took too long")
				return
			case <-call.Ended():
				select {
				case <-time.After(guestLinger):
				case <-ctx.Done():
					return
				}
				end("ended", int(websocket.StatusNormalClosure), "the call ended")
				return
			}
		}
	}(invited)
	bucket := newBucket(g.now(), MessagesPerSecond, Burst)
	sentInvite := false
	for {
		binary, data, err := conn.Read()
		if err != nil {
			why := "browser"
			if conn.HeartbeatLost() {
				why = "heartbeat"
			}
			end(why, int(websocket.StatusNormalClosure), "")
			break
		}
		if !bucket.take(g.now()) {
			end("rate", ClosePolicy, "too many messages")
			break
		}
		if err := checkFromGuest(data, call.SIPUser()); err != nil {
			logging.Logf("sipws", "WARN: guest %s sent %v; closing its socket", call.SIPUser(), err)
			end("refused_message", ClosePolicy, "message refused")
			break
		}
		if !sentInvite && bytes.HasPrefix(data, []byte("INVITE ")) {
			sentInvite = true
			close(invited)
		}
		typ := websocket.MessageText
		if binary {
			typ = websocket.MessageBinary
		}
		wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
		err = ast.Write(wctx, typ, data)
		wcancel()
		if err != nil {
			end("asterisk", CloseAsterisk, "the phone system closed the connection")
			break
		}
	}
	_ = ast.Close(websocket.StatusNormalClosure, "")
	acancel()
	wg.Wait()
	_ = ast.CloseNow()
	return reason
}
