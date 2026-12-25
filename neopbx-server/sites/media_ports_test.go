package sites

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// invite is a phone's INVITE; from is its address on the LAN, body its SDP.
func invite(from, user, number, callID string, seq int, body string) string {
	return fmt.Sprintf("INVITE sip:%s@pbx.test SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bK%s%d\r\nFrom: <sip:%s@pbx.test>;tag=2\r\n"+
		"To: <sip:%s@pbx.test>\r\nCall-ID: %s\r\nCSeq: %d INVITE\r\nContact: <sip:%s@%s>\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s",
		number, from, callID, seq, user, number, callID, seq, user, from, len(body), body)
}

// lines is an SDP with n audio lines.
func lines(n int) string {
	return sdp("127.0.0.4", 4000) + strings.Repeat("m=audio 4002 RTP/AVP 0\r\n", n-1)
}

// wanted reads what reaches the fake Asterisk and passes on the requests of
// calls whose id begins with "phone".
func wanted(t *testing.T, asterisk *net.UDPConn) <-chan struct {
	m    *sbc.Message
	from netip.AddrPort
} {
	out := make(chan struct {
		m    *sbc.Message
		from netip.AddrPort
	}, 16)
	asterisk.SetReadDeadline(time.Time{})
	go func() {
		buf := make([]byte, 65536)
		for {
			n, from, err := asterisk.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			if m, err := sbc.ParseMessage(buf[:n]); err == nil && strings.HasPrefix(m.CallID(), "phone") {
				out <- struct {
					m    *sbc.Message
					from netip.AddrPort
				}{m, from}
			}
		}
	}()
	return out
}

// The relay keeps sockets for a limited number of phone addresses. A phone
// that registered keeps its own, and one that comes for the first time gets
// one.
func TestARegisteredPhoneKeepsItsSocketAndANewOneGetsOne(t *testing.T) {
	r := newRelay(t)
	site := r.site("Hamburg office", nil)
	mine := r.device("201", calling.DeviceDeskPhone, r.dept)
	if err := r.setDevices(site, mine); err != nil {
		t.Fatal(err)
	}
	gw, _ := r.connect(site, r.pair(site))
	defer r.svc.Drop(site.ID)
	user := fmt.Sprintf("dev-%d", mine)
	send := func(flow, raw string) {
		t.Helper()
		if err := gw.WriteFrame(sbc.SIPFrame(flow, []byte(raw))); err != nil {
			t.Fatal(err)
		}
	}
	got := wanted(t, r.asterisk)
	send("192.168.1.20:5060", strings.Replace(string(register(mine, "")), "Call-ID: ", "Call-ID: phone-", 1))
	reg := <-got
	r.asterisk.WriteToUDPAddrPort([]byte(reply(reg.m, 200, "Contact: <sip:x@y>;expires=300\r\n", "")), reg.from)
	if _, m := readSIP(t, gw); m.Status != 200 {
		t.Fatalf("the phone got %d", m.Status)
	}
	send("192.168.1.20:5060", strings.Replace(string(register(mine, "")), "REGISTER", "OPTIONS", 2)+lines(3))
	for i := range maxFlows + 300 {
		flow := fmt.Sprintf("10.0.%d.%d:5060", i>>8, i&255)
		send(flow, invite(flow, user, "202", fmt.Sprint("other-", i), 1, lines(3)))
	}
	// As a phone does over UDP, it sends its INVITE again until somebody
	// answers: the fake Asterisk's socket holds only so many
	for try := 0; ; try++ {
		send("192.168.1.30:5060", invite("192.168.1.30:5060", user, "112", "phone-new", 1, sdp("192.168.1.30", 4000)))
		select {
		case c := <-got:
			if ml := sbc.MediaLines(c.m.Body)[0]; c.m.CallID() != "phone-new" || ml.Port < 1024 {
				t.Fatalf("Asterisk got %s with port %d", c.m.CallID(), ml.Port)
			}
		case <-time.After(time.Second):
			if try < 20 {
				continue
			}
			t.Fatal("the new phone's call did not reach Asterisk")
		}
		break
	}
	if l := r.svc.State(site.ID); l.Flows > maxFlows || l.MediaSessions > 512 {
		t.Fatalf("%d addresses and %d media sessions are open", l.Flows, l.MediaSessions)
	}
	// Asterisk reaches the registered phone where it registered
	fmt.Fprintf(writerTo{r.asterisk, reg.from}, "OPTIONS sip:x@y SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1:5060;branch=z9hG4bKq\r\nFrom: <sip:pbx>;tag=1\r\nTo: <sip:x@y>\r\nCall-ID: q\r\nCSeq: 1 OPTIONS\r\n\r\n")
	if flow, m := readSIP(t, gw); flow != "192.168.1.20:5060" || m.Method != "OPTIONS" {
		t.Fatalf("%s for %s", m.Method, flow)
	}
}

// exchange sends a tone each way and expects it at the other end.
func (p *phone) exchange(what string, asterisk *net.UDPConn, toPhone, toAsterisk sbc.MediaLine) {
	p.t.Helper()
	for _, way := range []struct {
		from, to *net.UDPConn
		at       sbc.MediaLine
	}{{asterisk, p.rtp, toPhone}, {p.rtp, asterisk, toAsterisk}} {
		way.from.WriteToUDPAddrPort([]byte(what), netip.AddrPortFrom(way.at.Addr, uint16(way.at.Port)))
		buf := make([]byte, 1500)
		way.to.SetReadDeadline(time.Now().Add(10 * time.Second))
		if n, _, err := way.to.ReadFromUDPAddrPort(buf); err != nil || string(buf[:n]) != what {
			p.t.Fatalf("%s: heard %q, %v", what, buf[:n], err)
		}
	}
}

// TestACallHasItsAudioBesideCallsThatWait runs the gateway and the
// server's end against a fake Asterisk. Beside calls that wait for their
// answer, a phone calls 112: it is asked for its password, hears the
// announcement before the answer, and keeps its audio when the tunnel
// breaks while it rings and while it is up.
func TestACallHasItsAudioBesideCallsThatWait(t *testing.T) {
	st := newStack(t, true)
	o := st.office(t) // 50 calls
	got := wanted(t, st.asterisk)
	others := []*net.UDPConn{}
	for range 20 {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 4)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		others = append(others, c)
	}
	at := net.UDPAddrFromAddrPort(netip.AddrPortFrom(o.gatewayIP, uint16(o.sipPort)))
	wait := func(name string) {
		for i := range 200 {
			c := others[i%len(others)]
			raw := invite(c.LocalAddr().String(), fmt.Sprintf("dev-%d", o.mine), []string{"202", "112"}[i%2], fmt.Sprintf("%s-%d", name, i), 1, lines(10))
			if i%5 == 0 {
				raw = strings.NewReplacer("INVITE sip", "OPTIONS sip", "1 INVITE", "1 OPTIONS").Replace(raw)
			}
			c.WriteToUDP([]byte(raw), at)
			time.Sleep(time.Millisecond) // the gateway's socket holds only so many
		}
	}
	ports := func(what string, want int) {
		t.Helper()
		waitFor(t, fmt.Sprintf("%s: the gateway has %d sessions open", what, want), func() bool { return o.gw.Stats().MediaSessions == want })
	}
	cut := func() {
		t.Helper()
		st.svc.mu.Lock()
		sc := st.svc.live[o.site.ID]
		st.svc.mu.Unlock()
		before := o.gw.Status().Reconnects
		sc.current().Close("cut")
		waitFor(t, "the gateway reconnected", func() bool {
			return o.gw.Status().Reconnects > before && st.svc.State(o.site.ID).Connected && o.gw.Status().Connected
		})
	}
	ph := newPhone(t, o, o.mine)
	astRTP, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer astRTP.Close()
	offer := sdp("127.0.0.3", ph.rtp.LocalAddr().(*net.UDPAddr).Port)
	astSDP := sdp("203.0.113.5", astRTP.LocalAddr().(*net.UDPAddr).Port)
	from := ph.sip.LocalAddr().String()
	say := func(c struct {
		m    *sbc.Message
		from netip.AddrPort
	}, status int, body string) *sbc.Message {
		t.Helper()
		st.asterisk.WriteToUDPAddrPort([]byte(reply(c.m, status, "", body)), c.from)
		m := ph.read()
		if m.Status != status {
			t.Fatalf("the phone got %d, want %d", m.Status, status)
		}
		return m
	}

	wait("before")
	ph.send(invite(from, ph.user, "112", "phone-1", 1, offer))
	say(<-got, 401, "")
	ports("asked for the password", 0)
	ph.send(invite(from, ph.user, "112", "phone-1", 2, offer))
	call := <-got
	wait("during")
	say(call, 100, "")
	ports("Asterisk took the call", 1)
	toPhone := sbc.MediaLines(call.m.Body)[0]
	early := sbc.MediaLines(say(call, 183, astSDP).Body)[0]
	ph.exchange("the announcement", astRTP, toPhone, early)
	cut()
	ph.exchange("ringing after the break", astRTP, toPhone, early)
	taken := sbc.MediaLines(say(call, 200, astSDP).Body)[0]
	if taken.Port != early.Port {
		t.Fatalf("the phone's port moved from %d to %d", early.Port, taken.Port)
	}
	ph.exchange("112", astRTP, toPhone, taken)
	wait("up")
	cut()
	ph.exchange("112 after the break", astRTP, toPhone, taken)
	ports("only the call", 1)
	ph.send(strings.NewReplacer("INVITE sip", "BYE sip", "2 INVITE", "3 BYE").Replace(invite(from, ph.user, "112", "phone-1", 2, "")))
	ports("after the call", 0)
}
