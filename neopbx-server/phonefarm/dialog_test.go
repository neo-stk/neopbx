package phonefarm_test

import (
	"context"
	"fmt"
	"net"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emiago/sipgo/sip"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// natPeer is a far side built from plain UDP sockets that sends from one
// address and names another one in its Contact, as a PBX or proxy behind
// NAT can. The farm's own phones always send from their Contact, so
// they cannot play this part.
type natPeer struct {
	t     *testing.T
	front net.PacketConn // gets the INVITE and sends everything the peer sends
	back  net.PacketConn // the Contact: gets every request inside the call
	rtp   net.PacketConn // the address in the SDP; nobody reads it
	// agreeTimer is the Session-Expires header of its answers.
	agreeTimer string
	// reliable is the RSeq of its answers; set, it asks for a PRACK.
	reliable string
}

func newNATPeer(t *testing.T) *natPeer {
	t.Helper()
	p := &natPeer{t: t}
	for _, c := range []*net.PacketConn{&p.front, &p.back, &p.rtp} {
		conn, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		*c = conn
	}
	return p
}

func port(c net.PacketConn) int { return c.LocalAddr().(*net.UDPAddr).Port }

// read waits for the next request with the method on conn, skips anything
// else, and returns the request with the address it came from.
func (p *natPeer) read(conn net.PacketConn, method sip.RequestMethod) (*sip.Request, string) {
	p.t.Helper()
	buf := make([]byte, 65535)
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		p.t.Fatal(err)
	}
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			p.t.Fatalf("the peer got no %s on %s: %v", method, conn.LocalAddr(), err)
		}
		// The phone's audio comes to the same socket when it follows the
		// peer's (SymmetricRTP): a packet of version 2, never SIP.
		if n > 0 && buf[0]>>6 == 2 {
			continue
		}
		msg, err := sip.ParseMessage(append([]byte(nil), buf[:n]...))
		if err != nil {
			p.t.Fatalf("the peer cannot parse what it got: %v", err)
		}
		if req, ok := msg.(*sip.Request); ok && req.Method == method {
			return req, from.String()
		}
	}
}

func (p *natPeer) send(conn net.PacketConn, msg sip.Message, to string) {
	p.t.Helper()
	addr, err := net.ResolveUDPAddr("udp", to)
	if err != nil {
		p.t.Fatal(err)
	}
	if _, err := conn.WriteTo([]byte(msg.String()), addr); err != nil {
		p.t.Fatal(err)
	}
}

func (p *natPeer) contact() *sip.ContactHeader {
	return &sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: "peer", Host: "127.0.0.1", Port: port(p.back)}}
}

// answer sends a response to req from conn back to the address it came
// from, with the back socket as Contact and sdp as body when it is set.
func (p *natPeer) answer(conn net.PacketConn, req *sip.Request, from string, code int, reason, sdp string) {
	p.t.Helper()
	var body []byte
	if sdp != "" {
		body = []byte(sdp)
	}
	res := sip.NewResponseFromRequest(req, code, reason, body)
	if !res.To().Params.Has("tag") {
		res.To().Params.Add("tag", "peer")
	}
	res.AppendHeader(p.contact())
	if sdp != "" {
		res.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	}
	if p.reliable != "" {
		res.AppendHeader(sip.NewHeader("Require", "100rel"))
		res.AppendHeader(sip.NewHeader("RSeq", p.reliable))
	}
	if p.agreeTimer != "" {
		res.AppendHeader(sip.NewHeader("Session-Expires", p.agreeTimer))
	}
	p.send(conn, res, from)
}

// rtpFrom sends the phone that sent the INVITE a second of RTP from conn, as
// a NAT makes it, and tells whether the phone's RTP came back to conn.
func (p *natPeer) rtpFrom(conn net.PacketConn, invite *sip.Request) bool {
	p.t.Helper()
	var to int
	for _, line := range strings.Split(string(invite.Body()), "\n") {
		if _, err := fmt.Sscanf(line, "m=audio %d ", &to); err == nil {
			break
		}
	}
	pkt := make([]byte, 12+160)
	pkt[0], pkt[11] = 0x80, 1
	buf := make([]byte, 2048)
	for i := range 50 {
		pkt[3], pkt[7] = byte(i), byte(i)
		if _, err := conn.WriteTo(pkt, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: to}); err != nil {
			p.t.Fatal(err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				break
			}
			if n == 172 && buf[0] == 0x80 && from.(*net.UDPAddr).Port == to {
				return true
			}
		}
	}
	return false
}

func (p *natPeer) sdp(dir string) string {
	return fmt.Sprintf("v=0\r\no=peer 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\n"+
		"m=audio %d RTP/AVP 0 101\r\na=rtpmap:0 PCMU/8000\r\na=rtpmap:101 telephone-event/8000\r\na=%s\r\n", port(p.rtp), dir)
}

// TestRequestsInCallLeaveFromPhoneSocket checks that a UDP phone sends each
// request inside a call (re-INVITE and its ACK, REFER, NOTIFY, BYE) from its
// own SIP socket, also to a far side whose Contact is not the address it
// answered from. From any other socket the request would carry a source
// port that is not the phone's Contact, and replies might not reach the
// phone.
func TestRequestsInCallLeaveFromPhoneSocket(t *testing.T) {
	t.Parallel()
	f := phonefarm.New(t)
	ctx := f.Context()
	alice := f.Phone("alice", phonefarm.Configure(func(c *phonefarm.Config) { c.KeepCallAfterTransfer = true }))
	peer := newNATPeer(t)

	out, err := alice.Dial(ctx, "peer@"+peer.front.LocalAddr().String())
	must(t, err)
	invite, from := peer.read(peer.front, sip.INVITE)
	if from != alice.Addr() {
		t.Fatalf("INVITE came from %s, want %s", from, alice.Addr())
	}
	peer.answer(peer.front, invite, from, 200, "OK", peer.sdp("sendrecv"))
	must(t, out.WaitAnswered(ctx))

	// inCall reads the next request of the method on the back socket and
	// checks where it came from.
	inCall := func(method sip.RequestMethod) (*sip.Request, string) {
		t.Helper()
		req, from := peer.read(peer.back, method)
		if from != alice.Addr() {
			t.Errorf("%s inside the call came from %s, want alice's SIP socket %s", method, from, alice.Addr())
		}
		return req, from
	}

	inCall(sip.ACK)

	held := make(chan error, 1)
	go func() { held <- out.Hold(ctx) }()
	reinvite, from := inCall(sip.INVITE)
	peer.answer(peer.front, reinvite, from, 200, "OK", peer.sdp("recvonly"))
	inCall(sip.ACK)
	must(t, <-held)

	referred := make(chan error, 1)
	go func() { referred <- out.Transfer(ctx, "sip:carol@127.0.0.1:9") }()
	refer, from := inCall(sip.REFER)
	peer.answer(peer.front, refer, from, 202, "Accepted", "")
	must(t, <-referred)

	// The peer transfers alice to its own front socket and refuses the
	// new call there; alice reports both steps with NOTIFY. The REFER
	// leaves from the front socket too: the back socket never sends, so
	// alice's sipgo never learns a socket for its address, and each request
	// to it shows whether the phone chose its own socket.
	tag, _ := invite.From().Params.Get("tag")
	req := sip.NewRequest(sip.REFER, sip.Uri{Scheme: "sip", User: "alice", Host: "127.0.0.1", Port: phonePort(t, alice)})
	req.AppendHeader(sip.NewHeader("Via", fmt.Sprintf("SIP/2.0/UDP 127.0.0.1:%d;branch=z9hG4bKpeerrefer;rport", port(peer.front))))
	fromH := &sip.FromHeader{Address: sip.Uri{Scheme: "sip", User: "peer", Host: "127.0.0.1"}, Params: sip.NewParams()}
	fromH.Params.Add("tag", "peer")
	toH := &sip.ToHeader{Address: invite.From().Address, Params: sip.NewParams()}
	toH.Params.Add("tag", tag)
	req.AppendHeader(fromH)
	req.AppendHeader(toH)
	callID := sip.CallIDHeader(invite.CallID().Value())
	req.AppendHeader(&callID)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: 1, MethodName: sip.REFER})
	req.AppendHeader(peer.contact())
	req.AppendHeader(sip.NewHeader("Refer-To", "<sip:peer@"+peer.front.LocalAddr().String()+">"))
	req.SetBody(nil)
	peer.send(peer.front, req, alice.Addr())
	notified := func(want string) {
		t.Helper()
		notify, from := inCall(sip.NOTIFY)
		if !strings.Contains(string(notify.Body()), " "+want+" ") {
			t.Errorf("NOTIFY reports %q, want %s", notify.Body(), want)
		}
		peer.answer(peer.front, notify, from, 200, "OK", "")
	}
	notified("100")
	followed, src := peer.read(peer.front, sip.INVITE)
	peer.answer(peer.front, followed, src, 486, "Busy Here", "")
	notified("486")

	hungUp := make(chan error, 1)
	go func() { hungUp <- out.Hangup(ctx) }()
	bye, from := inCall(sip.BYE)
	peer.answer(peer.front, bye, from, 200, "OK", "")
	must(t, <-hungUp)
}

func phonePort(t *testing.T, p *phonefarm.Phone) int {
	t.Helper()
	_, ps, err := net.SplitHostPort(p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(ps)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// invite sends a new INVITE with an SDP offer from the front socket to the
// phone at addr.
func (p *natPeer) invite(addr string) {
	p.t.Helper()
	host, ps, err := net.SplitHostPort(addr)
	if err != nil {
		p.t.Fatal(err)
	}
	n, _ := strconv.Atoi(ps)
	req := sip.NewRequest(sip.INVITE, sip.Uri{Scheme: "sip", User: "callee", Host: host, Port: n})
	req.AppendHeader(sip.NewHeader("Via", fmt.Sprintf("SIP/2.0/UDP 127.0.0.1:%d;branch=z9hG4bKpeerinvite;rport", port(p.front))))
	from := &sip.FromHeader{Address: sip.Uri{Scheme: "sip", User: "peer", Host: "127.0.0.1"}, Params: sip.NewParams()}
	from.Params.Add("tag", "peer")
	req.AppendHeader(from)
	req.AppendHeader(&sip.ToHeader{Address: sip.Uri{Scheme: "sip", User: "callee", Host: host}})
	callID := sip.CallIDHeader("peer-call")
	req.AppendHeader(&callID)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: 1, MethodName: sip.INVITE})
	req.AppendHeader(p.contact())
	req.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	req.SetBody([]byte(p.sdp("sendrecv")))
	p.send(p.front, req, addr)
}

// TestAnswerWithoutAckLeavesNothing checks that a phone whose answer was
// never confirmed stops sending it when it closes: Answer gives up when its
// context ends, but sipgo keeps repeating the 200 OK until the ACK comes,
// and that must not outlive the phone.
func TestAnswerWithoutAckLeavesNothing(t *testing.T) {
	bob, err := phonefarm.NewPhone(phonefarm.Config{User: "bob"})
	must(t, err)
	t.Cleanup(func() { bob.Close() })
	peer := newNATPeer(t)
	peer.invite(bob.Addr())
	in, err := bob.WaitCall(t.Context())
	must(t, err)

	// The context outlasts sipgo's first repetition of the 200 OK, so the
	// next one is seconds away when the phone closes.
	ctx, cancel := context.WithTimeout(t.Context(), 700*time.Millisecond)
	defer cancel()
	if err := in.Answer(ctx); err == nil {
		t.Fatal("an answer without ACK succeeded")
	}
	must(t, bob.Close())

	// Close waits for the goroutine that sends the answer. It may still be
	// on its way out for a moment after it told Close it was done; without
	// the wait it stays for the seconds until sipgo's next repetition.
	deadline := time.Now().Add(time.Second)
	for {
		g := answerGoroutine()
		if g == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the answer still runs after the phone closed:\n%s", g)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func answerGoroutine() string {
	buf := make([]byte, 1<<20)
	stacks := string(buf[:runtime.Stack(buf, true)])
	for _, g := range strings.Split(stacks, "\n\n") {
		if strings.Contains(g, "phonefarm.(*Call).Answer") {
			return g
		}
	}
	return ""
}
