package gateway

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// lineDevice stands for the device of a site's own line. It takes one call at a
// time and is busy for a moment after a hang-up, as an adapter on a mobile network is.
type lineDevice struct {
	conn *net.UDPConn
	mu   sync.Mutex
	got  []string
	busy bool
	mute bool          // it answers nothing
	wait time.Duration // from 100 Trying to the answer
	ring int           // what it says meanwhile: 180, 183, or 183 with sound as -183
}

func newLineDevice(t *testing.T) *lineDevice {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	d := &lineDevice{conn: conn}
	go func() {
		buf := make([]byte, 65536)
		for {
			n, from, err := conn.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			m, err := sbc.ParseMessage(buf[:n])
			if err != nil || !m.Request || m.Method == "ACK" || m.Method == "OPTIONS" {
				continue
			}
			status, sdp := 200, []byte(nil)
			d.mu.Lock()
			mute, wait, ring := d.mute, d.wait, d.ring
			switch m.Method {
			case "INVITE":
				if status, sdp = 486, nil; !d.busy {
					status, sdp, d.busy = 200, []byte("v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 9 RTP/AVP 8\r\n"), true
				}
				d.got = append(d.got, fmt.Sprintf("%s %d", sbc.URIUser(m.RequestURI), status))
			case "BYE":
				d.got = append(d.got, "BYE")
				time.AfterFunc(200*time.Millisecond, func() { d.mu.Lock(); d.busy = false; d.mu.Unlock() })
			case "CANCEL":
				d.got = append(d.got, "CANCEL")
			}
			d.mu.Unlock()
			if mute {
				continue
			}
			say := func() {
				conn.WriteToUDPAddrPort(sbc.ResponseWith(m, status, "Answer", []string{fmt.Sprintf("Contact: <sip:l@%s>", conn.LocalAddr())}, sdp), from)
			}
			if m.Method == "INVITE" && wait > 0 {
				conn.WriteToUDPAddrPort(sbc.Response(m, 100, "Trying"), from)
				switch {
				case ring > 0:
					conn.WriteToUDPAddrPort(sbc.Response(m, ring, "Progress"), from)
				case ring < 0:
					conn.WriteToUDPAddrPort(sbc.ResponseWith(m, -ring, "Progress", nil, sdp), from)
				}
				time.AfterFunc(wait, say)
				continue
			}
			say()
		}
	}()
	return d
}

func (d *lineDevice) set(f func()) { d.mu.Lock(); defer d.mu.Unlock(); f() }

func (d *lineDevice) heard() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return strings.Join(d.got, ", ")
}

// line is a gateway's own line at the device.
func (d *lineDevice) line(t *testing.T) *ownLine {
	t.Helper()
	local := netip.MustParseAddr("127.0.0.1")
	g := &Gateway{Dir: t.TempDir(), LAN: local, Bind: local}
	g.lan = newLANSide(g)
	g.lan.settings = sbc.Settings{SIPPort: 5060, MediaPorts: "20000-20999"}
	g.lan.own.apply(t.Context(), &sbc.EmergencyLine{Address: "127.0.0.1", Port: d.conn.LocalAddr().(*net.UDPAddr).Port, Calls: 1,
		Forms: map[string]string{"112": "112"}})
	t.Cleanup(g.lan.own.close)
	return &g.lan.own
}

func (o *ownLine) calls112(t *testing.T, rtp int) *ownCall {
	t.Helper()
	c, err := o.begin("127.0.0.1:9", o.invites(t, 1, rtp), "112", false)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(6 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

// An emergency call ends a test call that has the line, and gets through although
// the line is still busy with it for a moment.
func TestAnEmergencyCallEndsATestCall(t *testing.T) {
	d := newLineDevice(t)
	o := d.line(t)
	go o.tries(sbc.LineTest{ID: "t", Number: "030555"})
	eventually(t, "no test call", func() bool { return d.heard() == "030555 200" })
	c := o.calls112(t, 9)
	took := make(chan struct{})
	go c.run(func() bool { close(took); return true }, func(bool) { t.Error("the line did not take the call") })
	select {
	case <-took:
	case <-time.After(6 * time.Second):
		t.Error("the call did not get through")
	}
	c.giveUp(false)
	if got := d.heard(); !strings.HasPrefix(got, "030555 200, ") || !strings.Contains(got, "BYE") || !strings.Contains(got, "112 200") {
		t.Errorf("the device got %s", got)
	}
}

// An answered call whose phone never confirms goes on while the phone talks, and
// ends when it says nothing either.
func TestAnAnsweredCallWithoutAnACKLastsWhileThePhoneTalks(t *testing.T) {
	for _, talks := range []bool{true, false} {
		t.Run(fmt.Sprint(talks), func(t *testing.T) {
			t.Parallel()
			d := newLineDevice(t)
			o := d.line(t)
			o.confirms = time.Second
			rtp, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer rtp.Close()
			c := o.calls112(t, rtp.LocalAddr().(*net.UDPAddr).Port)
			over := make(chan struct{})
			go func() { c.run(func() bool { return true }, func(bool) {}); close(over) }()
			if talks {
				go func() {
					for {
						if _, err := rtp.WriteToUDP([]byte("sound"), c.b.phone.rtp.LocalAddr().(*net.UDPAddr)); err != nil {
							return
						}
						time.Sleep(20 * time.Millisecond)
					}
				}()
				time.Sleep(4 * time.Second)
				if got := d.heard(); got != "112 200" {
					t.Errorf("the device got %s", got)
				}
				c.giveUp(false)
				<-over
				return
			}
			eventually(t, "a phone that is gone keeps the line", func() bool { return strings.HasSuffix(d.heard(), "BYE") })
		})
	}
}

// Only phones on the gateway's own private networks may use the line.
func TestTheLineIsForTheSitesNetworksOnly(t *testing.T) {
	for a, want := range map[string]bool{"127.0.0.3": true, "198.51.100.7": false, "fd00:dead:beef::7": false, "2001:db8::7": false} {
		if got := onOwnNetwork(netip.MustParseAddr(a)); got != want {
			t.Errorf("%s: %v", a, got)
		}
	}
}

func (o *ownLine) invites(t *testing.T, seq, rtp int) *sbc.Message {
	t.Helper()
	body := fmt.Sprintf("v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio %d RTP/AVP 8\r\n", rtp)
	return o.message(t, "INVITE", seq, "", body)
}

func (o *ownLine) message(t *testing.T, method string, seq int, toTag, body string) *sbc.Message {
	t.Helper()
	m, err := sbc.ParseMessage(fmt.Appendf(nil, "%s sip:112@127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1:9;branch=z9hG4bK%d\r\nFrom: <sip:dev-1@h>;tag=a\r\nTo: <sip:112@h>%s\r\nCall-ID: c1\r\nCSeq: %d %s\r\nContact: <sip:dev-1@127.0.0.1:9>\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s",
		method, seq, toTag, seq, method, len(body), body))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A new emergency call takes the line from an answered one whose phone sends nothing
// any more, and from no other. Without a new one such a call ends by itself in the end.
func TestACallWhosePhoneIsGoneGivesTheLineUp(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	o := d.line(t)
	o.gone, o.lost = 300*time.Millisecond, 3*time.Second
	rtp, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer rtp.Close()
	run := func(c *ownCall) (over chan struct{}) {
		over = make(chan struct{})
		go func() {
			c.run(func() bool { c.own(); return true }, func(bool) { t.Error("the line did not take a call") })
			close(over)
		}()
		eventually(t, "the call is not answered", func() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.up })
		return over
	}
	first := o.calls112(t, rtp.LocalAddr().(*net.UDPAddr).Port)
	run(first)
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		_, _ = rtp.WriteToUDP([]byte("sound"), first.b.phone.rtp.LocalAddr().(*net.UDPAddr))
	}
	if _, err := o.begin("127.0.0.1:9", o.invites(t, 2, 9), "112", false); err != errLineBusy {
		t.Fatalf("a call whose phone talks loses the line: %v", err)
	}
	time.Sleep(400 * time.Millisecond) // the phone's battery is empty
	second, err := o.begin("127.0.0.1:9", o.invites(t, 3, 9), "112", false)
	if err != nil {
		t.Fatal(err)
	}
	over := run(second)
	if got := d.heard(); !strings.HasPrefix(got, "112 200, ") || !strings.Contains(got, "BYE") || !strings.HasSuffix(got, "112 200") {
		t.Errorf("the device got %s", got)
	}
	began := time.Now()
	select {
	case <-over:
	case <-time.After(25 * time.Second):
		t.Fatal("a call without a phone keeps the line for good")
	}
	if took := time.Since(began); took < 2*time.Second {
		t.Errorf("it ended after %s of silence", took)
	}
}

// The phone's messages are the line's only once the line has the call: when the
// server answered first, its ACK goes there.
func TestAMessageGoesToWhoeverHasTheCall(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	o := d.line(t)
	for _, serverFirst := range []bool{true, false} {
		c := o.calls112(t, 9)
		ack := o.message(t, "ACK", 1, ";tag=x", "")
		asked, before, after := make(chan struct{}), false, false
		go c.run(func() bool {
			before = o.takes("127.0.0.1:9", ack)
			if !serverFirst {
				c.own()
			}
			after = o.takes("127.0.0.1:9", ack)
			close(asked)
			if serverFirst {
				c.giveUp(true)
			}
			return !serverFirst
		}, func(bool) {})
		<-asked
		if before || after == serverFirst {
			t.Errorf("the server first: %v: the line takes the ACK before %v, after %v", serverFirst, before, after)
		}
		c.giveUp(false)
		eventually(t, "the call is not over", func() bool { o.mu.Lock(); defer o.mu.Unlock(); return len(o.calls) == 0 })
		time.Sleep(300 * time.Millisecond) // the device is free again
	}
	if len(o.told) != 1 {
		t.Errorf("the server is told of %d calls, want the line's own alone", len(o.told))
	}
}

// A phone that dials again under the same Call-ID has two calls for a moment, and the
// end of the first takes nothing from the second.
func TestTwoCallsWithOneCallID(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	o := d.line(t)
	o.line.Calls = 2
	first := o.calls112(t, 9)
	second, err := o.begin("127.0.0.1:9", o.invites(t, 2, 9), "112", false)
	if err != nil {
		t.Fatal(err)
	}
	find := func(method string, seq int, tag string) *ownCall {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.find(o.message(t, method, seq, tag, ""))
	}
	if find("CANCEL", 1, "") != first || find("CANCEL", 2, "") != second || find("BYE", 3, ";tag=x") != second || find("INVITE", 9, "") != nil {
		t.Error("a message goes to the wrong call")
	}
	first.giveUp(false)
	first.run(func() bool { return false }, func(bool) {})
	if find("CANCEL", 2, "") != second || find("BYE", 3, ";tag=x") != second {
		t.Error("the second call is lost")
	}
	second.giveUp(false)
	second.run(func() bool { return false }, func(bool) {})
}

// The socket toward the device cannot be opened as the gateway starts, such as before
// the machine has its network. It is opened later, and at the latest for a call.
func TestTheWayToTheDeviceIsTriedAgain(t *testing.T) {
	for _, how := range []string{"by itself", "at a call"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			d := newLineDevice(t)
			o := d.line(t)
			line := *o.line
			o.apply(t.Context(), nil)
			o.mu.Lock()
			o.g.Bind = netip.MustParseAddr("198.51.100.7") // not this machine's
			o.mu.Unlock()
			o.apply(t.Context(), &line)
			opened := func() bool { o.mu.Lock(); defer o.mu.Unlock(); return o.dev != nil }
			if opened() || o.reads("112") != "112" || !o.serves("127.0.0.1:9") {
				t.Fatal("the line is not there while it cannot be opened")
			}
			o.mu.Lock()
			o.g.Bind = netip.MustParseAddr("127.0.0.1")
			o.mu.Unlock()
			if how == "at a call" {
				c := o.calls112(t, 9)
				c.giveUp(false)
				c.run(func() bool { return false }, func(bool) {})
				return
			}
			time.Sleep(openAgain)
			eventually(t, "it is not opened again", opened)
		})
	}
}

// The check of the line is for the admin: a call goes out also when the last one got
// no answer.
func TestASilentCheckKeepsNoCallBack(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	o := d.line(t) // the device answers no OPTIONS
	eventually(t, "the check is not over", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.state != nil && o.state.State == sbc.LineSilent
	})
	c := o.calls112(t, 9)
	took := make(chan struct{})
	go c.run(func() bool { c.own(); close(took); return true }, func(bool) { t.Error("the line did not take the call") })
	select {
	case <-took:
	case <-time.After(3 * time.Second):
		t.Error("the call did not go out")
	}
	c.giveUp(false)
}

// The gateway makes no test call to an emergency number, whatever the server asks.
func TestTheGatewayTestsNoEmergencyNumber(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	o := d.line(t)
	for _, n := range []string{"112", "0112", "911"} {
		o.tries(sbc.LineTest{ID: "t", Number: n})
	}
	if got := d.heard(); got != "" {
		t.Errorf("the device got %s", got)
	}
}

// The server says how the site dials its emergency numbers. A number that is none in
// any country does not go over the line, whatever the server calls it.
func TestOnlyEmergencyNumbersGoOverTheLine(t *testing.T) {
	d := newLineDevice(t)
	o := d.line(t)
	line := *o.line
	line.Forms = map[string]string{"112": "112", "0112": "112", "911": "911", "110": "03023125010", "115": "+4930231250"}
	o.apply(t.Context(), &line)
	for dialled, want := range map[string]string{"112": "112", "0112": "112", "911": "911", "110": "", "115": "", "03023125010": ""} {
		if got := o.reads(dialled); got != want {
			t.Errorf("%s goes out as %q, want %q", dialled, got, want)
		}
	}
}

// A phone from outside the gateway's networks gets neither the line nor an answer to
// its REGISTER, though it dials an emergency number while the server is away.
func TestAPhoneFromOutsideGetsNothingOfTheLine(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	o := d.line(t)
	o.s.media = &sbc.Media{Phones: true, Bind: o.g.Bind, Advertise: o.g.LAN, PortLo: 44000, PortHi: 44099}
	for flow, want := range map[string]string{"198.51.100.7:5060": "503 503", "127.0.0.1:9": "200 100"} {
		var heard []string
		hear := func(b []byte) { heard = append(heard, strings.Fields(string(b))[1]) }
		o.s.fromPhone(flow, o.message(t, "REGISTER", 7, "", ""), hear)
		o.s.fromPhone(flow, o.invites(t, 1, 9), hear)
		if got := strings.Join(heard, " "); got != want {
			t.Errorf("a phone at %s hears %s, want %s", flow, got, want)
		}
	}
	eventually(t, "the call from inside does not go out", func() bool { return d.heard() == "112 200" })
	o.s.fromPhone("127.0.0.1:9", o.message(t, "CANCEL", 1, "", ""), func([]byte) {})
}

// A gateway without a clock of its own starts in another year and hears the time
// later. What it tells about a call is how long ago it was.
func TestACallsTimesFollowTheClock(t *testing.T) {
	t.Parallel()
	began := time.Now().Add(-time.Minute)
	c := toldCall{LineCall: sbc.LineCall{At: 5}, began: began, ended: began.Add(20 * time.Second)}.now()
	if c.Now-c.At != 60 || c.EndedAt-c.At != 20 || c.AnsweredAt != 0 {
		t.Errorf("the call is told as %+v", c)
	}
	// Read back from the file only the clock of the day is left
	if c := (toldCall{LineCall: sbc.LineCall{At: 5, EndedAt: 9}}).now(); c.At != 5 || c.EndedAt != 9 || c.Now == 0 {
		t.Errorf("a call of an earlier run is told as %+v", c)
	}
}

// opens opens the gateway's LAN side at a free port, so phones reach it as they do.
func (o *ownLine) opens(t *testing.T) netip.AddrPort {
	t.Helper()
	port := 0
	for port == 0 { // free for UDP and TCP
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		at := ln.Addr().(*net.TCPAddr)
		if c, err := net.ListenUDP("udp", &net.UDPAddr{IP: at.IP, Port: at.Port}); err == nil {
			port = at.Port
			c.Close()
		}
		ln.Close()
	}
	o.g.NoPnP = true
	if err := o.s.apply(t.Context(), sbc.Settings{SIPPort: port, MediaPorts: "45000-45999"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(o.s.close)
	return netip.AddrPortFrom(o.g.LAN, uint16(port))
}

// aPhone is a phone on UDP that sends no sound. It confirms answers, and says what it
// heard to its calls.
type aPhone struct {
	conn  *net.UDPConn
	mu    sync.Mutex
	heard map[string][]string
	there bool // it answers requests
	asked map[string]int
}

// times is how often the phone got a request.
func (p *aPhone) times(method string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked[method]
}

func newAPhone(t *testing.T, at netip.AddrPort) *aPhone {
	t.Helper()
	conn, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(at))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	p := &aPhone{conn: conn, heard: map[string][]string{}, asked: map[string]int{}, there: true}
	go func() {
		buf := make([]byte, 65536)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			m, err := sbc.ParseMessage(buf[:n])
			if err != nil {
				continue
			}
			p.mu.Lock()
			what := fmt.Sprint(m.Status)
			if m.Request {
				what = m.Method
				p.asked[what]++
			}
			if list := p.heard[m.CallID()]; len(list) == 0 || list[len(list)-1] != what {
				p.heard[m.CallID()] = append(list, what)
			}
			there := p.there
			p.mu.Unlock()
			switch {
			case m.Request && there:
				conn.Write(sbc.Response(m, 501, "Not Implemented"))
			case m.Status == 200 && m.CSeqMethod() == "INVITE":
				p.sends("ACK", m.CallID(), 1, m.Header("To"))
			}
		}
	}()
	return p
}

func (p *aPhone) sends(method, callID string, seq int, to string) {
	body := ""
	if method == "INVITE" {
		body = "v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 9 RTP/AVP 8\r\n"
	}
	fmt.Fprintf(p.conn, "%[1]s sip:112@%[2]s SIP/2.0\r\nVia: SIP/2.0/UDP %[3]s;branch=z9hG4bK%[4]s%[5]d\r\nFrom: <sip:dev-1@h>;tag=a\r\nTo: %[6]s\r\nCall-ID: %[4]s\r\nCSeq: %[5]d %[1]s\r\nContact: <sip:dev-1@%[3]s>\r\nContent-Type: application/sdp\r\nContent-Length: %[7]d\r\n\r\n%[8]s",
		method, p.conn.RemoteAddr(), p.conn.LocalAddr(), callID, seq, to, len(body), body)
}

func (p *aPhone) said(callID string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.heard[callID], " ")
}

const to112 = "<sip:112@h>"

// A phone on hold sends nothing at all, as one does that leaves out silence. It is
// asked before its call ends after long silence, and any answer keeps the call.
func TestAPhoneThatAnswersKeepsItsCallThroughSilence(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	o := d.line(t)
	o.lost = 300 * time.Millisecond
	held := newAPhone(t, o.opens(t))
	held.sends("INVITE", "held", 1, to112)
	eventually(t, "the phone is not asked again and again", func() bool { return held.times("OPTIONS") >= 3 })
	if got := d.heard(); got != "112 200" || held.said("held") != "100 200 OPTIONS" {
		t.Fatalf("a call on hold: the device got %s, its phone %s", got, held.said("held"))
	}
}

// The same when a new call wants the line. Only a phone that does not answer is gone.
func TestAPhoneThatAnswersKeepsItsCall(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	o := d.line(t)
	o.gone = 200 * time.Millisecond
	at := o.opens(t)
	held, second := newAPhone(t, at), newAPhone(t, at)
	silent := func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return len(o.calls) == 1 && o.calls[0].quiet() >= o.gone
	}
	held.sends("INVITE", "held", 1, to112)
	eventually(t, "the call is not answered", func() bool { return held.said("held") == "100 200" })
	// Heard a moment ago, the phone would not be asked
	eventually(t, "the phone on hold is not silent", silent)
	second.sends("INVITE", "second", 1, to112)
	eventually(t, "the second call hears nothing", func() bool { return second.said("second") == "100 503" })
	if got := d.heard(); got != "112 200" || held.said("held") != "100 200 OPTIONS" {
		t.Fatalf("a call on hold: the device got %s, its phone %s", got, held.said("held"))
	}
	held.mu.Lock()
	held.there = false // the battery is empty
	held.mu.Unlock()
	eventually(t, "the phone that is gone is not silent", silent)
	second.sends("INVITE", "third", 1, to112)
	eventually(t, "a phone that is gone keeps the line", func() bool { return second.said("third") == "100 200" })
}

// Once somebody hung up the line is free, although its device has not confirmed that:
// whoever dials again at once is not told that the line is in use.
func TestTheLineIsFreeAfterAHangUp(t *testing.T) {
	for _, how := range []string{"BYE", "CANCEL"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			d := newLineDevice(t)
			if how == "CANCEL" {
				d.set(func() { d.wait = time.Hour })
			}
			o := d.line(t)
			p := newAPhone(t, o.opens(t))
			p.sends("INVITE", "first", 1, to112)
			want, seq, to := "100 200", 2, to112+";tag=x"
			if how == "CANCEL" {
				want, seq, to = "100", 1, to112
			}
			eventually(t, "the first call", func() bool { return p.said("first") == want && strings.HasPrefix(d.heard(), "112") })
			d.set(func() { d.mute = true })
			p.sends(how, "first", seq, to)
			time.Sleep(200 * time.Millisecond)
			p.sends("INVITE", "again", 1, to112)
			time.Sleep(time.Second)
			if got := p.said("again"); got != "100" {
				t.Errorf("the next call hears %s", got)
			}
			if got := d.heard(); strings.Count(got, "112") < 2 {
				t.Errorf("the device got %s", got)
			}
		})
	}
}

// A call nobody answers ends, although the phone goes on waiting: the line has only one
// call, and somebody else may need it (#3476). One that was answered in time goes on.
func TestACallNobodyAnswersGivesTheLineUp(t *testing.T) {
	d := newLineDevice(t)
	d.set(func() { d.wait, d.ring = time.Hour, 180 })
	o := d.line(t)
	o.rings = 500 * time.Millisecond
	p := newAPhone(t, o.opens(t))
	p.sends("INVITE", "first", 1, to112)
	eventually(t, "the call rings on without end", func() bool { return p.said("first") == "100 180 480" })
	eventually(t, "the device was not told", func() bool { return strings.Contains(d.heard(), "CANCEL") })
	d.set(func() { d.wait, d.busy = 100*time.Millisecond, false })
	p.sends("INVITE", "again", 1, to112)
	eventually(t, "the next call does not get the line", func() bool { return p.said("again") == "100 180 200" })
	time.Sleep(time.Second)
	if got := p.said("again"); got != "100 180 200" {
		t.Errorf("an answered call hears %s", got)
	}
}

// A line that sends sound before the answer keeps the call: that may be the
// announcement of the emergency centre's queue, and who calls again is its last.
// Without sound a 183 is ringing like any other.
func TestACallWithSoundBeforeTheAnswerGoesOn(t *testing.T) {
	for ring, want := range map[int]string{-183: "100 183 200", 183: "100 183 480"} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			d := newLineDevice(t)
			d.set(func() { d.wait, d.ring = 2*time.Second, ring })
			o := d.line(t)
			o.rings = 500 * time.Millisecond
			p := newAPhone(t, o.opens(t))
			p.sends("INVITE", "call", 1, to112)
			eventually(t, "the phone does not hear "+want, func() bool { return p.said("call") == want })
		})
	}
}

// A phone on TCP loses its connection while the line tries, and sends the same INVITE
// over a new one: it is one call, and the phone hears the rest there.
func TestAPhoneOnTCPConnectsAgainWhileTheLineTries(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	d.set(func() { d.wait = time.Second })
	o := d.line(t)
	at := o.opens(t)
	body := "v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 9 RTP/AVP 8\r\n"
	dial := func() net.Conn {
		c, err := net.Dial("tcp", at.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		fmt.Fprintf(c, "INVITE sip:112@h SIP/2.0\r\nVia: SIP/2.0/TCP 127.0.0.1:9;branch=z9hG4bK1\r\nFrom: <sip:dev-1@h>;tag=a\r\nTo: <sip:112@h>\r\nCall-ID: t\r\nCSeq: 1 INVITE\r\nContact: <sip:dev-1@127.0.0.1:9;transport=tcp>\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		return c
	}
	first := dial()
	eventually(t, "the line does not try", func() bool { return d.heard() == "112 200" })
	second := dial() // the first is not closed yet, as after a change of the network
	second.SetReadDeadline(time.Now().Add(4 * time.Second))
	buf, got := make([]byte, 65536), ""
	for !strings.Contains(got, "SIP/2.0 200") {
		n, err := second.Read(buf)
		if err != nil {
			t.Fatalf("over the new connection the phone hears %q, %v", got, err)
		}
		got += string(buf[:n])
	}
	if strings.Contains(got, "SIP/2.0 503") || d.heard() != "112 200" {
		t.Errorf("the phone hears %q, the device got %s", got, d.heard())
	}
	first.Close()
}

// A name server that answers nothing uses up the time for the server's name. The
// gateway then has the address on the way to the internet all the same.
func TestTheLANAddressWithoutANameServer(t *testing.T) {
	t.Parallel()
	want := netip.MustParseAddr("192.168.1.7")
	u, _ := url.Parse("https://pbx.example.com")
	got, sure := lanAddressToward(t.Context(), u, func(ctx context.Context, addr string) (netip.Addr, error) {
		if strings.HasPrefix(addr, "pbx.") {
			<-ctx.Done()
		}
		return want, ctx.Err()
	})
	if got != want || sure {
		t.Errorf("the gateway takes %s, sure %v", got, sure)
	}
}

// The line is forgotten once the server has not known the gateway for long enough,
// and a welcome in between starts the time anew.
func TestTheLineIsNotForgottenAtOnce(t *testing.T) {
	d := newLineDevice(t)
	o := d.line(t)
	g := o.g
	g.state.Line, g.ForgetAfter = o.line, 300*time.Millisecond
	has := func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.state.Line != nil }
	g.notKnown(t.Context())
	time.Sleep(200 * time.Millisecond)
	g.notKnown(t.Context())
	if !has() || o.reads("112") == "" {
		t.Fatal("the line is gone at the server's first word")
	}
	g.mu.Lock()
	g.unknown = time.Time{} // a welcome (take)
	g.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	g.notKnown(t.Context())
	if !has() {
		t.Fatal("a welcome in between does not count")
	}
	time.Sleep(400 * time.Millisecond)
	g.notKnown(t.Context())
	if has() || o.reads("112") != "" {
		t.Error("the line stays for good")
	}
}

// A phone with +sip.instance="<urn:uuid:...>" in its Contact still stays registered while
// the server is away, can unregister with expires=0 before +sip.instance, and receives
// BYE/OPTIONS from the gateway during an emergency call, just like an ordinary Contact.
func TestAPhoneWithInstanceParamRegistersAndEndsCalls(t *testing.T) {
	for name, extra := range map[string]string{
		"ordinary contact":  "",
		"with sip.instance": `;+sip.instance="<urn:uuid:11111111-1111-1111-1111-111111111111>"`,
	} {
		t.Run(name, func(t *testing.T) {
			d := newLineDevice(t)
			o := d.line(t)
			reg := func(contact string) *sbc.Message {
				raw := fmt.Sprintf("REGISTER sip:127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1:9;branch=z9hG4bK1\r\nFrom: <sip:dev-1@example.org>;tag=a\r\nTo: <sip:dev-1@example.org>\r\nCall-ID: reg1\r\nCSeq: 1 REGISTER\r\nContact: %s\r\nExpires: 300\r\nContent-Length: 0\r\n\r\n", contact)
				m, err := sbc.ParseMessage([]byte(raw))
				if err != nil {
					t.Fatal(err)
				}
				var reply []byte
				if !o.registers("127.0.0.1:9", m, func(b []byte) { reply = b }) {
					t.Fatal("REGISTER was not handled locally")
				}
				out, err := sbc.ParseMessage(reply)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			res := reg("<sip:dev-1@127.0.0.1:9>" + extra)
			if got := res.Header("Contact"); got != "<sip:dev-1@127.0.0.1:9>;expires=60" {
				t.Errorf("REGISTER reply Contact = %q, want <sip:dev-1@127.0.0.1:9>;expires=60", got)
			}
			unreg := reg("<sip:dev-1@127.0.0.1:9>;expires=0" + extra)
			if got := unreg.Header("Contact"); got != "" {
				t.Errorf("unregister reply Contact = %q, want empty", got)
			}
			body := "v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 9 RTP/AVP 8\r\n"
			inv, err := sbc.ParseMessage(fmt.Appendf(nil, "INVITE sip:112@127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1:9;branch=z9hG4bK2\r\nFrom: <sip:dev-1@example.org>;tag=a\r\nTo: <sip:112@example.org>\r\nCall-ID: c-inst\r\nCSeq: 1 INVITE\r\nContact: <sip:dev-1@127.0.0.1:9>%s\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", extra, len(body), body))
			if err != nil {
				t.Fatal(err)
			}
			c, err := o.begin("127.0.0.1:9", inv, "112", false)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { c.giveUp(false); c.dev.hangUp(); c.b.close(); o.drop(c) }()
			bye := c.request("BYE")
			if !strings.HasPrefix(string(bye), "BYE sip:dev-1@127.0.0.1:9 SIP/2.0\r\n") {
				t.Errorf("gateway BYE = %q, want request to sip:dev-1@127.0.0.1:9", string(bye))
			}
		})
	}
}

// Once a call on the site's own line is hung up before the device answered, the gateway
// stops retransmitting INVITE 112 instead of placing a ghost emergency call later.
// Without a hang-up, retransmissions still reach a device that becomes reachable shortly after.
func TestDeviceCallStopsRetransmittingInviteAfterHangUp(t *testing.T) {
	t.Run("hang up before first word", func(t *testing.T) {
		d := newLineDevice(t)
		d.set(func() { d.mute = true })
		o := d.line(t)
		c := o.calls112(t, 9)
		defer func() { c.b.close(); o.drop(c) }()
		eventually(t, "no initial INVITE", func() bool { return d.heard() != "" })
		c.dev.hangUp()
		time.Sleep(50 * time.Millisecond)
		before := strings.Count(d.heard(), "112")
		time.Sleep(1200 * time.Millisecond)
		if after := strings.Count(d.heard(), "112"); after != before {
			t.Errorf("device got %d INVITEs after hang-up (before %d): %s", after-before, before, d.heard())
		}
	})

	t.Run("ordinary slow device without hang up", func(t *testing.T) {
		d := newLineDevice(t)
		d.set(func() { d.mute = true })
		o := d.line(t)
		c := o.calls112(t, 9)
		defer func() { c.giveUp(false); c.dev.hangUp(); c.b.close(); o.drop(c) }()
		eventually(t, "no initial INVITE", func() bool { return d.heard() != "" })
		d.set(func() { d.mute = false; d.busy = false })
		answered := false
		for ev := range c.dev.out {
			if ev.kind == deviceAnswered {
				answered = true
				c.dev.hangUp()
				break
			}
			if ev.kind == deviceFailed {
				break
			}
		}
		if !answered {
			t.Fatalf("ordinary call did not connect on retransmitted INVITE: %s", d.heard())
		}
	})
}

// scripted is a device that says only what a test has it say, and notes what it got.
type scripted struct {
	*deviceCall
	conn net.PacketConn
	from net.Addr
	mu   sync.Mutex
	got  []*sbc.Message
	// offered runs in the call's own goroutine when the device makes it an offer
	offered func()
}

func dialScripted(t *testing.T) *scripted {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	line := sbc.EmergencyLine{Address: "127.0.0.1", Port: conn.LocalAddr().(*net.UDPAddr).Port, User: "gateway", Password: "test-only"}
	dev, err := openDevice(line, netip.MustParseAddr("127.0.0.1"), (&Gateway{}).log())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dev.close)
	s := &scripted{conn: conn}
	go func() {
		buf := make([]byte, 65536)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			if m, err := sbc.ParseMessage(buf[:n]); err == nil {
				s.mu.Lock()
				s.got, s.from = append(s.got, m), from
				s.mu.Unlock()
			}
		}
	}()
	s.deviceCall = dev.dial("112", []byte("v=0\r\n"), func([]byte) []byte { s.offered(); return nil })
	eventually(t, "no INVITE", func() bool { return s.count("INVITE", 1) > 0 })
	return s
}

func (s *scripted) count(method string, seq uint64) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.got {
		if m.Method == method && m.CSeqNumber() == seq {
			n++
		}
	}
	return n
}

// says answers the first INVITE.
func (s *scripted) says(status int, lines ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.conn.WriteTo(sbc.ResponseWith(s.got[0], status, "Answer", append(lines, fmt.Sprintf("Contact: <sip:l@%s>", s.conn.LocalAddr())), nil), s.from)
}

// A device whose first word comes after the gateway gave its call up has the INVITE all
// the same, and would call the emergency services for nobody.
func TestADeviceThatAnswersLateLosesTheCall(t *testing.T) {
	const challenge = `WWW-Authenticate: Digest realm="line", nonce="n1", algorithm=MD5`
	// takenBack has the device say 100 now, and the CANCEL come until it confirms the end
	takenBack := func(t *testing.T, s *scripted) {
		if n := s.count("CANCEL", 1); n != 0 {
			t.Fatalf("%d CANCELs before the first word", n)
		}
		s.says(100)
		time.Sleep(sipT1 / 2)
		if n := s.count("CANCEL", 1); n != 1 {
			t.Errorf("%d CANCELs right after the first word", n)
		}
		eventually(t, "no CANCEL is repeated", func() bool { return s.count("CANCEL", 1) >= 2 })
		s.says(487)
		eventually(t, "the end is not confirmed", func() bool { return s.count("ACK", 1) > 0 })
		n := s.count("CANCEL", 1)
		time.Sleep(1200 * time.Millisecond)
		if more := s.count("CANCEL", 1); more != n {
			t.Errorf("%d CANCELs after the end", more-n)
		}
	}
	silent := func(t *testing.T, s *scripted) { // until the gateway gives the call up
		began := time.Now()
		var kinds []deviceKind
		for ev := range s.out {
			kinds = append(kinds, ev.kind)
		}
		if took := time.Since(began); took > deviceSilent+time.Second || !slices.Equal(kinds, []deviceKind{deviceFailed}) {
			t.Fatalf("whoever dialled hears %v after %s", kinds, took)
		}
	}
	for name, run := range map[string]func(t *testing.T, s *scripted){
		"it tries": func(t *testing.T, s *scripted) {
			silent(t, s)
			time.Sleep(time.Second)
			takenBack(t, s)
		},
		"it takes the call": func(t *testing.T, s *scripted) {
			silent(t, s)
			s.says(200)
			eventually(t, "the call is not ended", func() bool { return s.count("ACK", 1) > 0 && s.count("BYE", 2) > 0 })
			if s.count("CANCEL", 1) != 0 {
				t.Error("a CANCEL for an answered call")
			}
		},
		"it asks for the password": func(t *testing.T, s *scripted) {
			silent(t, s)
			s.says(401, challenge)
			eventually(t, "no ACK", func() bool { return s.count("ACK", 1) > 0 })
			time.Sleep(300 * time.Millisecond)
			if s.count("INVITE", 2) != 0 {
				t.Error("the call is dialled again with the password")
			}
		},
		"after a hang-up": func(t *testing.T, s *scripted) {
			s.hangUp()
			time.Sleep(300 * time.Millisecond)
			takenBack(t, s)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run(t, dialScripted(t))
		})
	}
	// Both are there when the call looks, and it takes either first, so more than once
	t.Run("a hang-up together with the question for the password", func(t *testing.T) {
		t.Parallel()
		for range 20 {
			s := dialScripted(t)
			s.mu.Lock()
			asks, err := sbc.ParseMessage(sbc.ResponseWith(s.got[0], 401, "Unauthorized", []string{challenge}, nil))
			s.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			offer, err := sbc.ParseMessage([]byte("UPDATE sip:gateway@127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1;branch=z9hG4bKu\r\nFrom: <sip:l@127.0.0.1>;tag=l\r\n" +
				"To: <sip:gateway@127.0.0.1>;tag=g\r\nCall-ID: " + s.callID + "\r\nCSeq: 1 UPDATE\r\nContent-Type: application/sdp\r\nContent-Length: 5\r\n\r\nv=0\r\n"))
			if err != nil {
				t.Fatal(err)
			}
			s.offered = func() {
				s.in <- asks
				s.hangUp()
			}
			s.in <- offer
			eventually(t, "no ACK", func() bool { return s.count("ACK", 1) > 0 })
			time.Sleep(50 * time.Millisecond)
			if s.count("INVITE", 2) != 0 {
				t.Fatal("the call is dialled again after the hang-up")
			}
		}
	})
}

// A re-INVITE or UPDATE from a video phone with active audio and an inactive video line
// must keep audio sendrecv, and an early UPDATE before the device sent SDP must not
// produce a malformed 2-byte SDP body. Ordinary audio-only hold and resume offers keep
// the same direction answers.
func TestBridgeAgreedKeepsAudioActiveWithVideoAndEmptyBefore(t *testing.T) {
	local := netip.MustParseAddr("127.0.0.1")
	b, err := newBridge("20000-20999", local, local, local, local)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	initial := []byte("v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40000 RTP/AVP 8\r\na=sendrecv\r\nm=video 40002 RTP/AVP 96\r\na=sendrecv\r\n")
	if _, ok := b.offer(initial); !ok {
		t.Fatal("offer rejected")
	}
	if got := b.agreed([]byte("v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40004 RTP/AVP 8\r\n"), nil, &b.phone); len(got) != 0 {
		t.Errorf("early agreed before device SDP = %q, want empty", string(got))
	}
	b.phone.mu.Lock()
	port := b.phone.to.Port()
	b.phone.mu.Unlock()
	if port != 40004 {
		t.Errorf("phone RTP port after early update = %d, want 40004", port)
	}
	before := b.answer([]byte("v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 50000 RTP/AVP 8\r\na=sendrecv\r\nm=video 0 RTP/AVP 96\r\na=inactive\r\n"), &b.device, &b.phone)
	for name, tc := range map[string]struct {
		offer string
		want  string
	}{
		"ordinary audio hold":             {offer: "v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40004 RTP/AVP 8\r\na=sendonly\r\n", want: "a=recvonly"},
		"ordinary audio resume":           {offer: "v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40004 RTP/AVP 8\r\na=sendrecv\r\n", want: "a=sendrecv"},
		"ordinary audio default":          {offer: "v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40004 RTP/AVP 8\r\n", want: "a=sendrecv"},
		"inactive video line":             {offer: "v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40004 RTP/AVP 8\r\na=sendrecv\r\nm=video 0 RTP/AVP 96\r\na=inactive\r\n", want: "a=sendrecv"},
		"session inactive audio sendrecv": {offer: "v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\na=inactive\r\nm=audio 40004 RTP/AVP 8\r\na=sendrecv\r\n", want: "a=sendrecv"},
	} {
		t.Run(name, func(t *testing.T) {
			got := string(b.agreed([]byte(tc.offer), before, &b.phone))
			audio, video, _ := strings.Cut(got, "m=video")
			if video != " 0 RTP/AVP 96\r\na=inactive\r\n" {
				t.Errorf("the video line says %q", video)
			}
			if !strings.Contains(audio, tc.want+"\r\n") || (tc.want != "a=inactive" && strings.Contains(audio, "a=inactive")) {
				t.Errorf("agreed audio section = %q, want %s without a=inactive", audio, tc.want)
			}
		})
	}
}

// When a phone answers a server challenge with a new INVITE on a different RTP port,
// the site's emergency line updates the bridge so initial emergency audio reaches it.
// An ordinary challenge keeping the same RTP port leaves the target unchanged.
func TestOwnCallMovesUpdatesPhoneRTPPort(t *testing.T) {
	for name, nextPort := range map[string]int{
		"ordinary same port":       40000,
		"new port after challenge": 40002,
	} {
		t.Run(name, func(t *testing.T) {
			d := newLineDevice(t)
			o := d.line(t)
			c := o.calls112(t, 40000)
			defer func() { c.giveUp(false); c.dev.hangUp(); c.b.close(); o.drop(c) }()
			c.moves("127.0.0.1:9", o.invites(t, 2, nextPort).Bytes())
			c.b.phone.mu.Lock()
			got := c.b.phone.to.Port()
			c.b.phone.mu.Unlock()
			if int(got) != nextPort {
				t.Errorf("phone RTP port after moves = %d, want %d", got, nextPort)
			}
		})
	}
}
