package gateway

import (
	"fmt"
	"net"
	"net/netip"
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
			switch m.Method {
			case "INVITE":
				if status, sdp = 486, nil; !d.busy {
					status, sdp, d.busy = 200, []byte("v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 9 RTP/AVP 8\r\n"), true
				}
				d.got = append(d.got, fmt.Sprintf("%s %d", sbc.URIUser(m.RequestURI), status))
			case "BYE":
				d.got = append(d.got, "BYE")
				time.AfterFunc(200*time.Millisecond, func() { d.mu.Lock(); d.busy = false; d.mu.Unlock() })
			}
			d.mu.Unlock()
			conn.WriteToUDPAddrPort(sbc.ResponseWith(m, status, "Answer", []string{fmt.Sprintf("Contact: <sip:l@%s>", conn.LocalAddr())}, sdp), from)
		}
	}()
	return d
}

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
	go c.run(func() bool { close(took); return true }, func() { t.Error("the line did not take the call") })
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
			go func() { c.run(func() bool { return true }, func() {}); close(over) }()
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
			c.run(func() bool { c.own(); return true }, func() { t.Error("the line did not take a call") })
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
	case <-time.After(15 * time.Second):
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
		}, func() {})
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
	first.run(func() bool { return false }, func() {})
	if find("CANCEL", 2, "") != second || find("BYE", 3, ";tag=x") != second {
		t.Error("the second call is lost")
	}
	second.giveUp(false)
	second.run(func() bool { return false }, func() {})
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
				c.run(func() bool { return false }, func() {})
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
	go c.run(func() bool { c.own(); close(took); return true }, func() { t.Error("the line did not take the call") })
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

// A phone from outside the gateway's networks gets neither the line nor an answer to
// its REGISTER, though it dials an emergency number while the server is away.
func TestAPhoneFromOutsideGetsNothingOfTheLine(t *testing.T) {
	t.Parallel()
	d := newLineDevice(t)
	o := d.line(t)
	o.s.media = &sbc.Media{Phones: true, Bind: o.g.Bind, Advertise: o.g.LAN, PortLo: 44000, PortHi: 44099}
	for flow, want := range map[string]string{"198.51.100.7:5060": "503 503", "127.0.0.1:9": "100 200"} {
		var heard []string
		hear := func(b []byte) { heard = append(heard, strings.Fields(string(b))[1]) }
		o.s.fromPhone(flow, o.invites(t, 1, 9), hear)
		o.s.fromPhone(flow, o.message(t, "REGISTER", 7, "", ""), hear)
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
