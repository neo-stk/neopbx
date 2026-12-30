package sbc

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

// flow is the phone every message here is of.
const flow = "127.0.0.1:5060"

func udp(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func port(c *net.UDPConn) int { return c.LocalAddr().(*net.UDPAddr).Port }

func sdpMsg(t *testing.T, request bool, addr string, p int) *Message {
	t.Helper()
	body := fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 %s\r\ns=-\r\nc=IN IP4 %s\r\nt=0 0\r\nm=audio %d RTP/AVP 0\r\n", addr, addr, p)
	start := "SIP/2.0 200 OK"
	if request {
		start = "INVITE sip:203@pbx SIP/2.0"
	}
	m, err := ParseMessage([]byte(start + "\r\nCall-ID: c1\r\nCSeq: 1 INVITE\r\nContent-Type: application/sdp\r\n\r\n" + body))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// recv waits for one packet on c and returns it with its source.
func recv(t *testing.T, c *net.UDPConn) (string, netip.AddrPort) {
	t.Helper()
	buf := make([]byte, 1500)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, from, err := c.ReadFromUDPAddrPort(buf)
	if err != nil {
		t.Fatalf("no packet arrived: %v", err)
	}
	return string(buf[:n]), from
}

// TestMediaFlowsBothWaysThroughTwoEnds wires the gateway's end and the
// server's end of a tunnel together and sends audio between a phone and
// Asterisk, which are two UDP sockets.
func TestMediaFlowsBothWaysThroughTwoEnds(t *testing.T) {
	lo := netip.MustParseAddr("127.0.0.1")
	gw := &Media{Phones: true, Bind: lo, Advertise: lo}
	srv := &Media{Bind: lo, Target: lo}
	gw.Send, srv.Send = srv.Deliver, gw.Deliver
	defer gw.Close()
	defer srv.Close()

	phone, asterisk := udp(t), udp(t)

	// The phone's offer: the gateway learns where the phone wants audio,
	// the server points Asterisk at its socket.
	offer := sdpMsg(t, true, "127.0.0.1", port(phone))
	gw.Learn(flow, offer)
	srv.Rewrite(flow, offer)
	toAsterisk := MediaLines(offer.Body)[0]
	if toAsterisk.Port == port(phone) {
		t.Fatal("the server did not rewrite the phone's SDP")
	}
	// Asterisk's answer names an address the server never sends to.
	answer := sdpMsg(t, false, "203.0.113.9", port(asterisk))
	srv.Learn(flow, answer)
	gw.Rewrite(flow, answer)
	toPhone := MediaLines(answer.Body)[0]
	if toPhone.Addr != lo || toPhone.Port == port(asterisk) {
		t.Fatalf("the gateway did not rewrite Asterisk's SDP: %+v", toPhone)
	}

	// Phone to Asterisk.
	if _, err := phone.WriteToUDPAddrPort([]byte("from phone"), netip.AddrPortFrom(lo, uint16(toPhone.Port))); err != nil {
		t.Fatal(err)
	}
	got, from := recv(t, asterisk)
	if got != "from phone" || int(from.Port()) != toAsterisk.Port {
		t.Fatalf("Asterisk got %q from %v, want it from %d", got, from, toAsterisk.Port)
	}
	// Asterisk to the phone.
	if _, err := asterisk.WriteToUDPAddrPort([]byte("from asterisk"), from); err != nil {
		t.Fatal(err)
	}
	got, from = recv(t, phone)
	if got != "from asterisk" || int(from.Port()) != toPhone.Port {
		t.Fatalf("the phone got %q from %v, want it from %d", got, from, toPhone.Port)
	}
	if gw.Sessions() != 1 || srv.Sessions() != 1 {
		t.Fatalf("sessions %d %d", gw.Sessions(), srv.Sessions())
	}
	if gw.PacketsOut.Load() != 1 || gw.PacketsIn.Load() != 1 {
		t.Fatalf("counters out %d in %d", gw.PacketsOut.Load(), gw.PacketsIn.Load())
	}

	// Another host on the LAN cannot send audio into the call: the
	// session follows another port of the phone's address only.
	stranger, _ := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2)})
	if stranger != nil {
		defer stranger.Close()
		stranger.WriteToUDPAddrPort([]byte("injected"), netip.AddrPortFrom(lo, uint16(toPhone.Port)))
		asterisk.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		buf := make([]byte, 100)
		if n, _, err := asterisk.ReadFromUDPAddrPort(buf); err == nil {
			t.Fatalf("a packet from another address went through: %q", buf[:n])
		}
	}

	bye, _ := ParseMessage([]byte("BYE sip:x SIP/2.0\r\nCall-ID: c1\r\nCSeq: 2 BYE\r\n\r\n"))
	gw.Learn(flow, bye)
	srv.Rewrite(flow, bye)
	if gw.Sessions() != 0 || srv.Sessions() != 0 {
		t.Fatal("a BYE left sessions open")
	}
}

// The server's end takes sound for a call only from the port Asterisk named for it. An
// older call may still send to the port the new one got, before Asterisk says anything in
// the new one (#3496). A phone may send from any of its ports first, so the gateway's end
// follows it.
func TestAnOlderCallsSoundStaysOutOfANewOne(t *testing.T) {
	lo := netip.MustParseAddr("127.0.0.1")
	for name, m := range map[string]*Media{"the server's end": {Bind: lo, Target: lo}, "the gateway's end": {Phones: true, Bind: lo}} {
		t.Run(name, func(t *testing.T) {
			passed := make(chan string, 8)
			m.Send = func(d []byte) {
				_, rtcp, packet, _ := ParseDatagram(d)
				passed <- fmt.Sprintf("%s %t", packet, rtcp)
			}
			defer m.Close()
			named, namedRTCP, err := (&Media{Bind: lo}).listenPair(0)
			if err != nil {
				t.Fatal(err)
			}
			defer named.Close()
			defer namedRTCP.Close()
			older := udp(t)
			call, answer := sdpMsg(t, true, "127.0.0.1", 4000), sdpMsg(t, false, "127.0.0.1", port(named))
			if m.Phones { // whose own side starts the call
				call, answer = sdpMsg(t, true, "127.0.0.1", port(named)), sdpMsg(t, false, "127.0.0.1", 4000)
				m.Learn(flow, call)
				m.Rewrite(flow, answer)
			} else {
				m.Rewrite(flow, call)
				m.Learn(flow, answer)
			}
			at := MediaLines(call.Body)[0].Port
			if m.Phones {
				at = MediaLines(answer.Body)[0].Port
			}
			to := func(p int) netip.AddrPort { return netip.AddrPortFrom(lo, uint16(p)) }
			older.WriteToUDPAddrPort([]byte("older"), to(at))
			older.WriteToUDPAddrPort([]byte("older"), to(at+1))
			time.Sleep(100 * time.Millisecond)
			named.WriteToUDPAddrPort([]byte("own"), to(at))
			namedRTCP.WriteToUDPAddrPort([]byte("own"), to(at+1))
			time.Sleep(100 * time.Millisecond)
			older.WriteToUDPAddrPort([]byte("older"), to(at))
			time.Sleep(100 * time.Millisecond)
			var got []string
			for len(passed) > 0 {
				got = append(got, <-passed)
			}
			slices.Sort(got)
			want := []string{"own false", "own true"}
			if m.Phones {
				want = []string{"older false", "older true", "own false", "own true"}
			}
			if !slices.Equal(got, want) {
				t.Errorf("into the tunnel go %q, want %q", got, want)
			}
		})
	}
}

func TestMediaPortsComeFromTheRange(t *testing.T) {
	lo := netip.MustParseAddr("127.0.0.1")
	lp, hp, err := ParsePortRange("41000-41003")
	if err != nil {
		t.Fatal(err)
	}
	m := &Media{Phones: true, Bind: lo, PortLo: lp, PortHi: hp}
	defer m.Close()
	for i := range 3 {
		msg := sdpMsg(t, true, "127.0.0.1", 4000)
		msg.headers[0].value = fmt.Sprintf("c%d", i)
		m.Rewrite(flow, msg)
		p := MediaLines(msg.Body)[0].Port
		if i < 2 && (p < lp || p > hp || p%2 != 0) {
			t.Fatalf("port %d out of %d-%d", p, lp, hp)
		}
		if i == 2 && p != discardPort {
			t.Fatalf("a third call got port %d from a range for two", p)
		}
	}
	for _, bad := range []string{"20000", "100-200", "20000-20001", "x-y"} {
		if _, _, err := ParsePortRange(bad); err == nil {
			t.Errorf("%q passed", bad)
		}
	}
	if !strings.Contains(fmt.Sprint(Settings{MediaPorts: "1-2"}.Validate()), "media_ports") {
		t.Error("settings took a bad range")
	}
}
