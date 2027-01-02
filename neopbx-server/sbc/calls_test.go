package sbc

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"
)

// office is both ends of a tunnel. Its test passes the messages of phones
// and of Asterisk through them and says what the other side got.
type office struct {
	t       *testing.T
	gw, srv *Media
}

func newOffice(t *testing.T, ports string) *office {
	t.Helper()
	lo := netip.MustParseAddr("127.0.0.1")
	from, to, err := ParsePortRange(ports)
	if err != nil {
		t.Fatal(err)
	}
	emergency := func(n string) bool { return n == "112" }
	o := &office{t: t,
		gw:  &Media{Phones: true, Bind: lo, PortLo: from, PortHi: to, Emergency: emergency},
		srv: &Media{Bind: lo, Target: lo, Max: 2048, Emergency: emergency}}
	o.gw.Send = func(d []byte) { o.srv.Deliver(d) }
	o.srv.Send = func(d []byte) { o.gw.Deliver(d) }
	t.Cleanup(func() { o.gw.Close(); o.srv.Close() })
	return o
}

func (o *office) parse(raw string) *Message {
	o.t.Helper()
	m, err := ParseMessage([]byte(raw))
	if err != nil {
		o.t.Fatal(err)
	}
	return m
}

// phone passes a phone's message on and returns it as Asterisk gets it.
func (o *office) phone(flow, raw string) *Message {
	o.t.Helper()
	m := o.parse(raw)
	o.gw.Learn(flow, m)
	o.srv.Rewrite(flow, m)
	return m
}

// asterisk passes a message of Asterisk on and returns it as the phone
// gets it.
func (o *office) asterisk(flow, raw string) *Message {
	o.t.Helper()
	m := o.parse(raw)
	o.srv.Learn(flow, m)
	o.gw.Rewrite(flow, m)
	return m
}

func (o *office) open(what string, gw, srv int) {
	o.t.Helper()
	if o.gw.Sessions() != gw || o.srv.Sessions() != srv {
		o.t.Fatalf("%s: %d sessions at the gateway and %d at the server, want %d and %d",
			what, o.gw.Sessions(), o.srv.Sessions(), gw, srv)
	}
}

func request(method, user, number, call string, seq int, body string) string {
	return withBody(fmt.Sprintf("%s sip:%s@pbx SIP/2.0\r\nFrom: <sip:%s@pbx>;tag=1\r\nTo: <sip:%s@pbx>\r\nCall-ID: %s\r\nCSeq: %d %s\r\n",
		method, number, user, number, call, seq, method), body)
}

func answer(status int, call string, seq int, method, body string) string {
	return withBody(fmt.Sprintf("SIP/2.0 %d X\r\nFrom: <sip:a@pbx>;tag=1\r\nTo: <sip:b@pbx>;tag=2\r\nCall-ID: %s\r\nCSeq: %d %s\r\n",
		status, call, seq, method), body)
}

func withBody(head, body string) string {
	if body != "" {
		head += "Content-Type: application/sdp\r\n"
	}
	return head + fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
}

// offer is an SDP with a line per port.
func offer(ports ...int) string {
	b := "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\n"
	for _, p := range ports {
		b += fmt.Sprintf("m=audio %d RTP/AVP 0\r\n", p)
	}
	return b
}

func many(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = 4000 + 2*i
	}
	return out
}

func callKey(id string) [sha256.Size]byte { return sha256.Sum256([]byte(id)) }

func portOf(m *Message) int { return MediaLines(m.Body)[0].Port }

func flowOf(i int) string { return fmt.Sprintf("10.%d.%d.%d:5060", i>>16&255, i>>8&255, i&255) }

// hears sends a packet from one socket to a port and expects it at the
// other.
func hears(t *testing.T, what string, from *net.UDPConn, port int, to *net.UDPConn) {
	t.Helper()
	if _, err := from.WriteToUDP([]byte(what), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}); err != nil {
		t.Fatal(err)
	}
	if got, _ := recv(t, to); got != what {
		t.Fatalf("%s: got %q", what, got)
	}
}

func TestOnlyACallOpensPorts(t *testing.T) {
	o := newOffice(t, "23000-23099")
	for _, method := range []string{"OPTIONS", "MESSAGE", "INFO", "REGISTER", "SUBSCRIBE", "NOTIFY", "REFER", "PUBLISH", "ACK", "PRACK", "UPDATE", "BYE", "CANCEL"} {
		o.phone("127.0.0.1:5060", request(method, "dev-1", "203", "p-"+method, 1, offer(4000)))
		o.phone("127.0.0.1:5060", answer(200, "pa-"+method, 1, method, offer(4000)))
		o.asterisk("127.0.0.1:5060", request(method, "203", "dev-1", "a-"+method, 1, offer(4000)))
		o.asterisk("127.0.0.1:5060", answer(200, "aa-"+method, 1, method, offer(4000)))
		o.open(method+" without a call", 0, 0)
	}
	o.phone("127.0.0.1:5060", answer(200, "none", 1, "INVITE", offer(4000)))
	o.asterisk("127.0.0.1:5060", answer(183, "none", 1, "INVITE", offer(4000)))
	o.open("an answer without a call", 0, 0)

	// Inside a call the ones that carry an offer or an answer do
	o.phone("127.0.0.1:5060", request("INVITE", "dev-1", "203", "c", 1, ""))
	o.asterisk("127.0.0.1:5060", answer(183, "c", 1, "INVITE", offer(4000)))
	o.open("Asterisk's offer", 1, 1)
	o.phone("127.0.0.1:5060", request("PRACK", "dev-1", "203", "c", 2, offer(4000, 4002)))
	o.open("a second line in PRACK", 2, 2)
	o.asterisk("127.0.0.1:5060", request("UPDATE", "203", "dev-1", "c", 1, offer(4000, 4002, 4004)))
	o.open("a third line in UPDATE", 3, 3)
	o.phone("127.0.0.1:5060", request("INFO", "dev-1", "203", "c", 3, offer(many(8)...)))
	o.open("INFO in a call", 3, 3)
	o.phone("127.0.0.1:5060", request("INVITE", "dev-1", "203", "c", 4, offer(many(20)...)))
	o.open("twenty lines in a call", 8, 8)
	o.phone("127.0.0.1:5060", request("BYE", "dev-1", "203", "c", 5, ""))
	o.open("after the call", 0, 0)
}

// Asterisk asks for the password first: the ports of the first INVITE are
// free again, the second one gets its own, and the 401 to a repeated first
// one that comes after it changes nothing.
func TestAPhoneAskedForItsPasswordGetsItsAudio(t *testing.T) {
	o := newOffice(t, "23100-23199")
	phone, ast := udp(t), udp(t)
	at := "127.0.0.1:5060"
	for _, status := range []int{401, 407, 403, 404, 486, 488, 503, 603} {
		o.phone(at, request("INVITE", "dev-1", "203", "refused", 1, offer(port(phone))))
		o.open("before an answer", 0, 1)
		o.asterisk(at, answer(status, "refused", 1, "INVITE", ""))
		o.open(fmt.Sprintf("after %d", status), 0, 0)
	}
	o.phone(at, request("INVITE", "dev-1", "203", "c", 1, offer(port(phone))))
	o.asterisk(at, answer(401, "c", 1, "INVITE", ""))
	inv := o.phone(at, request("INVITE", "dev-1", "203", "c", 2, offer(port(phone))))
	o.asterisk(at, answer(401, "c", 1, "INVITE", ""))
	o.asterisk(at, answer(100, "c", 2, "INVITE", ""))
	o.open("once Asterisk took the call", 1, 1)

	// Sound before the answer: the announcement comes with 183, the phone
	// keeps its port when somebody answers
	ringing := o.asterisk(at, answer(183, "c", 2, "INVITE", offer(port(ast))))
	hears(t, "an announcement", ast, portOf(inv), phone)
	hears(t, "a tone to it", phone, portOf(ringing), ast)
	taken := o.asterisk(at, answer(200, "c", 2, "INVITE", offer(port(ast))))
	if portOf(taken) != portOf(ringing) {
		t.Fatalf("the port moved from %d to %d", portOf(ringing), portOf(taken))
	}
	hears(t, "hello", ast, portOf(inv), phone)
	hears(t, "hello to you", phone, portOf(taken), ast)
}

// The first packet of Asterisk's audio finds its way however the call was
// taken: right after 100 it goes to the phone, and an answer needs no
// provisional one before it.
func TestTheFirstPacketsAreHeard(t *testing.T) {
	o := newOffice(t, "23200-23299")
	phone, ast := udp(t), udp(t)
	at := "127.0.0.1:5060"
	inv := o.phone(at, request("INVITE", "dev-1", "112", "trying", 1, offer(port(phone))))
	o.asterisk(at, answer(100, "trying", 1, "INVITE", ""))
	// The server's end knows Asterisk's port, the phone's SDP is still on
	// its way through the tunnel
	o.srv.Learn(at, o.parse(answer(200, "trying", 1, "INVITE", offer(port(ast)))))
	hears(t, "ahead of the answer", ast, portOf(inv), phone)

	inv = o.phone(at, request("INVITE", "dev-1", "112", "at once", 1, offer(port(phone))))
	ok := o.asterisk(at, answer(200, "at once", 1, "INVITE", offer(port(ast))))
	hears(t, "at once", ast, portOf(inv), phone)
	hears(t, "at once back", phone, portOf(ok), ast)

	// Asterisk calls the phone, whose sound overtakes its answer in the
	// tunnel
	in := o.asterisk(at, request("INVITE", "203", "dev-1", "in", 1, offer(port(ast))))
	o.gw.Learn(at, o.parse(answer(200, "in", 1, "INVITE", offer(port(phone)))))
	hears(t, "ahead of the phone's answer", phone, portOf(in), ast)
}

// Calls that wait for Asterisk hold no port at the gateway and a limited
// number at the server's end. The other calls go on beside them.
func TestCallsThatWaitLeaveThePortsToTheOthers(t *testing.T) {
	o := newOffice(t, "23300-23319")
	phone, ast := udp(t), udp(t)
	at := "127.0.0.1:5060"
	waiting := func(from, to int, number string) {
		for i := from; i < to; i++ {
			o.phone(flowOf(i), request("INVITE", fmt.Sprintf("dev-%d", i%50), number, fmt.Sprintf("%s-%d", number, i), 1, offer(many(12)...)))
		}
	}
	up := o.phone(at, request("INVITE", "dev-1", "203", "up", 1, offer(port(phone))))
	upOK := o.asterisk(at, answer(200, "up", 1, "INVITE", offer(port(ast))))
	inv := o.phone(at, request("INVITE", "dev-1", "203", "c", 1, offer(port(phone))))
	urgent := o.phone(at, request("INVITE", "dev-1", "112", "e", 1, offer(port(phone))))
	early := o.srv.calls[callKey("e")].lines[0].rtp
	waiting(0, 300, "203")
	o.open("calls that wait", 1, 1+1+maxEarly)
	if o.srv.calls[callKey("e")].lines[0].rtp != early {
		t.Fatal("an emergency call gave way to other calls")
	}
	waiting(300, 350, "112")
	o.open("emergency calls that wait", 1, 1+2*maxEarly)

	for _, c := range []struct {
		id  string
		inv *Message
	}{{"c", inv}, {"e", urgent}} {
		o.asterisk(at, answer(100, c.id, 1, "INVITE", ""))
		ok := o.asterisk(at, answer(200, c.id, 1, "INVITE", offer(port(ast))))
		hears(t, "to "+c.id, ast, portOf(c.inv), phone)
		hears(t, "from "+c.id, phone, portOf(ok), ast)
	}
	hears(t, "to the call that is up", ast, portOf(up), phone)
	hears(t, "from the call that is up", phone, portOf(upOK), ast)

	// More than a gateway remembers, except the emergency call
	o.phone(at, request("INVITE", "dev-1", "112", "e2", 1, offer(port(phone))))
	for i := range maxWaiting + 10 {
		o.gw.Learn(flowOf(i), o.parse(request("INVITE", "x", "203", fmt.Sprint("more-", i), 1, offer(4000))))
	}
	if n := o.gw.ordinary.calls.Len(); n != maxWaiting || o.gw.calls[callKey("e2")] == nil {
		t.Fatalf("%d calls wait, the emergency call among them: %t", n, o.gw.calls[callKey("e2")] != nil)
	}

	now := time.Now()
	o.gw.Sweep(now.Add(unanswered + time.Second))
	o.srv.Sweep(now.Add(unanswered + time.Second))
	o.open("after the time SIP gives an INVITE", 3, 3)
}

// A call Asterisk takes has the port Asterisk was told, also when others
// that wait came to sit on it or beside it.
func TestACallAsteriskTakesHasItsPort(t *testing.T) {
	o := newOffice(t, "23860-23879")
	phone, ast := udp(t), udp(t)
	at := "127.0.0.1:5060"
	for i, beside := range []int{0, 1, -1} {
		id := fmt.Sprint("c", i)
		inv := o.phone(at, request("INVITE", "dev-1", "112", id, 1, offer(port(phone))))
		for j := range maxEarly {
			o.phone(flowOf(j), request("INVITE", "dev-2", "112", fmt.Sprint(id, "-", j), 1, offer(4000)))
		}
		if o.srv.calls[callKey(id)].lines[0].rtp != nil {
			t.Fatal("the call still has its port")
		}
		other := o.srv.calls[callKey(fmt.Sprint(id, "-", maxEarly-1))].lines[0]
		for _, s := range o.srv.sessions {
			if s.port%2 == 1 {
				t.Fatalf("audio on the odd port %d", s.port)
			}
			if s.early != nil {
				o.srv.shut(s)
			}
		}
		if other.port = portOf(inv) + beside; !o.srv.open(other) || other.port != portOf(inv)+beside {
			t.Fatal("the other call did not get the port")
		}
		ok := o.asterisk(at, answer(200, id, 1, "INVITE", offer(port(ast))))
		hears(t, "from Asterisk first", ast, portOf(inv), phone)
		hears(t, "and back", phone, portOf(ok), ast)
	}
}

func TestARingingCallKeepsItsPortForMinutes(t *testing.T) {
	o := newOffice(t, "23400-23499")
	phone, ast := udp(t), udp(t)
	at := "127.0.0.1:5060"
	sweep := func(in time.Duration) {
		o.gw.Sweep(time.Now().Add(in))
		o.srv.Sweep(time.Now().Add(in))
	}
	inv := o.phone(at, request("INVITE", "dev-1", "203", "c", 1, offer(port(phone))))
	o.asterisk(at, answer(180, "c", 1, "INVITE", ""))
	sweep(4 * time.Minute)
	o.open("ringing for four minutes", 1, 1)
	// Longer without a packet closes the sockets; Asterisk keeps sending
	// where the INVITE said
	sweep(6 * time.Minute)
	o.open("ringing for six minutes", 0, 0)
	ok := o.asterisk(at, answer(200, "c", 1, "INVITE", offer(port(ast))))
	hears(t, "answered at last", ast, portOf(inv), phone)
	hears(t, "answered at last, back", phone, portOf(ok), ast)

	// The same on hold, taken back with a new INVITE or an UPDATE
	for i, method := range []string{"INVITE", "UPDATE"} {
		sweep(6 * time.Minute)
		o.open("on hold", 0, 0)
		again := o.phone(at, request(method, "dev-1", "203", "c", 2+i, offer(port(phone))))
		ok = o.asterisk(at, answer(200, "c", 2+i, method, offer(port(ast))))
		if portOf(again) != portOf(inv) {
			t.Fatalf("%s: Asterisk's port moved from %d to %d", method, portOf(inv), portOf(again))
		}
		hears(t, "back from hold", ast, portOf(again), phone)
		hears(t, "back from hold, too", phone, portOf(ok), ast)
	}

	// A call the phone never answers is over when SIP gives up
	o.asterisk(at, request("INVITE", "203", "dev-1", "off", 1, offer(port(ast))))
	o.open("a phone that is off", 2, 2)
	sweep(unanswered + time.Second)
	o.open("a phone that is off, later", 1, 1)
}

func TestAChangeInACallThatFailsKeepsItsAudio(t *testing.T) {
	o := newOffice(t, "23500-23599")
	phone, ast := udp(t), udp(t)
	at := "127.0.0.1:5060"
	inv := o.phone(at, request("INVITE", "dev-1", "203", "c", 1, offer(port(phone))))
	ok := o.asterisk(at, answer(200, "c", 1, "INVITE", offer(port(ast))))
	o.phone(at, request("INVITE", "dev-1", "203", "c", 2, offer(port(phone), 4002)))
	o.asterisk(at, answer(401, "c", 2, "INVITE", ""))
	o.phone(at, request("INVITE", "dev-1", "203", "c", 3, offer(port(phone), 4002)))
	o.phone(at, request("CANCEL", "dev-1", "203", "c", 3, ""))
	o.asterisk(at, answer(487, "c", 3, "INVITE", ""))
	o.asterisk(at, request("INVITE", "203", "dev-1", "c", 1, offer(port(ast))))
	o.phone(at, answer(491, "c", 1, "INVITE", ""))
	hears(t, "still there", ast, portOf(inv), phone)
	hears(t, "still here", phone, portOf(ok), ast)

	// The same in a call that Asterisk started, refused by the phone
	in := o.asterisk(at, request("INVITE", "203", "dev-1", "in", 1, offer(port(ast))))
	o.phone(at, answer(200, "in", 1, "INVITE", offer(port(phone))))
	o.asterisk(at, request("INVITE", "203", "dev-1", "in", 2, offer(port(ast))))
	o.phone(at, answer(488, "in", 2, "INVITE", ""))
	hears(t, "still there, too", phone, portOf(in), ast)
	o.asterisk(at, request("BYE", "203", "dev-1", "in", 3, ""))

	// Before an answer CANCEL ends a call
	o.phone(at, request("INVITE", "dev-1", "203", "d", 1, offer(4000)))
	o.asterisk(at, answer(180, "d", 1, "INVITE", ""))
	o.phone(at, request("CANCEL", "dev-1", "203", "d", 1, ""))
	o.open("after CANCEL", 2, 2) // the first call and its second line
}

// Each session has packets of its own on their way to its phone.
func TestEachSessionSendsItsOwnPackets(t *testing.T) {
	o := newOffice(t, "23820-23839")
	phone, ast := udp(t), udp(t)
	at := "127.0.0.1:5060"
	for _, id := range []string{"slow", "there"} {
		o.phone(at, request("INVITE", "dev-1", "203", id, 1, offer(port(phone))))
		o.asterisk(at, answer(200, id, 1, "INVITE", offer(port(ast))))
	}
	slow := o.gw.calls[callKey("slow")].lines[0]
	slow.mu.Lock()
	slow.out = make(chan outgoing, maxOut) // nobody writes them
	slow.mu.Unlock()
	for range 3 * maxOut {
		o.gw.Deliver(Datagram(slow.id, false, []byte("later")))
	}
	o.gw.Deliver(Datagram(SessionID("there", 0), false, []byte("sound")))
	if got, _ := recv(t, phone); got != "sound" {
		t.Fatalf("the other phone heard %q", got)
	}
}

// With every port in use, a caller that holds more than its share gives one
// to the others, a ringing call before one that is up.
func TestPortsAreSharedWhenAllAreInUse(t *testing.T) {
	o := newOffice(t, "23600-23679") // 40 calls
	at, base := "127.0.0.1:5060", "10.9.9.9:5060"
	take := func(flow, user, number, id string, status int) *Message {
		o.phone(flow, request("INVITE", user, number, id, 1, offer(4000)))
		return o.asterisk(flow, answer(status, id, 1, "INVITE", offer(4000)))
	}
	has := func(id string) bool { return o.gw.calls[callKey(id)].lines[0].rtp != nil }
	for i := range 45 {
		// The ports count for the user, wherever it calls from
		status := 200
		if i == 20 {
			status = 183
		}
		m := take(flowOf(i), "dev-9", "203", fmt.Sprint("many-", i), status)
		if i < 40 != (portOf(m) != discardPort) {
			t.Fatalf("call %d got port %d", i, portOf(m))
		}
	}
	if m := take(at, "dev-1", "203", "c", 200); portOf(m) == discardPort {
		t.Fatal("the other phone got no port")
	}
	if has("many-20") || !has("many-39") {
		t.Fatal("a call that is up gave way before one that rings")
	}
	// The base station's own ringing phones count for its address
	if m := o.asterisk(base, request("INVITE", "203", "dev-2", "in", 1, offer(4000))); portOf(m) == discardPort {
		t.Fatal("a call to a phone got no port")
	}
	if has("many-39") || !has("c") {
		t.Fatal("the wrong call gave way")
	}
	// A call to a phone that stays silent is the first to go
	o.gw.calls[callKey("in")].began = time.Now().Add(-silent - time.Second)
	if m := take(at, "dev-3", "203", "d", 200); portOf(m) == discardPort || has("in") || !has("many-38") {
		t.Fatal("the phone that never answered kept its port")
	}
}

// A call counts for the user and the number of the INVITE Asterisk took.
func TestACallCountsForTheInviteAsteriskTook(t *testing.T) {
	type step func(o *office, flow, id, other string)
	taken := func(seq int) step {
		return func(o *office, flow, id, _ string) {
			o.phone(flow, request("INVITE", "dev-5", "203", id, seq, offer(4000)))
		}
	}
	another := func(seq int) step {
		return func(o *office, flow, id, other string) {
			o.phone(flow, request("INVITE", other, "112", id, seq, offer(4000)))
		}
	}
	says := func(status, seq int) step {
		return func(o *office, flow, id, _ string) { o.asterisk(flow, answer(status, id, seq, "INVITE", "")) }
	}
	for name, steps := range map[string][]step{
		"after a refused one":      {another(1), taken(2), says(401, 1), says(100, 2)},
		"after an earlier one":     {another(1), taken(2), says(100, 2)},
		"after one of its number":  {another(1), taken(1), says(100, 1)},
		"before one of its number": {taken(1), another(1), says(100, 1)},
		"before a lower number":    {taken(2), another(1), says(100, 2)},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOffice(t, "23840-23879") // 20 calls
			for i := range 25 {
				for _, do := range steps {
					do(o, flowOf(i), fmt.Sprint("many-", i), fmt.Sprintf("dev-%d", 100+i))
				}
			}
			for i, number := range []string{"203", "112"} {
				id := fmt.Sprint("c", i)
				o.phone(flowOf(30+i), request("INVITE", fmt.Sprintf("dev-%d", i), number, id, 1, offer(4000)))
				if m := o.asterisk(flowOf(30+i), answer(200, id, 1, "INVITE", offer(4000))); portOf(m) == discardPort {
					t.Errorf("another phone's call to %s got no port", number)
				}
			}
		})
	}
}

// Only the answer to the INVITE that waits makes a call known, and the
// refusal of the one Asterisk took ends it, whatever the phone sent since.
func TestAnAnswerCountsForItsInvite(t *testing.T) {
	o := newOffice(t, "23900-23999")
	phone, ast := udp(t), udp(t)
	at := "127.0.0.1:5060"
	o.phone(at, request("INVITE", "dev-1", "203", "c", 2, offer(port(phone))))
	inv := o.phone(at, request("INVITE", "dev-1", "203", "c", 3, offer(port(phone))))
	o.asterisk(at, answer(100, "c", 2, "INVITE", ""))
	o.open("the answer to another INVITE", 0, 1)
	o.asterisk(at, answer(100, "c", 3, "INVITE", ""))
	o.open("its own answer", 1, 1)
	o.phone(at, request("INVITE", "dev-1", "203", "c", 4, offer(port(phone))))
	ok := o.asterisk(at, answer(183, "c", 3, "INVITE", offer(port(ast))))
	hears(t, "ringing", ast, portOf(inv), phone)
	hears(t, "ringing, back", phone, portOf(ok), ast)
	o.asterisk(at, answer(500, "c", 4, "INVITE", ""))
	o.open("the refusal of another INVITE", 1, 1)
	o.asterisk(at, answer(487, "c", 3, "INVITE", ""))
	o.open("its refusal", 0, 0)

	// An INVITE sent again is the same call on the same port
	inv = o.phone(at, request("INVITE", "dev-1", "112", "again", 1, offer(port(phone))))
	if m := o.phone(at, request("INVITE", "dev-1", "112", "again", 1, offer(port(phone)))); portOf(m) != portOf(inv) {
		t.Fatalf("the port moved from %d to %d", portOf(inv), portOf(m))
	}
	o.asterisk(at, answer(100, "again", 1, "INVITE", ""))
	if c := o.gw.calls[callKey("again")]; !c.emergency || c.owner != "user dev-1" {
		t.Fatalf("the call counts for %q, as an emergency call: %t", c.owner, c.emergency)
	}

	// Asterisk's own second INVITE, for a phone that asks for a password
	o.asterisk(at, request("INVITE", "203", "dev-1", "in", 1, offer(port(ast))))
	o.asterisk(at, request("INVITE", "203", "dev-1", "in", 2, offer(port(ast))))
	o.phone(at, answer(401, "in", 1, "INVITE", ""))
	o.open("a late refusal of Asterisk's first INVITE", 2, 2)
}

func TestAnEmergencyCallAlwaysGetsPorts(t *testing.T) {
	o := newOffice(t, "23700-23739") // 20 calls
	take := func(i int, number string) *Message {
		id := fmt.Sprintf("%s-%d", number, i)
		o.phone(flowOf(i), request("INVITE", fmt.Sprintf("dev-%d", i), number, id, 1, offer(4000)))
		return o.asterisk(flowOf(i), answer(200, id, 1, "INVITE", offer(4000)))
	}
	// Twenty phones with a call each: nobody has more than a share
	for i := range 20 {
		take(i, "203")
	}
	if m := take(20, "203"); portOf(m) != discardPort {
		t.Fatal("a call took a port from another one")
	}
	for i := range 20 {
		if m := take(i, "112"); portOf(m) == discardPort {
			t.Fatalf("emergency call %d got no port", i)
		}
	}
	// And none of them gives it away again
	take(21, "203")
	o.asterisk("10.9.9.9:5060", request("INVITE", "203", "dev-2", "in", 1, offer(4000)))
	for i := range 20 {
		if o.gw.calls[callKey(fmt.Sprint("112-", i))].lines[0].rtp == nil {
			t.Fatalf("emergency call %d lost its port", i)
		}
	}
}

// An emergency call that takes over a port of the same base station: what
// the base still sends for the other call there is not part of it.
func TestAPortThatChangesCallsCarriesOnlyTheNewOne(t *testing.T) {
	o := newOffice(t, "23750-23753") // two calls
	at := "127.0.0.1:5060"
	first, second, urgent, ast := udp(t), udp(t), udp(t), udp(t)
	call := func(id, number string, phone *net.UDPConn) *Message {
		o.phone(at, request("INVITE", "dev-1", number, id, 1, offer(port(phone))))
		return o.asterisk(at, answer(200, id, 1, "INVITE", offer(port(ast))))
	}
	call("a", "203", first)
	taken := portOf(call("b", "204", second))
	m := call("e", "112", urgent)
	if portOf(m) != taken {
		t.Fatalf("the emergency call got port %d, want the newest call's %d", portOf(m), taken)
	}
	hears(t, "help", urgent, taken, ast)
	second.WriteToUDP([]byte("the other call"), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: taken})
	hears(t, "help again", urgent, taken, ast)
}

// Over the limit a call is passed on with its line on, since the other side
// refuses one whose lines are all off.
func TestACallWithoutPortsIsPassedOn(t *testing.T) {
	o := newOffice(t, "23800-23803") // two calls
	for i := range 3 {
		m := o.asterisk(flowOf(i), request("INVITE", "203", fmt.Sprintf("dev-%d", i), fmt.Sprint("c", i), 1, offer(4000)))
		o.phone(flowOf(i), answer(180, fmt.Sprint("c", i), 1, "INVITE", ""))
		if ml := MediaLines(m.Body)[0]; ml.Port == 0 || ml.Addr.String() != "127.0.0.1" {
			t.Fatalf("call %d: the phone is told %v:%d", i, ml.Addr, ml.Port)
		}
	}
	o.open("three calls", 2, 3)
	m := o.phone(flowOf(1), request("INVITE", "dev-7", "203", "wide", 1, offer(many(10)...)))
	for i, ml := range MediaLines(m.Body) {
		if on := i < MaxMediaLines; on != (ml.Port != 0) {
			t.Fatalf("line %d has port %d", i, ml.Port)
		}
	}
}

// The server's end starts anew while a call is up: the phone's next offer
// brings its audio back.
func TestACallComesBackAfterARestartOfTheServer(t *testing.T) {
	o := newOffice(t, "23880-23899")
	phone, ast := udp(t), udp(t)
	at := "127.0.0.1:5060"
	o.phone(at, request("INVITE", "dev-1", "203", "c", 1, offer(port(phone))))
	o.asterisk(at, answer(200, "c", 1, "INVITE", offer(port(ast))))
	o.srv.Close()
	old := o.srv
	o.srv = &Media{Bind: old.Bind, Target: old.Target, Max: old.Max, Send: old.Send}
	again := o.phone(at, request("INVITE", "dev-1", "203", "c", 2, offer(port(phone))))
	ok := o.asterisk(at, answer(200, "c", 2, "INVITE", offer(port(ast))))
	hears(t, "back", ast, portOf(again), phone)
	hears(t, "back too", phone, portOf(ok), ast)
}

// before starts the server's end anew and gives it the calls Asterisk still has.
func (o *office) before(calls ...Before) {
	o.t.Helper()
	old := o.srv
	old.Close()
	o.srv = &Media{Bind: old.Bind, Target: old.Target, Max: old.Max, Send: old.Send, Emergency: old.Emergency}
	for _, b := range calls {
		o.srv.Restore(b)
	}
}

func partyOf(c *net.UDPConn) netip.AddrPort { return c.LocalAddr().(*net.UDPAddr).AddrPort() }

// The server's end starts anew while calls are up, and nobody sends an SDP.
func TestCallsFromBeforeARestartKeepTheirSound(t *testing.T) {
	o := newOffice(t, "23800-23819")
	at := "127.0.0.1:5060"
	type side struct {
		phone, ast   *net.UDPConn
		toPhone, toA int
	}
	var up []side
	var calls []Before
	for _, id := range []string{"a", "b"} {
		s := side{phone: udp(t), ast: udp(t)}
		s.toPhone = portOf(o.phone(at, request("INVITE", "dev-1", "112", id, 1, offer(port(s.phone)))))
		s.toA = portOf(o.asterisk(at, answer(200, id, 1, "INVITE", offer(port(s.ast)))))
		up = append(up, s)
		calls = append(calls, Before{CallID: id, Answered: true, Dialled: "112", Streams: []Stream{{Port: s.toPhone, Party: partyOf(s.ast)}}})
	}
	o.before(calls...)
	for _, s := range up {
		hears(t, "to the phone", s.ast, s.toPhone, s.phone)
		hears(t, "to Asterisk", s.phone, s.toA, s.ast)
	}
	// The same once more changes nothing, and the end of a call closes its port
	if opened, _ := o.srv.Restore(calls[0]); opened {
		t.Error("a call that has its ports got them again")
	}
	o.phone(at, request("BYE", "dev-1", "112", "a", 2, ""))
	if n := o.srv.Sessions(); n != 1 {
		t.Errorf("%d sessions after one of two calls ended", n)
	}
	hears(t, "the other call", up[1].ast, up[1].toPhone, up[1].phone)
}

// A call rings while the server's end starts anew: it has no port yet, and somebody
// answers long after.
func TestACallThatRangOverARestartHasSoundWhenAnswered(t *testing.T) {
	o := newOffice(t, "23820-23839")
	at := "127.0.0.1:5060"
	phone, ast := udp(t), udp(t)
	toA := portOf(o.asterisk(at, request("INVITE", "201", "dev-1", "r", 7, offer(port(ast)))))
	o.phone(at, answer(180, "r", 7, "INVITE", ""))
	o.before(Before{CallID: "r", Streams: []Stream{{Party: partyOf(ast)}}})
	o.srv.Sweep(time.Now().Add(2 * unanswered))
	toPhone := portOf(o.phone(at, answer(200, "r", 7, "INVITE", offer(port(phone)))))
	hears(t, "to the phone", ast, toPhone, phone)
	hears(t, "to Asterisk", phone, toA, ast)
}

// The phone's next offer was faster than the look at Asterisk's calls.
func TestARestoredCallKeepsWhatItsNewOfferSaid(t *testing.T) {
	o := newOffice(t, "23840-23859")
	at := "127.0.0.1:5060"
	phone, ast, old := udp(t), udp(t), udp(t)
	o.phone(at, request("INVITE", "dev-1", "203", "c", 1, offer(port(phone))))
	o.asterisk(at, answer(200, "c", 1, "INVITE", offer(port(old))))
	o.before()
	toPhone := portOf(o.phone(at, request("INVITE", "dev-1", "203", "c", 2, offer(port(phone)))))
	b := Before{CallID: "c", Answered: true, Streams: []Stream{{Port: 9000, Party: partyOf(old)}}}
	b.Streams = append(b.Streams, Stream{Index: 1, Port: 9002, Party: partyOf(old)})
	if opened, _ := o.srv.Restore(b); opened || o.srv.Sessions() != 1 {
		t.Error("a call whose INVITE waits got other ports")
	}
	toA := portOf(o.asterisk(at, answer(200, "c", 2, "INVITE", offer(port(ast)))))
	b.Streams = b.Streams[:1]
	if opened, _ := o.srv.Restore(b); opened {
		t.Error("a call with ports got other ones")
	}
	// To Asterisk first: its packet would teach the relay the address
	hears(t, "to Asterisk", phone, toA, ast)
	hears(t, "to the phone", ast, toPhone, phone)
}

// The call was answered while the server's end asked about it, so it was told that the call
// still rings. A change in it that is refused, and one that asks for the password, end nothing.
func TestARefusedChangeInARestoredCallEndsNothing(t *testing.T) {
	for _, fromPhone := range []bool{true, false} {
		o := newOffice(t, "23860-23879")
		at := "127.0.0.1:5060"
		phone, ast := udp(t), udp(t)
		toPhone := portOf(o.phone(at, request("INVITE", "dev-1", "203", "c", 1, offer(port(phone)))))
		toA := portOf(o.asterisk(at, answer(200, "c", 1, "INVITE", offer(port(ast)))))
		o.before(Before{CallID: "c", FromPhone: fromPhone, Streams: []Stream{{Port: toPhone, Party: partyOf(ast)}}})
		for i, status := range []int{401, 488} {
			o.phone(at, request("INVITE", "dev-1", "203", "c", 2+i, offer(port(phone))))
			o.asterisk(at, answer(status, "c", 2+i, "INVITE", ""))
			o.asterisk(at, request("INVITE", "203", "dev-1", "c", 20+i, offer(port(ast))))
			o.phone(at, answer(status, "c", 20+i, "INVITE", ""))
			hears(t, "to the phone", ast, toPhone, phone)
			hears(t, "to Asterisk", phone, toA, ast)
		}
		o.asterisk(at, request("BYE", "203", "dev-1", "c", 30, ""))
		if n := o.srv.Sessions(); n != 0 {
			t.Errorf("from the phone %v: %d sessions after the end", fromPhone, n)
		}
	}
}

// Nobody answers a call that rang over the restart: the refusal ends it, also at this end.
func TestARefusalEndsARestoredCallThatRings(t *testing.T) {
	for _, fromPhone := range []bool{true, false} {
		o := newOffice(t, "23600-23619")
		at := "127.0.0.1:5060"
		ast := udp(t)
		o.before(Before{CallID: "r", FromPhone: fromPhone, Streams: []Stream{{Port: port(udp(t)) &^ 1, Party: partyOf(ast)}}})
		if fromPhone {
			o.asterisk(at, answer(486, "r", 7, "INVITE", ""))
		} else {
			o.phone(at, answer(486, "r", 7, "INVITE", ""))
		}
		if n := len(o.srv.calls); n != 0 {
			t.Errorf("from the phone %v: the call is still there", fromPhone)
		}
	}
}

// Something else has the port of a call from before: the call gets another one, and that is
// not said to be its own.
func TestATakenPortIsNotTheCallsOwn(t *testing.T) {
	o := newOffice(t, "23620-23639")
	taken, ast := udp(t), udp(t)
	opened, same := o.srv.Restore(Before{CallID: "t", Answered: true, Streams: []Stream{{Port: port(taken), Party: partyOf(ast)}}})
	if !opened || same {
		t.Errorf("opened %v, the same port %v", opened, same)
	}
}
