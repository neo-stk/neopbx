package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/icholy/digest"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// The gateway as a SIP client of the device that has the site's own emergency
// line: calls, the sign-in and the check whether the device is there. One UDP
// socket carries all of it.

const (
	// sipT1 is the first pause before a request goes out again, sipT2 the
	// longest (RFC 3261, 17.1).
	sipT1 = 500 * time.Millisecond
	sipT2 = 4 * time.Second
	// deviceSilent is how long the device gets for its first word, 100 Trying
	// included.
	deviceSilent = 4 * time.Second
	// deviceSlow is how long a device that said it is trying gets to ring: a
	// mobile adapter may need a while to find its network. The server gets the
	// call meanwhile when it is there (waiting.deliver).
	deviceSlow = 20 * time.Second
	// hangUpFor is how long a BYE or a CANCEL is sent again.
	hangUpFor = 8 * time.Second
	// deviceLate is how long the first word of a device is waited for after its call was
	// given up, to take the call back there: it may have the INVITE all the same.
	deviceLate = 32 * time.Second
)

var errDeviceSilent = errors.New("the device does not answer")

// device is the device of the line, as long as its settings stay the same.
type device struct {
	line  sbc.EmergencyLine
	peer  netip.AddrPort
	conn  *net.UDPConn
	local netip.AddrPort
	log   *Logger

	mu       sync.Mutex
	callerID string                       // the site's, for the calls to come
	calls    map[string]*deviceCall       // by Call-ID
	asks     map[string]chan *sbc.Message // by branch
	seq      uint64                       // of the REGISTERs
	id       string                       // their Call-ID and tag
}

func randomID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// openDevice opens the socket toward the device. bind is the address of it,
// invalid for the one the route to the device takes.
func openDevice(line sbc.EmergencyLine, bind netip.Addr, log *Logger) (*device, error) {
	addr, err := netip.ParseAddr(line.Address)
	if err != nil {
		return nil, err
	}
	d := &device{line: line, peer: netip.AddrPortFrom(addr, uint16(line.Port)), log: log, id: randomID(), callerID: line.CallerID,
		calls: map[string]*deviceCall{}, asks: map[string]chan *sbc.Message{}}
	if !bind.IsValid() {
		c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(d.peer))
		if err != nil {
			return nil, err
		}
		bind = c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
		c.Close()
	}
	if d.conn, err = net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(bind, 0))); err != nil {
		return nil, err
	}
	d.local = netip.AddrPortFrom(bind.WithZone(""), uint16(d.conn.LocalAddr().(*net.UDPAddr).Port))
	go d.read()
	return d, nil
}

func (d *device) close() { d.conn.Close() }

func (d *device) shows(callerID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.callerID = callerID
}

func (d *device) send(raw []byte) { _, _ = d.conn.WriteToUDPAddrPort(raw, d.peer) }

// read hands what the device sends to its call or question.
func (d *device) read() {
	buf := make([]byte, sbc.MaxSIP)
	for {
		n, from, err := d.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue // an ICMP error of an earlier packet
		}
		if from.Addr().Unmap() != d.peer.Addr() {
			continue
		}
		msg, err := sbc.ParseMessage(buf[:n])
		if err != nil {
			continue
		}
		d.log.Debugf("from the emergency line's device: %s", msg.Redacted())
		d.mu.Lock()
		call, ask := d.calls[msg.CallID()], d.asks[branch(msg)]
		d.mu.Unlock()
		switch {
		case !msg.Request && ask != nil:
			select {
			case ask <- msg:
			default:
			}
		case call != nil:
			select {
			case call.in <- msg:
			case <-call.done:
			default:
			}
		case !msg.Request || msg.Method == "ACK":
		case msg.Method == "OPTIONS":
			d.send(sbc.Response(msg, 200, "OK"))
		case msg.Method == "INVITE":
			// The line is for calls that go out
			d.send(sbc.Response(msg, 480, "Temporarily Unavailable"))
		default:
			d.send(sbc.Response(msg, 481, "Call/Transaction Does Not Exist"))
		}
	}
}

// branch is the branch of the first Via.
func branch(m *sbc.Message) string {
	for _, p := range strings.Split(m.Header("Via"), ";") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(p), "branch="); ok {
			return v
		}
	}
	return ""
}

// host is the device's address as a URI has it.
func (d *device) host() string { return d.peer.String() }

func (d *device) user() string {
	if d.line.User != "" {
		return d.line.User
	}
	return "neopbx"
}

// request writes a request. lines are the headers after the ones every request
// has.
func (d *device) request(method, uri, branch, from, to, callID string, seq uint64, sdp []byte, lines ...string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=%s;rport\r\nMax-Forwards: 70\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %d %s\r\n",
		method, uri, d.local, branch, from, to, callID, seq, method)
	if method != "ACK" && method != "CANCEL" {
		fmt.Fprintf(&b, "Contact: <sip:%s@%s>\r\nUser-Agent: neopbx-sbc\r\nAllow: INVITE, ACK, CANCEL, BYE, OPTIONS, UPDATE\r\n", d.user(), d.local)
	}
	for _, l := range lines {
		if l != "" {
			b.WriteString(l + "\r\n")
		}
	}
	if len(sdp) > 0 {
		b.WriteString("Content-Type: application/sdp\r\n")
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n%s", len(sdp), sdp)
	return []byte(b.String())
}

func newBranch() string { return "z9hG4bK" + randomID() }

// credentials answers the challenge of a 401 or 407 with a header line, "" when
// the line has no account or the challenge cannot be answered.
func (d *device) credentials(res *sbc.Message, method, uri string) string {
	ask, answer := "WWW-Authenticate", "Authorization"
	if res.Status == 407 {
		ask, answer = "Proxy-Authenticate", "Proxy-Authorization"
	}
	if d.line.User == "" || res.Status != 401 && res.Status != 407 {
		return ""
	}
	for _, v := range res.Headers(ask) {
		chal, err := digest.ParseChallenge(v)
		if err != nil {
			continue
		}
		cred, err := digest.Digest(chal, digest.Options{Method: method, URI: uri, Username: d.line.User, Password: d.line.Password})
		if err == nil {
			return answer + ": " + cred.String()
		}
	}
	return ""
}

// ask sends a request that is no INVITE, again until its final answer.
func (d *device) ask(ctx context.Context, build func(branch, auth string) []byte, method, uri string) (*sbc.Message, error) {
	auth := ""
	for {
		br := newBranch()
		res := make(chan *sbc.Message, 4)
		d.mu.Lock()
		d.asks[br] = res
		d.mu.Unlock()
		msg, err := d.askOnce(ctx, build(br, auth), res)
		d.mu.Lock()
		delete(d.asks, br)
		d.mu.Unlock()
		if err != nil || auth != "" {
			return msg, err
		}
		if auth = d.credentials(msg, method, uri); auth == "" {
			return msg, nil
		}
	}
}

func (d *device) askOnce(ctx context.Context, raw []byte, res <-chan *sbc.Message) (*sbc.Message, error) {
	pause := sipT1
	for {
		d.send(raw)
		t := time.NewTimer(pause)
		for waits := true; waits; {
			select {
			case m := <-res:
				if m.Status >= 200 {
					t.Stop()
					return m, nil
				}
			case <-t.C:
				waits = false
			case <-ctx.Done():
				t.Stop()
				return nil, errDeviceSilent
			}
		}
		pause = min(2*pause, sipT2)
	}
}

// check asks whether the line is there: with an account it signs in, since many
// devices take calls only from accounts that did.
func (d *device) check(ctx context.Context) sbc.LineState {
	ctx, cancel := context.WithTimeout(ctx, deviceSilent)
	defer cancel()
	method, lines := "OPTIONS", []string{"Accept: application/sdp"}
	if d.line.User != "" {
		method, lines = "REGISTER", []string{fmt.Sprintf("Expires: %d", int(2*lineCheck/time.Second))}
	}
	uri := "sip:" + d.host()
	me := fmt.Sprintf("<sip:%s@%s>", d.user(), d.host())
	res, err := d.ask(ctx, func(branch, auth string) []byte {
		d.mu.Lock()
		d.seq++
		seq := d.seq
		d.mu.Unlock()
		return d.request(method, uri, branch, me+";tag="+d.id, me, d.id, seq, nil, append(lines, auth)...)
	}, method, uri)
	st := sbc.LineState{State: sbc.LineOK, At: time.Now().Unix()}
	switch {
	case err != nil:
		st.State = sbc.LineSilent
	case method == "REGISTER" && res.Status >= 300:
		st.State, st.Status = sbc.LineRefused, res.Status
	}
	return st
}

// answers asks the device until it answers anything, or ctx ends.
func (d *device) answers(ctx context.Context) bool {
	for ctx.Err() == nil {
		if d.check(ctx).State != sbc.LineSilent {
			return true
		}
	}
	return false
}

// deviceCall is a call the gateway places at the device. Its events come on out:
// provisional answers that say something, one final answer, and the end.
type deviceCall struct {
	d      *device
	number string
	offer  []byte
	callID string
	from   string
	// identity is the header line with the site's emergency caller ID
	identity string
	in       chan *sbc.Message
	stop     chan struct{} // closed to hang up
	once     sync.Once
	out      chan deviceEvent
	left     bool          // out is closed; only the call's own goroutine looks at it
	done     chan struct{} // closed when the call is over
	word     chan struct{} // closed at the device's first word
	// answerSDP answers an offer the device makes during the call.
	answerSDP func(offer []byte) []byte
}

type deviceEvent struct {
	kind deviceKind
	msg  *sbc.Message // nil when the device said nothing
}

type deviceKind int

const (
	deviceRings    deviceKind = iota // 180, 183
	deviceAnswered                   // 200
	deviceFailed                     // a refusal, or silence
	deviceEnded                      // an answered call is over
)

// dial places a call. The caller reads out until deviceFailed or deviceEnded, and may
// wait until it is closed: the device was told by then, or has not said a word.
func (d *device) dial(number string, offer []byte, answerSDP func([]byte) []byte) *deviceCall {
	c := &deviceCall{d: d, number: number, offer: offer, callID: randomID(), in: make(chan *sbc.Message, 32),
		stop: make(chan struct{}), out: make(chan deviceEvent, 8), done: make(chan struct{}), word: make(chan struct{}), answerSDP: answerSDP}
	d.mu.Lock()
	name := ""
	if d.callerID != "" {
		name = strconv.Quote(d.callerID) + " "
		c.identity = fmt.Sprintf("P-Asserted-Identity: <sip:%s@%s>", d.callerID, d.host())
	}
	d.calls[c.callID] = c
	d.mu.Unlock()
	c.from = fmt.Sprintf("%s<sip:%s@%s>;tag=%s", name, d.user(), d.host(), randomID())
	go c.run()
	return c
}

// spoke notes the device's first word, which may come to the second INVITE, too.
func (c *deviceCall) spoke() {
	select {
	case <-c.word:
	default:
		close(c.word)
	}
}

// silent reports whether the device has not said a word yet.
func (c *deviceCall) silent() bool {
	select {
	case <-c.word:
		return false
	default:
		return true
	}
}

// hangUp ends the call, whatever its state.
func (c *deviceCall) hangUp() { c.once.Do(func() { close(c.stop) }) }

func (c *deviceCall) tell(kind deviceKind, msg *sbc.Message) {
	if !c.left {
		c.out <- deviceEvent{kind, msg}
	}
}

// leave has whoever dialled wait no longer. What the device says from now on only the
// call itself hears.
func (c *deviceCall) leave() {
	if !c.left {
		c.left = true
		close(c.out)
	}
}

func (c *deviceCall) run() {
	defer func() {
		close(c.done)
		c.d.mu.Lock()
		delete(c.d.calls, c.callID)
		c.d.mu.Unlock()
		c.leave()
	}()
	res, seq, uri := c.invite()
	if res == nil || res.Status >= 300 {
		c.tell(deviceFailed, res)
		return
	}
	to := res.Header("To")
	target := sbc.URI(res.Header("Contact"))
	if target == "" {
		target = uri
	}
	var route []string
	rr := res.Headers("Record-Route")
	for i := len(rr) - 1; i >= 0; i-- {
		route = append(route, "Route: "+rr[i])
	}
	ack := func() {
		c.d.send(c.d.request("ACK", target, newBranch(), c.from, to, c.callID, seq, nil, route...))
	}
	ack()
	bye := func() {
		ctx, cancel := context.WithTimeout(context.Background(), hangUpFor)
		defer cancel()
		_, _ = c.d.ask(ctx, func(branch, auth string) []byte {
			seq++
			return c.d.request("BYE", target, branch, c.from, to, c.callID, seq, nil, append(route, auth)...)
		}, "BYE", target)
	}
	select {
	case <-c.stop: // the answer crossed the hang-up
		bye()
		c.tell(deviceFailed, nil)
		return
	default:
	}
	c.tell(deviceAnswered, res)
	for {
		select {
		case <-c.stop:
			bye()
			c.tell(deviceEnded, nil)
			return
		case m := <-c.in:
			switch {
			case !m.Request && m.CSeqMethod() == "INVITE" && m.Status >= 200 && m.Status < 300:
				ack() // the ACK got lost
			case !m.Request || m.Method == "ACK":
			case m.Method == "BYE":
				c.d.send(sbc.Response(m, 200, "OK"))
				c.tell(deviceEnded, m)
				return
			default:
				c.d.send(c.reply(m))
			}
		}
	}
}

// reply answers a request of the device inside the call.
func (c *deviceCall) reply(m *sbc.Message) []byte {
	if m.Method != "INVITE" && m.Method != "UPDATE" {
		return sbc.Response(m, 200, "OK")
	}
	var sdp []byte
	if m.HasSDP() {
		sdp = c.answerSDP(m.Body)
	}
	return sbc.ResponseWith(m, 200, "OK", []string{fmt.Sprintf("Contact: <sip:%s@%s>", c.d.user(), c.d.local)}, sdp)
}

// invite sends the INVITE until its final answer, nil when the device says
// nothing or the call was hung up before.
func (c *deviceCall) invite() (res *sbc.Message, seq uint64, uri string) {
	uri = fmt.Sprintf("sip:%s@%s", c.number, c.d.host())
	to := "<" + uri + ">"
	auth := ""
	for {
		select {
		case <-c.stop:
			return nil, seq, uri
		default:
		}
		seq++
		br := newBranch()
		raw := c.d.request("INVITE", uri, br, c.from, to, c.callID, seq, c.offer, c.identity, auth)
		res = c.transaction(raw, br, uri, to, seq)
		if res == nil || auth != "" {
			return res, seq, uri
		}
		if auth = c.d.credentials(res, "INVITE", uri); auth == "" {
			return res, seq, uri
		}
	}
}

func (c *deviceCall) transaction(raw []byte, br, uri, to string, seq uint64) *sbc.Message {
	c.d.send(raw)
	pause := sipT1
	again := time.NewTimer(pause)
	defer again.Stop()
	silent := time.NewTimer(deviceSilent)
	defer silent.Stop()
	slow := time.NewTimer(deviceSlow)
	defer slow.Stop()
	heard, stopping := false, false
	stop := c.stop
	var over <-chan time.Time
	cancel := func() {
		c.d.send(c.d.request("CANCEL", uri, br, c.from, to, c.callID, seq, nil))
	}
	for {
		select {
		case <-again.C:
			switch {
			case !heard && !stopping:
				c.d.send(raw)
			case heard && stopping:
				cancel()
			default:
				continue
			}
			pause = min(2*pause, sipT2)
			again.Reset(pause)
		case <-silent.C:
			if !heard {
				// The call goes on elsewhere at once. The device may only be late
				c.tell(deviceFailed, nil)
				c.leave()
				c.hangUp()
			}
		case <-over:
			return nil
		case <-slow.C:
			// The call goes on elsewhere at once, and the device is told
			c.tell(deviceFailed, nil)
			c.hangUp()
		case <-stop:
			// A CANCEL may only follow the device's first word
			stop, stopping = nil, true
			over = time.After(hangUpFor)
			if heard {
				cancel()
				pause = sipT1
				again.Reset(pause)
			} else {
				again.Stop()
				over = time.After(deviceLate)
			}
		case m := <-c.in:
			if m.Request || m.CSeqNumber() != seq || m.CSeqMethod() != "INVITE" {
				if m.Request && m.Method != "ACK" {
					c.d.send(c.reply(m))
				}
				continue
			}
			if !heard {
				heard = true
				c.spoke()
				if stopping && m.Status < 200 { // a final answer leaves nothing to cancel
					over = time.After(hangUpFor)
					cancel()
					pause = sipT1
					again.Reset(pause)
				}
			}
			switch {
			case m.Status >= 300:
				c.d.send(c.d.request("ACK", uri, br, c.from, m.Header("To"), c.callID, seq, nil))
				if stopping {
					return nil
				}
				return m
			case m.Status >= 200:
				return m
			case m.Status > 100 && !stopping:
				slow.Stop()
				c.tell(deviceRings, m)
			}
		}
	}
}
