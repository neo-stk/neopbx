package gateway

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// desk is a phone at a waiting, with what it hears and what a tunnel takes.
type desk struct {
	t     *testing.T
	w     waiting
	heard []string
	away  bool // the server
}

func sipMessage(t *testing.T, start, callID, cseq string, pad int) *sbc.Message {
	t.Helper()
	m, err := sbc.ParseMessage([]byte(start + "\r\nVia: SIP/2.0/UDP 192.0.2.5:5060;branch=z9hG4bK" + callID + "\r\nFrom: <sip:dev-1@pbx.test>;tag=1\r\n" +
		"To: <sip:x@pbx.test>\r\nCall-ID: " + callID + "\r\nCSeq: " + cseq + "\r\nX-Pad: " + strings.Repeat("x", pad) + "\r\nContent-Length: 0\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

const deskFlow = "192.0.2.5:5060"

func (d *desk) hear(b []byte) {
	line, _, _ := strings.Cut(string(b), "\r\n")
	m, _ := sbc.ParseMessage(b)
	d.heard = append(d.heard, strings.Fields(line)[1]+" "+m.CSeqMethod()+" "+m.CallID())
}

func (d *desk) dial(number, callID, seq string, pad int) bool {
	m := sipMessage(d.t, "INVITE sip:"+number+"@pbx.test SIP/2.0", callID, seq+" INVITE", pad)
	return d.w.note(m, newCall{flow: deskFlow, emergency: numbering.EmergencyAnywhere(sbc.Dialled(m)), invite: m.Bytes(), cancel: sbc.Cancel(m),
		away: sbc.Response(m, 503, "Service Unavailable"), ended: sbc.Response(m, 487, "Request Terminated"), answer: d.hear})
}

func (d *desk) answers(status int, method, callID, seq string) bool {
	return d.w.answered(deskFlow, sipMessage(d.t, fmt.Sprintf("SIP/2.0 %d X", status), callID, seq+" "+method, 0))
}

// tunnel takes up to n messages and returns them in order.
func (d *desk) tunnel(n int) (got []string) {
	d.w.deliver(func(f sbc.Frame) bool {
		if len(got) == n {
			return false
		}
		_, raw, _ := sbc.ParseSIPFrame(f.Body)
		m, _ := sbc.ParseMessage(raw)
		got = append(got, m.Method+" "+m.CallID())
		return true
	}, d.away)
	return got
}

func (d *desk) want(what string, got []string, want ...string) {
	d.t.Helper()
	if !slices.Equal(got, want) {
		d.t.Fatalf("%s: %q, want %q", what, got, want)
	}
}

// Asterisk asks for the password first (401), and the phone sends the INVITE
// again with it: the second one waits, under the same Call-ID.
func TestTheInviteAfterTheChallengeWaits(t *testing.T) {
	d := &desk{t: t}
	d.dial("112", "a", "1", 0)
	d.want("the first", d.tunnel(9), "INVITE a")
	if d.answers(401, "INVITE", "a", "1") {
		t.Fatal("the phone does not get the challenge")
	}
	d.dial("112", "a", "2", 0)
	d.want("the second", d.tunnel(9), "INVITE a")
	d.want("nothing twice", d.tunnel(9))
	d.w.again()
	d.want("a new tunnel gets the second alone", d.tunnel(9), "INVITE a")
	d.w.refuse(false)
	d.want("112 is not refused with the others", d.heard)
	d.w.refuse(true)
	d.want("the phone", d.heard, "503 INVITE a")
	d.want("the server", d.tunnel(9), "CANCEL a")
	if !d.answers(200, "INVITE", "a", "2") || !d.answers(200, "CANCEL", "a", "2") {
		t.Error("a late answer reaches the phone")
	}
	d.w.again()
	d.want("the CANCEL was answered", d.tunnel(9))
}

// A phone that hangs up while its call waits is told so at once, and the call
// comes to no server any more.
func TestAPhoneThatGivesUpWhileItsCallWaits(t *testing.T) {
	d := &desk{t: t}
	cancel := func(callID string) {
		m := sipMessage(t, "CANCEL sip:112@pbx.test SIP/2.0", callID, "1 CANCEL", 0)
		if !d.w.repeated(deskFlow, m, d.hear) && !d.w.cancelled(deskFlow, m, d.hear) {
			t.Fatalf("the CANCEL of %s goes on to the server", callID)
		}
	}
	d.dial("112", "sent", "1", 0)
	d.tunnel(9)
	d.dial("112", "unsent", "1", 0)
	cancel("sent")
	cancel("unsent")
	cancel("sent")
	d.want("the phone", d.heard, "200 CANCEL sent", "487 INVITE sent", "200 CANCEL unsent", "487 INVITE unsent", "200 CANCEL sent")
	d.w.again()
	d.want("the server", d.tunnel(9), "CANCEL sent")
	if m := sipMessage(t, "ACK sip:112@pbx.test SIP/2.0", "sent", "1 ACK", 0); !d.w.repeated(deskFlow, m, d.hear) {
		t.Error("the ACK goes on to the server")
	}
	if m := sipMessage(t, "CANCEL sip:112@pbx.test SIP/2.0", "other", "1 CANCEL", 0); d.w.repeated(deskFlow, m, d.hear) || d.w.cancelled(deskFlow, m, d.hear) {
		t.Error("the CANCEL of a call the server answered does not reach it")
	}
}

// Ordinary calls fill their own room only, by number and by size, and a tunnel
// that takes little gets the emergency calls first and the rest later.
func TestTheWaitingCallsAreBounded(t *testing.T) {
	d := &desk{t: t}
	n := 0
	for ; d.dial("202", fmt.Sprint("o", n), "1", 0); n++ {
	}
	if n != maxWaiting {
		t.Errorf("%d ordinary calls wait", n)
	}
	if !d.dial("112", "sos", "1", 0) {
		t.Fatal("no place for 112 beside many ordinary calls")
	}
	if got := d.tunnel(3); len(got) != 3 || got[0] != "INVITE sos" {
		t.Errorf("a small tunnel gets %q", got)
	}
	if got := d.tunnel(1000); len(got) != n-2 {
		t.Errorf("the next one gets %d of %d", len(got), n-2)
	}

	d = &desk{t: t}
	for n = 0; d.dial("202", fmt.Sprint("o", n), "1", 60000); n++ {
	}
	if n == 0 || n*60000 > maxWaitingBytes {
		t.Errorf("%d calls of 60 KB wait", n)
	}

	// Once they are over, their room is free again
	now := time.Now()
	if gone := d.w.tidy(now.Add(phoneWaits + time.Second)); len(gone) != n || len(d.heard) != n {
		t.Errorf("%d of %d calls are refused once their phones gave up", len(gone), n)
	}
	d.w.tidy(now.Add(2*phoneWaits + 2*time.Second))
	if len(d.w.calls) != 0 || d.w.ordinary != (room{}) {
		t.Errorf("%d calls stay, %+v", len(d.w.calls), d.w.ordinary)
	}
}

// madeLink is a tunnel's link that only ends.
type madeLink struct {
	sbc.Link
	done chan struct{}
}

func made() madeLink { return madeLink{done: make(chan struct{})} }

func (l madeLink) Done() <-chan struct{} { return l.done }
func (l madeLink) Close(string) error {
	if !l.over() {
		close(l.done)
	}
	return nil
}
func (l madeLink) over() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

// Two searches for the server can both succeed. The server keeps the tunnel it
// took last and ends the other, so the gateway goes on with that one, and no
// search is left that would end it later with a new one.
func TestOnlyOneSearchIsLeftWithATunnel(t *testing.T) {
	g := &Gateway{}
	finds := func(l madeLink) *search {
		s := g.start(t.Context(), func(context.Context) (tunnel, bool) { return tunnel{link: l}, true })
		for len(s.found) == 0 {
			time.Sleep(time.Millisecond)
		}
		return s
	}
	for _, last := range []int{0, 1} {
		links := []madeLink{made(), made()}
		looking := finds(links[1])
		links[1-last].Close("") // the server, as it took the other one
		if got := settle(tunnel{link: links[0]}, looking); got.link != sbc.Link(links[last]) || links[last].over() {
			t.Errorf("the gateway goes on with the tunnel the server ended")
		}
	}
	ended := make(chan struct{})
	looking := g.start(t.Context(), func(ctx context.Context) (tunnel, bool) {
		<-ctx.Done()
		close(ended)
		return tunnel{}, false
	})
	l := made()
	if got := settle(tunnel{link: l}, nil, looking); got.link != sbc.Link(l) || l.over() {
		t.Error("the tunnel is gone")
	}
	select {
	case <-ended:
	default:
		t.Error("the search goes on")
	}
}

func (l madeLink) Transport() string          { return "websocket" }
func (l madeLink) Heard() uint64              { return 0 }
func (l madeLink) WriteFrame(sbc.Frame) error { return nil }
func (l madeLink) SendMedia([]byte) error     { return nil }
func (l madeLink) ReadFrame() (sbc.Frame, error) {
	<-l.done
	return sbc.Frame{}, sbc.EndedError{Reason: "replaced"}
}
func (l madeLink) ReadMedia(ctx context.Context) ([]byte, error) {
	select {
	case <-l.done:
	case <-ctx.Done():
	}
	return nil, sbc.EndedError{}
}

// A gateway on a silent WebSocket looks for the server and tries QUIC at the
// same time. When QUIC wins, also as the server's "replaced" is heard first, the
// other search ends and what it found is closed.
func TestTheSearchForTheServerEndsWhenQUICWins(t *testing.T) {
	for _, how := range []string{"QUIC answers", "the server ends the old tunnel first"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			g := &Gateway{Dir: t.TempDir(), LAN: netip.MustParseAddr("127.0.0.1"), Bind: netip.MustParseAddr("127.0.0.1"), NoPnP: true}
			g.lan = newLANSide(g)
			defer g.lan.close()
			old, quic := made(), made()
			looks, lookEnds := make(chan struct{}), make(chan struct{})
			g.look = func(ctx context.Context) (tunnel, bool) {
				close(looks)
				<-ctx.Done()
				close(lookEnds)
				return tunnel{}, false
			}
			g.probe = func(ctx context.Context) (tunnel, bool) {
				<-looks
				if how != "QUIC answers" {
					old.Close("")
					time.Sleep(50 * time.Millisecond)
				}
				return tunnel{link: quic}, true
			}
			port, err := net.ListenPacket("udp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			sipPort := port.LocalAddr().(*net.UDPAddr).Port
			port.Close()
			welcome := fmt.Sprintf(`{"settings":{"sip_port":%d,"provisioning_port":0,"media_ports":"43000-43099"}}`, sipPort)
			next, looking, err := g.session(t.Context(), tunnel{link: old, welcome: []byte(welcome)})
			if err != nil || next.link != sbc.Link(quic) || quic.over() {
				t.Fatalf("the gateway goes on with %v, %v", next.link, err)
			}
			if looking != nil {
				t.Error("a search is handed on beside the tunnel")
			}
			select {
			case <-lookEnds:
			case <-time.After(time.Second):
				t.Error("the search for the server goes on")
			}
		})
	}
}

// A call that is dialled as the tunnel changes over goes into the new one: a
// phone on TCP sends its INVITE only once.
func TestACallGoesIntoTheTunnelThatReplacesTheOld(t *testing.T) {
	g := &Gateway{}
	g.lan = newLANSide(g)
	old, current := &outbox{frames: make(chan sbc.Frame, 1)}, &outbox{frames: make(chan sbc.Frame, 1)}
	g.out = old
	m := sipMessage(t, "INVITE sip:112@pbx.test SIP/2.0", "a", "1 INVITE", 0)
	g.lan.waiting.note(m, newCall{flow: deskFlow, invite: m.Bytes()})
	g.lan.waiting.mu.Lock()
	done := make(chan struct{})
	go func() { defer close(done); g.deliver() }()
	time.Sleep(50 * time.Millisecond)
	g.mu.Lock()
	g.out = current
	g.mu.Unlock()
	g.lan.waiting.mu.Unlock()
	<-done
	if len(old.frames) != 0 || len(current.frames) != 1 {
		t.Errorf("the old tunnel has %d calls, the new one %d", len(old.frames), len(current.frames))
	}
}

// A call the site's own line tries goes to the server as well once that is there, and
// into a silent tunnel after a moment. Whoever answers first has it: the server with
// its first word, but not with a refusal, since the line may still take the call.
func TestACallAtTheLineGoesToTheServerToo(t *testing.T) {
	d := &desk{t: t, away: true}
	var gaveUp []bool
	tries := map[string]*lineTry{}
	begin := func(callID string) {
		m := sipMessage(t, "INVITE sip:112@pbx.test SIP/2.0", callID, "1 INVITE", 0)
		d.w.note(m, newCall{flow: deskFlow, emergency: true, number: "112", raw: m.Bytes(), invite: m.Bytes(), cancel: sbc.Cancel(m),
			away: sbc.Response(m, 503, "Service Unavailable"), answer: d.hear})
		for key := range d.w.divert(true) {
			tries[callID] = &lineTry{giveUp: func(server bool) { gaveUp = append(gaveUp, server) }, moves: func(string, []byte) {}}
			d.w.tries(key, tries[callID])
		}
	}
	begin("a")
	d.want("a server that is away", d.tunnel(9))
	d.away = false
	d.want("one that is back", d.tunnel(9), "INVITE a")
	if !d.answers(503, "INVITE", "a", "1") || len(gaveUp) != 0 {
		t.Error("a refusal of the server ends the line's try")
	}
	d.w.untried(tries["a"], false)
	d.want("the server again, as the line failed", d.tunnel(9), "INVITE a")
	if d.answers(503, "INVITE", "a", "1") {
		t.Error("the phone does not hear the last refusal")
	}

	begin("b")
	d.away = true
	d.w.mu.Lock()
	d.w.calls[deskFlow+"|b|1"].at = time.Now().Add(-lineAlone)
	d.w.mu.Unlock()
	d.want("a silent tunnel after a moment", d.tunnel(9), "INVITE b")
	if d.answers(100, "INVITE", "b", "1") || !slices.Equal(gaveUp, []bool{true}) {
		t.Errorf("the server's first word leaves the line at it: %v", gaveUp)
	}
	begin("c")
	own := 0
	if d.w.taken(tries["c"], func() { own++ }) == nil || own != 1 || !d.w.ofLine(deskFlow, sipMessage(t, "CANCEL sip:112@pbx.test SIP/2.0", "c", "1 CANCEL", 0)) {
		t.Error("the line does not have the call it took")
	}
}

// Two tries of a phone at the same call, each waiting for its next INVITE: the newer one
// replaces the older one, which does not wait on.
func TestATryThatIsReplacedDoesNotWait(t *testing.T) {
	var w waiting
	gaveUp := make(chan string, 2)
	try := func(name string) *lineTry {
		return &lineTry{giveUp: func(bool) { gaveUp <- name }, moves: func(string, []byte) {}}
	}
	first, second := try("first"), try("second")
	challenged := func(l *lineTry) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.challenged("192.168.1.20|sos", l, "112", 1)
	}
	challenged(first)
	over := make(chan *waitingCall)
	go func() { over <- w.taken(first, func() {}) }()
	challenged(second)
	select {
	case c := <-over:
		if c != nil {
			t.Error("the try that was replaced has the call")
		}
	case <-time.After(phoneCallsAgain / 2):
		t.Fatal("the try that was replaced waits on")
	}
	if name := <-gaveUp; name != "first" {
		t.Errorf("the %s try ends", name)
	}
}

// Only the phone's next INVITE for the same number moves a try at the line. One for
// another number under the same Call-ID is a call of its own.
func TestAnotherNumberDoesNotMoveTheTry(t *testing.T) {
	d := &desk{t: t}
	invite := func(number, cseq string) {
		m := sipMessage(t, "INVITE sip:"+number+"@pbx.test SIP/2.0", "sos", cseq+" INVITE", 0)
		d.w.note(m, newCall{flow: deskFlow, emergency: true, number: number, raw: m.Bytes(), invite: m.Bytes(), cancel: sbc.Cancel(m),
			away: sbc.Response(m, 503, "Service Unavailable"), answer: d.hear})
	}
	moved := 0
	invite("112", "1")
	for key := range d.w.divert(true) {
		d.w.tries(key, &lineTry{giveUp: func(bool) {}, moves: func(string, []byte) { moved++ }})
	}
	d.want("the first call", d.tunnel(9), "INVITE sos")
	d.answers(401, "INVITE", "sos", "1")
	if invite("110", "2"); moved != 0 {
		t.Error("a call to another number moves the try")
	}
	if invite("112", "3"); moved != 1 {
		t.Error("the call to the same number does not move the try")
	}
}
