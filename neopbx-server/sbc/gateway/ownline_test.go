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
	g.lan.own.apply(t.Context(), &sbc.EmergencyLine{Address: "127.0.0.1", Port: d.conn.LocalAddr().(*net.UDPAddr).Port, Calls: 1})
	t.Cleanup(g.lan.own.close)
	return &g.lan.own
}

func (o *ownLine) calls112(t *testing.T, rtp int) *ownCall {
	t.Helper()
	body := fmt.Sprintf("v=0\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio %d RTP/AVP 8\r\n", rtp)
	m, err := sbc.ParseMessage(fmt.Appendf(nil, "INVITE sip:112@127.0.0.1 SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1:9;branch=z9hG4bK1\r\nFrom: <sip:dev-1@h>;tag=a\r\nTo: <sip:112@h>\r\nCall-ID: c1\r\nCSeq: 1 INVITE\r\nContact: <sip:dev-1@127.0.0.1:9>\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", len(body), body))
	if err != nil {
		t.Fatal(err)
	}
	c, err := o.begin("127.0.0.1:9", m, "112")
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
	c.giveUp()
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
				c.giveUp()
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
