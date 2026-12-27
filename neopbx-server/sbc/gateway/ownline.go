package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// The emergency line of the site's own (docs/sbc.md, "A line of the site's own"):
// while the server cannot take a call, the gateway places the site's emergency
// calls itself, at a device on the site's network. A call that it does not get
// through there goes on waiting for the server as if there were no such line.

const (
	// lineCheck is how often the gateway asks whether the device is there.
	lineCheck = time.Minute
	// localRegistration is how long the gateway's own answer to a REGISTER lasts
	// while the server is away: so long at most a phone takes to register with
	// the server again.
	localRegistration = 60 * time.Second
	// maxUntold is how many calls the gateway keeps for the server.
	maxUntold = 200
)

// UntoldFile has the calls over the site's own line the server does not know of
// yet.
const UntoldFile = "line-calls.json"

type ownLine struct {
	g *Gateway
	s *lanSide

	mu    sync.Mutex
	line  *sbc.EmergencyLine
	read  func(dialled string) (string, bool)
	dev   *device // nil while its socket could not be opened
	calls []*ownCall
	test  *deviceCall
	state *sbc.LineState
	again context.CancelFunc // ends the checks of the line
	told  []toldCall
	// confirms, gone and lost override phoneWaits, phoneGone and phoneLost (tests).
	confirms, gone, lost time.Duration
}

const (
	// openAgain is the pause before the socket toward the device is tried again,
	// such as while the machine has no network yet.
	openAgain = 5 * time.Second
	// phoneGone is how long a phone sent nothing at all, no sound, no RTCP and no
	// message, until a new emergency call may take the line from its call.
	phoneGone = 10 * time.Second
	// phoneLost is when such a call ends by itself.
	phoneLost = 10 * time.Minute
)

// apply takes the line from the state or the server; nil takes it away. Calls
// that are up go on.
func (o *ownLine) apply(ctx context.Context, line *sbc.EmergencyLine) {
	if line != nil && line.Validate() != "" {
		o.g.log().Errorf("the server sent an emergency line with a bad %s; it is not used", line.Validate())
		line = nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if reflect.DeepEqual(o.line, line) && (line == nil || o.again != nil) {
		return
	}
	same := o.again != nil && line != nil && sameDevice(*o.line, *line)
	o.line, o.read = line, nil
	if line != nil {
		o.read = numbering.EmergencyReadingFrom(line.Forms, line.Codes, line.Outside)
	}
	if same {
		if o.dev != nil {
			o.dev.shows(line.CallerID)
		}
		return
	}
	o.stop()
	if line == nil {
		return
	}
	o.g.log().Infof("the site has an emergency line of its own at %s", netip.AddrPortFrom(netip.MustParseAddr(line.Address), uint16(line.Port)))
	o.open()
	var cctx context.Context
	cctx, o.again = context.WithCancel(ctx)
	go o.checks(cctx)
}

// stop ends the checks and leaves the device. o.mu is held.
func (o *ownLine) stop() {
	if o.again != nil {
		o.again()
		o.again = nil
	}
	if old := o.dev; old != nil {
		if len(o.calls) == 0 {
			old.close()
		} else {
			time.AfterFunc(4*time.Hour, old.close) // its calls go on
		}
	}
	o.dev, o.state = nil, nil
}

// open opens the socket toward the device. o.mu is held.
func (o *ownLine) open() {
	dev, err := openDevice(*o.line, o.g.Bind, o.g.log())
	if err != nil {
		if o.state == nil {
			o.g.log().Errorf("the emergency line of the site: %v; tried again every %s and at a call", err, openAgain)
		}
		o.state = &sbc.LineState{State: sbc.LineSilent, At: time.Now().Unix()}
		return
	}
	o.dev = dev
}

func sameDevice(a, b sbc.EmergencyLine) bool {
	return a.Address == b.Address && a.Port == b.Port && a.User == b.User && a.Password == b.Password
}

// checks asks every lineCheck whether the device is there. The answer is for the
// admin only: a call is tried whatever it says.
func (o *ownLine) checks(ctx context.Context) {
	for {
		o.mu.Lock()
		if ctx.Err() != nil {
			o.mu.Unlock()
			return
		}
		if o.dev == nil {
			o.open()
		}
		dev := o.dev
		o.mu.Unlock()
		if dev == nil {
			o.sendState()
			if !sleep(ctx, openAgain) {
				return
			}
			continue
		}
		st := dev.check(ctx)
		if ctx.Err() != nil {
			return
		}
		o.mu.Lock()
		old := o.state
		o.state = &st
		if st.State == sbc.LineSilent && len(o.calls) == 0 && o.test == nil && o.dev == dev && !o.g.Bind.IsValid() {
			// The machine may have another address by now
			if a, err := routeTo(ctx, dev.peer.String()); err == nil && a != dev.local.Addr() {
				dev.close()
				o.dev = nil
			}
		}
		moved := o.dev == nil
		o.mu.Unlock()
		if old == nil || old.State != st.State || old.Status != st.Status {
			o.g.log().Infof("the site's emergency line: %s", st.State)
		}
		o.sendState()
		if !moved && !sleep(ctx, lineCheck) {
			return
		}
	}
}

func (o *ownLine) close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.again != nil {
		o.again()
		o.again = nil
	}
	if o.dev != nil {
		o.dev.close()
		o.dev = nil
	}
}

func lineFrame(m sbc.LineMessage) sbc.Frame {
	b, _ := json.Marshal(m)
	return sbc.Frame{Type: sbc.FrameLine, Body: b}
}

func (o *ownLine) sendState() {
	o.mu.Lock()
	st := o.state
	o.mu.Unlock()
	if st != nil {
		o.g.send(lineFrame(sbc.LineMessage{State: st}))
	}
}

// reads is the emergency number a dialled string stands for at this site, ""
// without a line or for any other number.
func (o *ownLine) reads(dialled string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.read == nil {
		return ""
	}
	n, _ := o.read(dialled)
	return n
}

// serves reports whether a phone may use the line: any on the gateway's own
// networks. Nobody can check its password while the server is away.
func (o *ownLine) serves(flow string) bool {
	at, _, ok := sbc.ParseFlow(flow)
	if !ok {
		return false
	}
	o.mu.Lock()
	has := o.line != nil
	o.mu.Unlock()
	return has && onOwnNetwork(at.Addr().Unmap())
}

// onOwnNetwork reports whether an address is on a network of this machine that is
// a site's: a private one.
func onOwnNetwork(a netip.Addr) bool {
	a = a.WithZone("")
	if !sbc.OnSite(a) {
		return false
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(addrs, func(n net.Addr) bool {
		p, err := netip.ParsePrefix(n.String())
		return err == nil && netip.PrefixFrom(p.Addr().Unmap(), p.Bits()).Contains(a)
	})
}

// ownCall is an emergency call over the line.
type ownCall struct {
	o      *ownLine
	invite *sbc.Message // the phone's
	dev    *deviceCall
	// again places the call once more: the line may still have been busy with
	// the call that gave way to it.
	again  func() *deviceCall
	b      *bridge
	at     netip.Addr // the gateway's address toward the phone
	report toldCall
	// contact is the header line that leads the phone's next requests here.
	contact string
	in      chan *sbc.Message // the phone's messages once the call is the line's
	stop    chan struct{}     // closed when the server has the call or the phone gave up
	served  bool              // it was the server; read once stop is closed
	once    sync.Once
	yield   chan struct{} // closed when a new call takes the line
	freed   bool          // it takes no place on the line any more; o.mu guards it

	mu    sync.Mutex
	flow  string
	mine  bool      // the line has the call, not the server
	up    bool      // it was answered
	heard time.Time // the phone's last message
}

// errLineBusy is a line whose calls are all in use.
var errLineBusy = errors.New("the emergency line is in use")

// quiet is how long nothing at all came from the phone of an answered call, 0
// before the answer.
func (c *ownCall) quiet() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.up {
		return 0
	}
	last := c.heard
	if at := c.b.phone.lastHeard(); at.After(last) {
		last = at
	}
	return time.Since(last)
}

// place makes room for one more call: free, or taken from the call whose phone has
// been gone longest. gave says that a call had to go. o.mu is held.
func (o *ownLine) place() (ok, gave bool) {
	used, old, longest := 0, (*ownCall)(nil), cmp.Or(o.gone, phoneGone)
	for _, c := range o.calls {
		if c.freed {
			continue
		}
		used++
		if q := c.quiet(); q >= longest {
			old, longest = c, q
		}
	}
	if used < o.line.Calls {
		return true, false
	}
	if old == nil {
		return false, false
	}
	o.g.log().Errorf("nothing came from the phone of an emergency call for %s; a new one takes the line", longest.Round(time.Second))
	old.freed = true
	close(old.yield)
	return true, true
}

// begin tries a call that waits at the line. invite is the phone's, as it came.
func (o *ownLine) begin(flow string, invite *sbc.Message, number string) (*ownCall, error) {
	phone, tcp, _ := sbc.ParseFlow(flow)
	at := o.g.toward(phone.Addr().Unmap())
	ports, sipPort := o.s.ports()
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.line == nil {
		return nil, errors.New("the site has no emergency line")
	}
	if o.dev == nil {
		if o.open(); o.dev == nil {
			return nil, errors.New("there is no way to the device now")
		}
	}
	b, err := newBridge(ports, at, o.dev.local.Addr(), phone.Addr().Unmap(), o.dev.peer.Addr())
	if err != nil {
		return nil, err
	}
	offer, ok := b.offer(invite.Body)
	if !ok {
		b.close()
		return nil, errors.New("the phone offers no audio")
	}
	free, gave := o.place()
	if !free {
		b.close()
		return nil, errLineBusy
	}
	b.start()
	c := &ownCall{o: o, invite: invite, flow: flow, b: b, at: at, in: make(chan *sbc.Message, 32), stop: make(chan struct{}), yield: make(chan struct{}),
		contact: fmt.Sprintf("Contact: <sip:%s@%s>", number, netip.AddrPortFrom(at, uint16(sipPort))),
		report: toldCall{began: time.Now(), LineCall: sbc.LineCall{ID: randomID(), LANAddress: phone.Addr().Unmap().String(),
			User: clipText(invite.FromUser()), Number: number}}}
	if tcp {
		c.contact = strings.Replace(c.contact, ">", ";transport=tcp>", 1)
	}
	dev := o.dev
	dial := func() *deviceCall {
		return dev.dial(number, offer, func(again []byte) []byte { return b.agreed(again, offer, &b.device) })
	}
	if o.test != nil {
		o.test.hangUp()
		gave = true
	}
	if gave {
		c.again = dial
	}
	c.dev = dial()
	o.calls = append(o.calls, c)
	o.g.log().Errorf("the server is away: an emergency call from %s goes out over the site's own line", flow)
	return c, nil
}

func clipText(s string) string { return s[:min(len(s), 64)] }

// giveUp ends the try at the line: the server has the call, or its phone hung up.
func (c *ownCall) giveUp(server bool) {
	c.once.Do(func() {
		c.served = server
		close(c.stop)
	})
}

// own makes the call the line's: from now on it gets the phone's messages.
func (c *ownCall) own() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mine = true
}

// find is the call a phone's message belongs to. A phone may dial again under the
// same Call-ID before the call before is over: what names an INVITE goes by its
// number, and what comes inside a call to the newest. o.mu is held.
func (o *ownLine) find(m *sbc.Message) *ownCall {
	names := m.Request && (m.Method == "ACK" || m.Method == "CANCEL" || begins(m))
	var newest *ownCall
	for _, c := range slices.Backward(o.calls) {
		if c.invite.CallID() != m.CallID() {
			continue
		}
		if names && c.invite.CSeqNumber() == m.CSeqNumber() {
			return c
		}
		if newest == nil {
			newest = c
		}
	}
	if begins(m) {
		return nil // a call of its own
	}
	return newest
}

// takes hands a phone's message to the line's call it belongs to. The phone may
// have connected again over TCP, so its address counts and not its port.
func (o *ownLine) takes(flow string, msg *sbc.Message) bool {
	o.mu.Lock()
	c := o.find(msg)
	o.mu.Unlock()
	if c == nil {
		return false
	}
	c.mu.Lock()
	was, _, _ := sbc.ParseFlow(c.flow)
	now, _, _ := sbc.ParseFlow(flow)
	ours := c.mine && was.Addr() == now.Addr()
	if ours {
		c.flow, c.heard = flow, time.Now()
	}
	c.mu.Unlock()
	if ours {
		select {
		case c.in <- msg:
		default:
		}
	}
	return ours
}

func (c *ownCall) toPhone(raw []byte) {
	c.mu.Lock()
	flow := c.flow
	c.mu.Unlock()
	c.o.s.sendPhone(flow, raw, true)
}

// free gives the call's place on the line to the next one.
func (c *ownCall) free() {
	c.o.mu.Lock()
	defer c.o.mu.Unlock()
	c.freed = true
}

// run follows the call to its end. took is asked once the line says more than
// that it tries: whether the call is the line's now, or the server answered it
// first. gave is told when the line did not take it.
func (c *ownCall) run(took func() bool, gave func()) {
	o := c.o
	outcome, status := sbc.LineCancelled, 0
	defer func() {
		c.dev.hangUp()
		c.b.close()
		for range c.dev.out { // until the device was told
		}
		o.mu.Lock()
		o.calls = slices.DeleteFunc(o.calls, func(x *ownCall) bool { return x == c })
		o.mu.Unlock()
		if c.served {
			return // the server has the call, and writes it down itself
		}
		c.report.Outcome, c.report.Status = outcome, status
		o.tell(c.report)
	}()
	var (
		mine   bool
		last   []byte // the last response to the INVITE
		sdp    []byte // what the phone was told
		resend <-chan time.Time
		pause  time.Duration
		until  time.Time
	)
	lost := cmp.Or(o.lost, phoneLost)
	looks := time.NewTicker(lost / 60)
	defer looks.Stop()
	respond := func(status int, reason string, msg *sbc.Message) {
		if msg.HasSDP() {
			sdp = c.b.answer(msg.Body, &c.b.device, &c.b.phone)
		}
		last = sbc.ResponseWith(c.invite, status, reason, []string{c.contact, "Allow: INVITE, ACK, CANCEL, BYE, OPTIONS, UPDATE"}, sdp)
		c.toPhone(last)
	}
	end := func() { // at both sides, the device first: the phone may be gone
		c.report.ended = time.Now()
		c.free()
		c.dev.hangUp()
		c.bye()
	}
	defer func() { c.report.ended = cmp.Or(c.report.ended, time.Now()) }()
	for {
		select {
		case <-c.stop:
			return
		case <-c.yield:
			end()
			return
		case <-looks.C:
			if c.quiet() >= lost {
				o.g.log().Errorf("nothing came from the phone of an emergency call for %s; the call ends", lost)
				end()
				return
			}
		case <-resend:
			if time.Now().After(until) {
				if at := c.b.phone.lastHeard(); !at.IsZero() && time.Since(at) < 5*time.Second {
					resend = nil // its ACK got lost, the call did not
					continue
				}
				// The phone never confirmed the answer and says nothing
				end()
				return
			}
			c.toPhone(last)
			pause = min(2*pause, sipT2)
			resend = time.After(pause)
		case ev := <-c.dev.out:
			if (ev.kind == deviceRings || ev.kind == deviceAnswered) && !mine {
				if mine = took(); !mine {
					<-c.stop
					return
				}
			}
			switch ev.kind {
			case deviceRings:
				respond(ev.msg.Status, ev.msg.Reason, ev.msg)
			case deviceAnswered:
				outcome, c.report.answered = sbc.LineAnswered, time.Now()
				c.mu.Lock()
				c.up, c.heard = true, time.Now()
				c.mu.Unlock()
				respond(200, "OK", ev.msg)
				pause, until = sipT1, time.Now().Add(cmp.Or(o.confirms, phoneWaits))
				resend = time.After(pause)
			case deviceEnded:
				end()
				return
			default:
				if c.again != nil && !mine {
					select {
					case <-c.stop:
						return
					case <-time.After(afterTest):
					}
					c.dev, c.again = c.again(), nil
					continue
				}
				outcome = sbc.LineFailed
				if ev.msg != nil {
					status = ev.msg.Status
				}
				o.g.log().Errorf("the site's own emergency line did not take a call (status %d)", status)
				c.free() // before the phone hears of it and dials again
				if mine {
					c.toPhone(sbc.Response(c.invite, 503, "Service Unavailable"))
				} else {
					gave()
				}
				return
			}
		case m := <-c.in:
			switch {
			case !m.Request:
			case m.Method == "ACK":
				resend = nil
			case m.Method == "CANCEL":
				c.toPhone(sbc.Response(m, 200, "OK"))
				if outcome != sbc.LineAnswered {
					c.toPhone(sbc.Response(c.invite, 487, "Request Terminated"))
					return
				}
			case m.Method == "BYE":
				c.toPhone(sbc.Response(m, 200, "OK"))
				return
			case m.Method == "INVITE" && m.CSeqNumber() == c.invite.CSeqNumber():
				c.toPhone(last)
			case m.Method == "INVITE" || m.Method == "UPDATE":
				if m.HasSDP() {
					sdp = c.b.agreed(m.Body, sdp, &c.b.phone)
				}
				c.toPhone(sbc.ResponseWith(m, 200, "OK", []string{c.contact}, sdp))
			case m.Method == "INFO" || m.Method == "OPTIONS":
				c.toPhone(sbc.Response(m, 200, "OK"))
			default:
				c.toPhone(sbc.Response(m, 405, "Method Not Allowed"))
			}
		}
	}
}

// bye ends the call at the phone.
func (c *ownCall) bye() {
	uri := sbc.URI(c.invite.Header("Contact"))
	if uri == "" {
		return
	}
	from := ""
	if ok, err := sbc.ParseMessage(sbc.Response(c.invite, 200, "OK")); err == nil {
		from = ok.Header("To")
	}
	c.mu.Lock()
	_, tcp, _ := sbc.ParseFlow(c.flow)
	c.mu.Unlock()
	transport := "UDP"
	if tcp {
		transport = "TCP"
	}
	_, sipPort := c.o.s.ports()
	raw := fmt.Appendf(nil, "BYE %s SIP/2.0\r\nVia: SIP/2.0/%s %s;branch=%s;rport\r\nMax-Forwards: 70\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: 1 BYE\r\nUser-Agent: neopbx-sbc\r\nContent-Length: 0\r\n\r\n",
		uri, transport, netip.AddrPortFrom(c.at, uint16(sipPort)), newBranch(), from, c.invite.Header("From"), c.invite.CallID())
	over := time.After(hangUpFor)
	for pause := sipT1; ; pause = min(2*pause, sipT2) {
		c.toPhone(raw)
		again := time.After(pause)
		for waits := true; waits; {
			select {
			case m := <-c.in:
				switch {
				case !m.Request && m.CSeqMethod() == "BYE":
					return
				case m.Request && m.Method == "BYE":
					c.toPhone(sbc.Response(m, 200, "OK"))
					return
				}
			case <-again:
				waits = false
			case <-over:
				return
			}
		}
	}
}

// toldCall is a call the server is to hear of. The times count by the machine's own
// steady clock: the one of the day jumps on a gateway that started without the
// internet, once it hears the time. Read back from the file they are zero, and what
// the clock of the day said then counts.
type toldCall struct {
	sbc.LineCall
	began, answered, ended time.Time
}

// told is the call with its times as the gateway's clock of the day has them now.
func (t toldCall) now() sbc.LineCall {
	c, now := t.LineCall, time.Now()
	c.Now = now.Unix()
	for _, x := range []struct {
		at time.Time
		to *int64
	}{{t.began, &c.At}, {t.answered, &c.AnsweredAt}, {t.ended, &c.EndedAt}} {
		if !x.at.IsZero() {
			*x.to = now.Add(-time.Since(x.at)).Unix()
		}
	}
	return c
}

func (o *ownLine) sendCall(t toldCall) {
	c := t.now()
	o.g.send(lineFrame(sbc.LineMessage{Call: &c}))
}

// tell keeps a call for the server and tells it when it is there.
func (o *ownLine) tell(c toldCall) {
	o.mu.Lock()
	if o.told = append(o.told, c); len(o.told) > maxUntold {
		o.told = o.told[len(o.told)-maxUntold:]
	}
	o.save()
	o.mu.Unlock()
	o.sendCall(c)
}

// tellAll is for a new tunnel: what the server has not written down yet, and how
// the line is.
func (o *ownLine) tellAll() {
	o.mu.Lock()
	calls := slices.Clone(o.told)
	o.mu.Unlock()
	o.sendState()
	for _, c := range calls {
		o.sendCall(c)
	}
}

// untold is the file of the calls, with the site they are of.
type untold struct {
	SiteID string         `json:"site_id"`
	Calls  []sbc.LineCall `json:"calls"`
}

func (o *ownLine) siteID() string {
	o.g.mu.Lock()
	defer o.g.mu.Unlock()
	return o.g.state.SiteID
}

// load reads the calls a gateway that ran before has not told, and save writes
// them; o.mu is held in save. A gateway paired with another site by now tells that
// one nothing of them.
func (o *ownLine) load() {
	b, err := os.ReadFile(filepath.Join(o.g.Dir, UntoldFile))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			o.g.log().Errorf("read the calls over the emergency line: %v", err)
		}
		return
	}
	var u untold
	if err := json.Unmarshal(b, &u); err != nil {
		o.g.log().Errorf("read the calls over the emergency line: %v", err)
	}
	if u.SiteID != o.siteID() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, c := range u.Calls {
		o.told = append(o.told, toldCall{LineCall: c})
	}
}

func (o *ownLine) save() {
	if o.g.Dir == "" {
		return
	}
	u := untold{SiteID: o.siteID(), Calls: []sbc.LineCall{}}
	for _, t := range o.told {
		u.Calls = append(u.Calls, t.now())
	}
	b, _ := json.Marshal(u)
	if err := writePrivate(filepath.Join(o.g.Dir, UntoldFile), b); err != nil {
		o.g.log().Errorf("keep the calls over the emergency line: %v", err)
	}
}

// hear takes a line frame of the server.
func (o *ownLine) hear(body []byte) {
	var m sbc.LineMessage
	if json.Unmarshal(body, &m) != nil {
		return
	}
	if m.Noted != "" {
		o.mu.Lock()
		o.told = slices.DeleteFunc(o.told, func(c toldCall) bool { return c.ID == m.Noted })
		o.save()
		o.mu.Unlock()
	}
	if m.Test != nil {
		go o.tries(*m.Test)
	}
}

const (
	// testRings is how long a test call rings, testTone how long whoever takes
	// it hears the tone.
	testRings = 45 * time.Second
	testTone  = 5 * time.Second
	// afterTest is how long the device gets to be free again when an emergency
	// call ended a test call.
	afterTest = 500 * time.Millisecond
)

// tries places a test call to an ordinary number, plays a tone to whoever takes
// it, and tells the server how it went. An emergency call ends it.
func (o *ownLine) tries(t sbc.LineTest) {
	done := func(outcome, reason string, status int) {
		t.Outcome, t.Reason, t.Status = outcome, reason, status
		o.g.send(lineFrame(sbc.LineMessage{Test: &t}))
	}
	if numbering.EmergencyAnywhere(t.Number) || o.reads(t.Number) != "" {
		done(sbc.LineFailed, "emergency_number", 0)
		return
	}
	ports, _ := o.s.ports()
	o.mu.Lock()
	switch {
	case o.dev == nil:
		o.mu.Unlock()
		done(sbc.LineFailed, "no_line", 0)
		return
	case o.test != nil || slices.ContainsFunc(o.calls, func(c *ownCall) bool { return !c.freed }):
		o.mu.Unlock()
		done(sbc.LineFailed, "busy", 0)
		return
	}
	local := o.dev.local.Addr()
	b, err := newBridge(ports, local, local, netip.Addr{}, o.dev.peer.Addr())
	if err != nil {
		o.mu.Unlock()
		done(sbc.LineFailed, "no_line", 0)
		return
	}
	ip := "IP4"
	if local.Is6() {
		ip = "IP6"
	}
	offer := fmt.Appendf(nil, "v=0\r\no=- 1 1 IN %[1]s %[2]s\r\ns=-\r\nc=IN %[1]s %[2]s\r\nt=0 0\r\nm=audio %[3]d RTP/AVP 8 0\r\na=rtpmap:8 PCMA/8000\r\na=rtpmap:0 PCMU/8000\r\na=sendrecv\r\n",
		ip, local, b.device.port())
	call := o.dev.dial(t.Number, offer, func(again []byte) []byte { return b.agreed(again, offer, &b.device) })
	o.test = call
	o.mu.Unlock()
	over := time.AfterFunc(testRings, call.hangUp)
	outcome, status := sbc.LineFailed, 0
	stop := make(chan struct{})
	for ev := range call.out {
		switch {
		case ev.kind == deviceAnswered:
			outcome = sbc.LineAnswered
			_ = b.answer(ev.msg.Body, &b.device, &b.phone)
			go b.tone(payloadOf(ev.msg.Body), stop)
			over.Reset(testTone)
		case ev.kind == deviceFailed && ev.msg != nil:
			status = ev.msg.Status
		}
	}
	over.Stop()
	close(stop)
	b.close()
	o.mu.Lock()
	o.test = nil
	o.mu.Unlock()
	done(outcome, "", status)
}

// payloadOf is the codec of an answer, A-law unless it takes only µ-law.
func payloadOf(sdp []byte) byte {
	for _, l := range strings.Split(strings.ReplaceAll(string(sdp), "\r\n", "\n"), "\n") {
		if f := strings.Fields(l); strings.HasPrefix(l, "m=audio") && len(f) > 3 && f[3] == "0" {
			return 0
		}
	}
	return 8
}

// registers answers a phone's REGISTER while the server is away, for a minute at
// most, so that the phone goes on dialling. It is no registration anywhere: the
// phone's next REGISTER after that goes to the server.
func (o *ownLine) registers(flow string, msg *sbc.Message, answer func([]byte)) bool {
	if !msg.Request || msg.Method != "REGISTER" || !o.serves(flow) || !o.g.serverAway() {
		return false
	}
	expires := int(localRegistration / time.Second)
	if n, err := strconv.Atoi(msg.Header("Expires")); err == nil && n >= 0 {
		expires = min(expires, n)
	}
	var lines []string
	for _, v := range msg.Headers("Contact") {
		uri := sbc.URI(v)
		if uri == "" {
			continue
		}
		e := expires
		if _, p, ok := strings.Cut(strings.ToLower(v[strings.LastIndexByte(v, '>')+1:]), "expires="); ok {
			p, _, _ = strings.Cut(p, ";")
			if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && n >= 0 {
				e = min(int(localRegistration/time.Second), n)
			}
		}
		if e > 0 {
			lines = append(lines, fmt.Sprintf("Contact: <%s>;expires=%d", uri, e))
		}
	}
	answer(sbc.ResponseWith(msg, 200, "OK", lines, nil))
	return true
}
