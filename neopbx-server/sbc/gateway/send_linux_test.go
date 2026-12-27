package gateway

import (
	"bytes"
	"errors"
	"fmt"
	stdlog "log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// lan is a gateway's side toward the phones on its own, with a SIP port on
// every address.
func lan(t *testing.T) (*lanSide, int) {
	t.Helper()
	c, err := listenUDPShared(netip.MustParseAddrPort("0.0.0.0:0"))
	if err != nil {
		t.Fatal(err)
	}
	s := newLANSide(&Gateway{LAN: netip.MustParseAddr("127.0.0.1")})
	s.sip, s.media = c, &sbc.Media{Phones: true, Bind: netip.IPv4Unspecified(), Advertise: s.g.LAN, PortLo: 24000, PortHi: 24099}
	s.newcomers.learn()
	t.Cleanup(s.close)
	return s, c.LocalAddr().(*net.UDPAddr).Port
}

func phoneSocket(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func response(status int, callID, method, body string) []byte {
	return fmt.Appendf(nil, "SIP/2.0 %d X\r\nVia: SIP/2.0/UDP x\r\nFrom: <sip:a@b>;tag=1\r\nTo: <sip:c@d>;tag=2\r\nCall-ID: %s\r\nCSeq: 1 %s\r\n"+
		"Content-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", status, callID, method, len(body), body)
}

// A phone's answer comes from the gateway's SIP port, and what phones send
// meanwhile arrives there.
func TestAMessageLeavesFromTheSIPPort(t *testing.T) {
	if c, err := net.ListenPacket("udp6", "[::]:0"); err != nil {
		t.Skipf("no IPv6 here: %v", err)
	} else {
		c.Close()
	}
	s, port := lan(t)
	phone, other := phoneSocket(t), phoneSocket(t)
	at := phone.LocalAddr().(*net.UDPAddr).AddrPort()
	s.toPhone(at.String(), response(401, "c", "REGISTER", ""))
	buf := make([]byte, 2000)
	phone.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, from, err := phone.ReadFromUDPAddrPort(buf)
	if err != nil || from != netip.AddrPortFrom(s.g.LAN, uint16(port)) {
		t.Fatalf("the answer came from %v, %v", from, err)
	}

	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				s.sendUDP(at.String(), at, []byte("x"))
			}
		}
	}()
	defer func() { close(stop); <-done }()
	for i := range 3000 {
		other.WriteToUDP([]byte("in"), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
		s.sip.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, _, err := s.sip.ReadFromUDPAddrPort(buf); err != nil {
			t.Fatalf("message %d of a phone did not arrive: %v", i, err)
		}
	}
}

// A phone on IPv6 gets its answer from the SIP port too.
func TestAPhoneOnIPv6GetsItsAnswer(t *testing.T) {
	s, port := lan(t)
	phone, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.IPv6loopback})
	if err != nil {
		t.Skipf("no IPv6 here: %v", err)
	}
	defer phone.Close()
	at := phone.LocalAddr().(*net.UDPAddr).AddrPort()
	s.toPhone(at.String(), response(401, "c", "REGISTER", ""))
	phone.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, from, err := phone.ReadFromUDPAddrPort(make([]byte, 2000)); err != nil || from != netip.AddrPortFrom(netip.IPv6Loopback(), uint16(port)) {
		t.Fatalf("the answer came from %v, %v", from, err)
	}
}

// Where a message can't have a socket of its own it leaves from the SIP
// port's, and the log says so once.
func TestAMessageWithoutItsOwnSocketStillLeaves(t *testing.T) {
	s, _ := lan(t)
	s.sip.Close()
	// Without SO_REUSEADDR the port takes no second socket
	c, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		t.Fatal(err)
	}
	s.sip = c
	var log bytes.Buffer
	s.g.Log = &Logger{level: 1, out: stdlog.New(&log, "", 0)}
	phone := phoneSocket(t)
	at := phone.LocalAddr().(*net.UDPAddr).AddrPort()
	var none ownSocketError
	if err := sendFrom(c, at, []byte("x")); !errors.As(err, &none) {
		t.Fatalf("a second socket on the port: %v", err)
	}
	for range 3 {
		s.toPhone(at.String(), response(401, "c", "REGISTER", ""))
		phone.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, from, err := phone.ReadFromUDPAddrPort(make([]byte, 2000)); err != nil || from.Port() != c.LocalAddr().(*net.UDPAddr).AddrPort().Port() {
			t.Fatalf("the answer came from %v, %v", from, err)
		}
	}
	if n := strings.Count(log.String(), "no socket of its own"); n != 1 {
		t.Fatalf("logged %d times: %s", n, log.String())
	}
}

// Messages and sound reach a phone at once, whatever is on its way to other
// addresses. It needs a network of its own, so it runs where the test may
// make one.
func TestMessagesAndSoundReachAPhoneAtOnce(t *testing.T) {
	const inside = "NEOPBX_TEST_OWN_NETWORK"
	if os.Getenv(inside) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMessagesAndSoundReachAPhoneAtOnce$", "-test.v")
		cmd.Env = append(os.Environ(), inside+"=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNET}
		if os.Getuid() != 0 {
			cmd.SysProcAttr.Cloneflags |= syscall.CLONE_NEWUSER
			cmd.SysProcAttr.UidMappings = []syscall.SysProcIDMap{{HostID: os.Getuid(), Size: 1}}
			cmd.SysProcAttr.GidMappings = []syscall.SysProcIDMap{{HostID: os.Getgid(), Size: 1}}
		}
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), "--- SKIP") || (err != nil && len(out) == 0) {
			t.Skipf("no network of its own here: %v %s", err, out)
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	for _, line := range []string{"link set lo up", "link add office0 type veth peer name office1", "addr add 10.9.0.1/24 dev office0", "link set office0 up", "link set office1 up"} {
		if out, err := exec.Command("ip", strings.Fields(line)...).CombinedOutput(); err != nil {
			t.Skipf("ip %s: %v %s", line, err, out)
		}
	}
	s, _ := lan(t)
	phone := phoneSocket(t)
	at := phone.LocalAddr().(*net.UDPAddr).AddrPort()
	other := func(i int) string { return fmt.Sprintf("10.9.0.%d:5060", 2+i%250) }
	quick := func(what string, do func()) {
		t.Helper()
		done := make(chan struct{})
		go func() { defer close(done); do() }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: still waiting", what)
		}
	}
	hears := func(what string) {
		t.Helper()
		buf := make([]byte, 2000)
		phone.SetReadDeadline(time.Now().Add(time.Second))
		if n, _, err := phone.ReadFromUDPAddrPort(buf); err != nil || !strings.Contains(string(buf[:n]), what) {
			t.Fatalf("the phone got %q instead of %s: %v", buf[:n], what, err)
		}
	}
	quick("answers", func() {
		for i := range 2000 {
			s.toPhone(other(i), response(401, fmt.Sprint("other-", i), "REGISTER", ""))
			if i%100 == 0 { // a phone the gateway sees for the first time
				s.toPhone(at.String(), response(401, fmt.Sprint("phone-", i), "REGISTER", ""))
				hears(fmt.Sprint("phone-", i))
			}
		}
	})

	// The same without a socket of its own for each
	own := s.sip
	shared, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		t.Fatal(err)
	}
	s.sip = shared
	quick("answers from one socket", func() {
		for i := range 300 {
			began := time.Now()
			s.toPhone(other(i), response(401, fmt.Sprint("one-", i), "REGISTER", ""))
			if took := time.Since(began); took > time.Second {
				t.Errorf("message %d took %v", i, took)
				return
			}
		}
	})
	shared.Close()
	s.sip = own

	// Two calls the server started. One of the phones changes where it wants
	// its sound
	sdp := "v=0\r\no=- 1 1 IN IP4 %s\r\ns=-\r\nc=IN IP4 %s\r\nt=0 0\r\nm=video %d RTP/AVP 96\r\n"
	for id, to := range map[string]netip.AddrPort{"moving": netip.MustParseAddrPort("10.9.0.7:4000"), "there": at} {
		s.toPhone(to.String(), fmt.Appendf(nil, "INVITE sip:x@y SIP/2.0\r\nVia: SIP/2.0/UDP x\r\nFrom: <sip:a@b>;tag=1\r\nTo: <sip:c@d>\r\nCall-ID: %s\r\nCSeq: 1 INVITE\r\n\r\n", id))
		m, err := sbc.ParseMessage(response(200, id, "INVITE", fmt.Sprintf(sdp, to.Addr(), to.Addr(), to.Port())))
		if err != nil {
			t.Fatal(err)
		}
		s.media.Learn(to.String(), m)
	}
	hears("INVITE")
	quick("sound", func() {
		for i := range 2000 {
			if i%20 == 0 {
				to := netip.MustParseAddrPort(other(i / 20))
				body := fmt.Sprintf(sdp, to.Addr(), to.Addr(), to.Port())
				m, err := sbc.ParseMessage(fmt.Appendf(nil, "UPDATE sip:x@y SIP/2.0\r\nCall-ID: moving\r\nCSeq: %d UPDATE\r\nContent-Type: application/sdp\r\n\r\n%s", i+1, body))
				if err != nil {
					t.Error(err)
					return
				}
				s.media.Learn("10.9.0.7:4000", m)
			}
			s.deliverMedia(sbc.Datagram(sbc.SessionID("moving", 0), false, make([]byte, 1300)))
			if i%100 == 0 {
				s.deliverMedia(sbc.Datagram(sbc.SessionID("there", 0), false, fmt.Append(nil, "sound-", i)))
				hears(fmt.Sprint("sound-", i))
			}
		}
	})
}
