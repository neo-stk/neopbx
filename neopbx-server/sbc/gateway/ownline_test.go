package gateway

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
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
	c, err := o.begin("127.0.0.1:9", o.invites(t, 1, rtp), "112")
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
	if _, err := o.begin("127.0.0.1:9", o.invites(t, 2, 9), "112"); err != errLineBusy {
		t.Fatalf("a call whose phone talks loses the line: %v", err)
	}
	time.Sleep(400 * time.Millisecond) // the phone's battery is empty
	second, err := o.begin("127.0.0.1:9", o.invites(t, 3, 9), "112")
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
	second, err := o.begin("127.0.0.1:9", o.invites(t, 2, 9), "112")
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
}

func newAPhone(t *testing.T, at netip.AddrPort) *aPhone {
	t.Helper()
	conn, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(at))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	p := &aPhone{conn: conn, heard: map[string][]string{}, there: true}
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
// asked before its call gives the line up, and any answer keeps the call, for a new
// one as for the end after long silence. Only a phone that does not answer is gone.
func TestAPhoneThatAnswersKeepsItsCall(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	o := d.line(t)
	o.gone, o.lost = 200*time.Millisecond, 1500*time.Millisecond
	at := o.opens(t)
	held, second := newAPhone(t, at), newAPhone(t, at)
	held.sends("INVITE", "held", 1, to112)
	eventually(t, "the call is not answered", func() bool { return held.said("held") == "100 200" })
	time.Sleep(3 * time.Second) // longer than the end after silence
	second.sends("INVITE", "second", 1, to112)
	eventually(t, "the second call hears nothing", func() bool { return second.said("second") == "100 503" })
	if got := d.heard(); got != "112 200" || held.said("held") != "100 200 OPTIONS" {
		t.Fatalf("a call on hold: the device got %s, its phone %s", got, held.said("held"))
	}
	held.mu.Lock()
	held.there = false // the battery is empty
	held.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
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
