package sites

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/icholy/digest"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc/gateway"
)

// adapter stands for the device of a site's own emergency line, such as a mobile
// adapter: it takes calls over UDP, with a password when one is set, and sends
// back what it hears.
type adapter struct {
	t        *testing.T
	sip      *net.UDPConn
	rtp      *net.UDPConn
	mu       sync.Mutex
	password string
	mute     bool // it says nothing at all
	tries    bool // it says 100 Trying and nothing more
	refuses  int  // the status it refuses calls with
	rings    time.Duration
	seen     []string // what it got, "INVITE 112", "ACK", ...
	froms    []string
	hangUp   func()
	ring     func() // has a call it only tries ring, and takes it
	rung     string // the Call-ID of that call
	// one is a device with one line, which confirms the end of a call after clears and
	// is busy until then. second is how many calls came while it had one.
	one    bool
	clears time.Duration
	open   map[string]bool
	over   map[string]bool // the calls it refused or ended, whose INVITE may come again
	second int
	// deaf is a device that answers no check.
	deaf bool
	// loses is a device that answers checks and no call, lost the Call-IDs of those.
	loses bool
	lost  map[string]bool
	// stands is a device that stands still: what comes waits, as in its socket, until goesOn.
	stands bool
	queue  []queued
	heard  atomic.Int64 // packets of sound
}

type queued struct {
	raw  []byte
	from netip.AddrPort
}

// goesOn has a device that stands still take what came meanwhile.
func (a *adapter) goesOn() {
	a.set(func() { a.stands = false })
	_, _ = a.sip.WriteToUDPAddrPort([]byte("wake"), a.sip.LocalAddr().(*net.UDPAddr).AddrPort())
}

func newAdapter(t *testing.T) *adapter {
	t.Helper()
	a := &adapter{t: t, over: map[string]bool{}, lost: map[string]bool{}}
	for _, c := range []**net.UDPConn{&a.sip, &a.rtp} {
		conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 4)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		*c = conn
	}
	go a.run()
	go func() { // an echo
		buf := make([]byte, 2048)
		for {
			n, from, err := a.rtp.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			a.heard.Add(1)
			a.rtp.WriteToUDPAddrPort(append([]byte("echo "), buf[:n]...), from)
		}
	}()
	return a
}

func (a *adapter) port() int { return a.sip.LocalAddr().(*net.UDPAddr).Port }

func (a *adapter) set(f func()) { a.mu.Lock(); defer a.mu.Unlock(); f() }

// got waits until the adapter got what is wanted since the last time.
func (a *adapter) got(what string, want ...string) {
	a.t.Helper()
	var seen []string
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		a.set(func() { seen = slices.Clone(a.seen) })
		if len(seen) >= len(want) {
			break
		}
	}
	slices.Sort(seen) // two calls at once may come in any order
	slices.Sort(want)
	if !slices.Equal(seen, want) {
		a.t.Fatalf("%s: the adapter got %q, want %q", what, seen, want)
	}
	a.set(func() { a.seen = nil })
}

// sees is what the adapter got since the last time.
func (a *adapter) sees() (seen []string) {
	a.set(func() { seen, a.seen = a.seen, nil })
	return seen
}

func (a *adapter) run() {
	buf := make([]byte, 65536)
	calls := map[string]bool{}
	for {
		var next queued
		a.set(func() {
			if !a.stands && len(a.queue) > 0 {
				next, a.queue = a.queue[0], a.queue[1:]
			}
		})
		if next.raw == nil {
			n, from, err := a.sip.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			next = queued{slices.Clone(buf[:n]), from}
			waits := false
			a.set(func() {
				if waits = a.stands || len(a.queue) > 0; waits {
					a.queue = append(a.queue, next)
				}
			})
			if waits {
				continue
			}
		}
		from := next.from
		m, err := sbc.ParseMessage(next.raw)
		if err != nil || !m.Request {
			continue
		}
		a.mu.Lock()
		if a.loses && m.Method == "INVITE" {
			a.lost[m.CallID()] = true
			a.mu.Unlock()
			continue
		}
		mute, tries, refuses, rings, password := a.mute, a.tries, a.refuses, a.rings, a.password
		send := func(raw []byte) { a.sip.WriteToUDPAddrPort(raw, from) }
		if a.one && m.Method == "INVITE" && a.over[m.CallID()] {
			a.mu.Unlock()
			continue // it was answered
		}
		first := m.Method + " " + m.CallID() + m.Header("CSeq")
		if !mute && !calls[first] && m.Method != "REGISTER" && m.Method != "OPTIONS" {
			calls[first] = true
			what := m.Method
			if what == "INVITE" {
				what += " " + sbc.URIUser(m.RequestURI)
				a.froms = append(a.froms, m.Header("From")+" "+m.Header("P-Asserted-Identity"))
			}
			over := a.one && m.Method == "ACK" && !a.open[m.CallID()] // the ACK of a refusal
			if !over && (m.Method != "INVITE" || password == "" || m.Header("Authorization") != "") {
				a.seen = append(a.seen, what)
			}
			if a.one && a.held(m, send) {
				a.mu.Unlock()
				continue
			}
		}
		a.mu.Unlock()
		switch {
		case mute || m.Method == "ACK":
			continue
		case password != "" && (m.Method == "INVITE" || m.Method == "REGISTER"):
			chal := &digest.Challenge{Realm: "adapter", Nonce: "n1", Algorithm: "MD5"}
			ok := false
			if cred, err := digest.ParseCredentials(m.Header("Authorization")); err == nil {
				want, _ := digest.Digest(chal, digest.Options{Method: m.Method, URI: cred.URI, Username: "gateway", Password: password})
				ok = want != nil && want.Response == cred.Response
			}
			if !ok {
				send(sbc.ResponseWith(m, 401, "Unauthorized", []string{"WWW-Authenticate: " + chal.String()}, nil))
				continue
			}
		}
		contact := fmt.Sprintf("Contact: <sip:line@%s>", a.sip.LocalAddr())
		sdp := []byte(fmt.Sprintf("v=0\r\no=- 9 9 IN IP4 127.0.0.4\r\ns=-\r\nc=IN IP4 127.0.0.4\r\nt=0 0\r\nm=audio %d RTP/AVP 0\r\na=sendrecv\r\n", a.rtp.LocalAddr().(*net.UDPAddr).Port))
		switch {
		case m.Method == "OPTIONS" || m.Method == "REGISTER":
			skip := false
			if a.set(func() { skip = a.deaf }); !skip {
				send(sbc.Response(m, 200, "OK"))
			}
		case m.Method != "INVITE":
			send(sbc.Response(m, 200, "OK"))
		case refuses != 0:
			send(sbc.Response(m, refuses, "No"))
		default:
			send(sbc.Response(m, 100, "Trying"))
			invite := m
			if tries {
				a.set(func() {
					a.rung = invite.CallID()
					a.ring = func() {
						send(sbc.ResponseWith(invite, 180, "Ringing", []string{contact}, nil))
						send(sbc.ResponseWith(invite, 200, "OK", []string{contact}, sdp))
					}
				})
				continue
			}
			a.set(func() {
				a.hangUp = func() {
					ok, _ := sbc.ParseMessage(sbc.Response(invite, 200, "OK"))
					send([]byte(fmt.Sprintf("BYE %s SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bKbye\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: 7 BYE\r\nContent-Length: 0\r\n\r\n",
						sbc.URI(invite.Header("Contact")), a.sip.LocalAddr(), ok.Header("To"), invite.Header("From"), invite.CallID())))
				}
			})
			send(sbc.ResponseWith(m, 180, "Ringing", []string{contact}, nil))
			time.AfterFunc(rings, func() { send(sbc.ResponseWith(invite, 200, "OK", []string{contact}, sdp)) })
		}
	}
}

// held keeps the calls of a device with one line. It reports whether it answered the
// message itself: the INVITE of a second call, and the end of one it only tried. a.mu is
// held.
func (a *adapter) held(m *sbc.Message, send func([]byte)) bool {
	switch m.Method {
	case "INVITE":
		if len(a.open) > 0 {
			a.second++
			a.over[m.CallID()] = true
			send(sbc.Response(m, 486, "Busy Here"))
			return true
		}
		if a.refuses != 0 {
			return false
		}
		a.open = map[string]bool{m.CallID(): true}
	case "CANCEL":
		send(sbc.Response(m, 200, "OK"))
		ended := strings.Replace(string(sbc.Response(m, 487, "Request Terminated")), " CANCEL\r\n", " INVITE\r\n", 1)
		time.AfterFunc(a.clears, func() {
			a.set(func() { delete(a.open, m.CallID()); a.over[m.CallID()] = true })
			send([]byte(ended))
		})
		return true
	case "BYE":
		delete(a.open, m.CallID())
	}
	return false
}

// plainSecrets leaves the tests' passwords readable.
type plainSecrets struct{ broken *atomic.Bool }

func (plainSecrets) Seal(s string) (string, error) { return "sealed " + s, nil }
func (p plainSecrets) Open(s string) (string, error) {
	if p.broken != nil && p.broken.Load() {
		return "", errors.New("another secret sealed it")
	}
	return strings.TrimPrefix(s, "sealed "), nil
}

// lineOffice is an office over a wire whose site has a line of its own.
func lineOffice(t *testing.T, a *adapter, password string, calls int) (*stack, *office, *wire) {
	t.Helper()
	st, o, w := wired(t)
	st.giveLine(t, o, a, password, calls)
	return st, o, w
}

func (st *stack) giveLine(t *testing.T, o *office, a *adapter, password string, calls int) {
	t.Helper()
	in := LineInput{Address: "127.0.0.4", Port: a.port(), Calls: calls}
	if password != "" {
		in.User, in.Password = "gateway", &password
	}
	if err := st.tx(func(tx *store.Tx) error {
		s, err := Get(st.ctx, tx, o.site.ID)
		if err != nil {
			return err
		}
		return SaveLine(st.ctx, tx, plainSecrets{}, s, in)
	}); err != nil {
		t.Fatal(err)
	}
	st.svc.Push(st.ctx, o.site.ID)
	want := sbc.LineOK
	if a.set(func() {}); a.deaf {
		want = sbc.LineSilent
	}
	waitFor(t, "the line is checked", func() bool { return st.svc.LineStatus(o.site.ID).State == want })
}

// hears reads the phone's next answer to its call that is no 100.
func (p *phone) hears(callID string) *sbc.Message {
	p.t.Helper()
	for {
		if m := p.read(); m.CallID() == callID && m.Status != 100 {
			return m
		}
	}
}

// talks confirms the answer and checks that sound goes both ways through the
// gateway: what the phone says comes back from the adapter.
func (p *phone) talks(ok *sbc.Message) {
	p.t.Helper()
	p.inCall("ACK", ok)
	media := sbc.MediaLines(ok.Body)
	if len(media) == 0 || media[0].Addr != p.gw.Addr() {
		p.t.Fatalf("the phone is to send its sound to %+v, not to the gateway", media)
	}
	to := netip.AddrPortFrom(media[0].Addr, uint16(media[0].Port))
	buf := make([]byte, 200)
	for range 50 {
		p.rtp.WriteToUDPAddrPort([]byte("help"), to)
		p.rtp.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		if n, from, err := p.rtp.ReadFromUDPAddrPort(buf); err == nil {
			if string(buf[:n]) != "echo help" || from != to {
				p.t.Fatalf("the phone hears %q from %v", buf[:n], from)
			}
			return
		}
	}
	p.t.Fatal("no sound over the line")
}

// inCall sends a request inside a call.
func (p *phone) inCall(method string, ok *sbc.Message) {
	seq := "1"
	if method != "ACK" {
		seq = "2"
	}
	p.send(fmt.Sprintf("%s %s SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bK%s\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %s %s\r\nContent-Length: 0\r\n\r\n",
		method, sbc.URI(ok.Header("Contact")), p.sip.LocalAddr(), method, ok.Header("From"), ok.Header("To"), ok.CallID(), seq, method))
}

// calledLine are the calls the server was told.
type calledLine struct {
	mu    sync.Mutex
	calls []sbc.LineCall
}

func (c *calledLine) note(_ context.Context, _ int64, call sbc.LineCall) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !slices.ContainsFunc(c.calls, func(o sbc.LineCall) bool { return o.ID == call.ID }) {
		c.calls = append(c.calls, call)
	}
	return nil
}

func (c *calledLine) wait(t *testing.T, n int) []sbc.LineCall {
	t.Helper()
	var out []sbc.LineCall
	waitFor(t, "the server knows of the calls", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		out = slices.Clone(c.calls)
		return len(out) >= n
	})
	return out
}

// away takes the server away the way how says, and returns once the gateway knows
// or, for silence, at once.
func (st *stack) away(t *testing.T, o *office, w *wire, how string) {
	t.Helper()
	switch how {
	case "goodbye":
		st.svc.Stop()
	case "the tunnel ends":
		dead, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { dead.Close() })
		st.noSockets.Store(true)
		w.leadTo(dead.LocalAddr().(*net.UDPAddr).Port) // the server still reaches the gateway
		st.svc.Drop(o.site.ID)
	default:
		w.set(func(w *wire) { w.cut = true })
	}
	if how != "silence" {
		waitFor(t, "the end is heard", func() bool { return !o.gw.Status().Connected })
	}
	st.down()
	st.https.CloseClientConnections()
	st.https.Close()
}

// With the tunnel up the server has every emergency call. While it is away the
// site's own line takes them: at once after a goodbye, two seconds after the
// tunnel ended otherwise, and after eight seconds of silence. The phone has sound
// both ways, and the server hears of each call once it is back (#2868).
func TestASiteCallsTheEmergencyServicesOverItsOwnLine(t *testing.T) {
	for _, c := range []struct {
		how         string
		early, late time.Duration
	}{{"goodbye", 0, atOnce}, {"the tunnel ends", 1500 * time.Millisecond, 4 * time.Second}, {"silence", 7 * time.Second, 12 * time.Second}} {
		t.Run(c.how, func(t *testing.T) {
			t.Parallel()
			a := newAdapter(t)
			st, o, w := lineOffice(t, a, "adapter-secret", 1)
			ph := newPhone(t, o, o.mine)
			ph.dial("with-server")
			m, from := st.asteriskRead(t)
			if m.Method != "INVITE" || m.CallID() != "with-server" {
				t.Fatalf("Asterisk got %s %s", m.Method, m.CallID())
			}
			st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 486, "", "")), from)
			ph.read()
			a.got("while the server is there")

			start := time.Now()
			st.away(t, o, w, c.how)
			sos := newPhone(t, o, o.mine)
			sos.dial("sos")
			if m := sos.hears("sos"); m.Status != 180 {
				t.Fatalf("the phone hears %d", m.Status)
			}
			if took := time.Since(start); took < c.early || took > c.late {
				t.Errorf("the line rings after %s, want %s to %s", took, c.early, c.late)
			}
			ok := sos.hears("sos")
			if ok.Status != 200 {
				t.Fatalf("the phone hears %d", ok.Status)
			}
			sos.talks(ok)

			// The server is back, and the call stays where it is
			w.set(func(w *wire) { w.cut = false })
			st.noSockets.Store(false)
			st.again(t, w)
			st.back(t, o, 15*time.Second)
			sos.talks(ok)
			sos.inCall("BYE", ok)
			if m := sos.hears("sos"); m.Status != 200 || m.CSeqMethod() != "BYE" {
				t.Fatalf("the phone hears %d for its hang-up", m.Status)
			}
			a.got("while the server is away", "INVITE 112", "ACK", "BYE")
			call := st.called.wait(t, 1)[0]
			if call.Number != "112" || call.Outcome != sbc.LineAnswered || call.LANAddress != "127.0.0.3" || call.User != sos.user ||
				call.AnsweredAt == 0 || call.EndedAt < call.AnsweredAt || time.Since(time.Unix(call.At, 0)) > time.Minute {
				t.Errorf("the server is told %+v", call)
			}
			if c.how == "silence" {
				st.gets(t, "CANCEL sos") // the server may have it too
			}
			ph.dial("after")
			st.gets(t, "INVITE after")
		})
	}
}

// The server has a call when it stops: Asterisk goes on with it, and the next server
// takes it over. The line does not call the emergency services once more beside it.
func TestACallTheServerHasIsNotTheLines(t *testing.T) {
	t.Parallel()
	a := newAdapter(t)
	st, o, w := lineOffice(t, a, "adapter-secret", 1)
	ph := newPhone(t, o, o.mine)
	st.signIn(t, ph)
	ph.dial("at-the-server")
	m, from := st.asteriskRead(t)
	st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 100, "", "")), from)
	if m := ph.read(); m.Status != 100 {
		t.Fatalf("the phone hears %d", m.Status)
	}
	st.away(t, o, w, "goodbye")
	time.Sleep(3 * time.Second) // the calls that wait went to the line long ago
	a.got("for a call the server has")
	st.again(t, w)
	st.back(t, o, 15*time.Second)
	st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 180, "", "")), from)
	if m := ph.hears("at-the-server"); m.Status != 180 {
		t.Fatalf("the phone hears %d from the server that is back", m.Status)
	}
	a.got("for a call the server still has")
}

// A line that refuses the call or says nothing changes nothing about today's rule:
// the call goes on waiting for the server, and hears 503 when that is over. When the last
// check said that the device is there and it says nothing, that is 5 seconds later. One
// that does not answer the check is called all the same.
func TestALineThatDoesNotTakeTheCallLeavesItToTheServer(t *testing.T) {
	for _, c := range []struct {
		name    string
		refuses int
		back    bool
	}{{"refuses", 503, false}, {"says nothing", 0, false}, {"says nothing, and the server is back", 0, true}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a := newAdapter(t)
			st, o, w := lineOffice(t, a, "", 1)
			a.set(func() { a.refuses, a.mute = c.refuses, c.refuses == 0 })
			ph := newPhone(t, o, o.mine)
			st.away(t, o, w, "goodbye")
			ph.dial("sos")
			if c.back {
				time.Sleep(time.Second)
				st.again(t, w)
				st.back(t, o, 15*time.Second)
				st.gets(t, "INVITE sos")
				return
			}
			start, soon := time.Now(), 6*time.Second
			if c.refuses == 0 {
				soon += 5 * time.Second
				time.Sleep(4 * time.Second)
			}
			if m := ph.hears("sos"); m.Status != 503 {
				t.Fatalf("the phone hears %d", m.Status)
			}
			if took := time.Since(start); took > soon {
				t.Errorf("503 after %s", took)
			}
			if c.refuses == 0 {
				// It answers again, whatever the last check said
				a.set(func() { a.mute = false })
				ph.dial("again")
				if m := ph.hears("again"); m.Status != 180 {
					t.Errorf("the phone hears %d from a line that is back", m.Status)
				}
				return
			}
			st.again(t, w)
			if call := st.called.wait(t, 1)[0]; call.Outcome != sbc.LineFailed || call.Status != 503 {
				t.Errorf("the server is told %+v", call)
			}
		})
	}
}

// What else a phone hears while the server is away: a second emergency call on a
// line for one, an ordinary number and a phone that is not on the site's network
// get 503 at once. A REGISTER is answered for a minute at most, and the next one
// after the server is back goes there.
func TestWhatPhonesHearBesideTheLine(t *testing.T) {
	a := newAdapter(t)
	a.set(func() { a.rings = time.Hour })
	st, o, w := lineOffice(t, a, "", 1)
	ph, second := newPhone(t, o, o.mine), newPhone(t, o, o.mine)
	st.away(t, o, w, "goodbye")
	time.Sleep(2100 * time.Millisecond) // the time calls wait for a new tunnel
	ph.dial("first")
	if m := ph.hears("first"); m.Status != 180 {
		t.Fatalf("the phone hears %d", m.Status)
	}
	second.dial("second")
	second.refused("second", atOnce)
	second.call("202", "ordinary")
	second.refused("ordinary", atOnce)

	second.send(strings.Replace(second.register("reg-away"), "\r\nUser-Agent", ";expires=3600\r\nUser-Agent", 1))
	if m := second.read(); m.Status != 200 || !strings.Contains(m.Header("Contact"), second.sip.LocalAddr().String()) || !strings.HasSuffix(m.Header("Contact"), ";expires=60") {
		t.Fatalf("the phone's registration gets %d, %q", m.Status, m.Header("Contact"))
	}
	// The caller gives up while it rings
	ph.send(string(sbc.Cancel(mustParse(t, invite(ph.sip.LocalAddr().String(), ph.user, "112", "first", 1, "")))))
	if m := ph.hears("first"); m.Status != 200 || m.CSeqMethod() != "CANCEL" {
		t.Fatalf("the phone hears %d %s", m.Status, m.CSeqMethod())
	}
	if m := ph.hears("first"); m.Status != 487 {
		t.Fatalf("the phone hears %d", m.Status)
	}
	a.got("one call", "INVITE 112", "CANCEL")

	st.again(t, w)
	st.back(t, o, 15*time.Second)
	if call := st.called.wait(t, 1); len(call) != 1 || call[0].Outcome != sbc.LineCancelled {
		t.Errorf("the server is told %+v", call)
	}
	second.send(second.register("reg-back"))
	st.gets(t, "REGISTER reg-back")
}

func mustParse(t *testing.T, raw string) *sbc.Message {
	t.Helper()
	m, err := sbc.ParseMessage([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The site had a power cut and the server is not there: a gateway that starts
// knows the line and its numbers from its state, which nobody else may read, calls
// 112 over it for a phone on TCP, and tells the server later, also when it was
// started once more in between.
func TestTheLineWorksWhenTheGatewayStartsWithoutTheServer(t *testing.T) {
	a := newAdapter(t)
	st, o, w := lineOffice(t, a, "adapter-secret", 2)
	b, err := os.ReadFile(filepath.Join(o.dir, gateway.StateFile))
	if err != nil || !strings.Contains(string(b), "adapter-secret") || !strings.Contains(string(b), `"112"`) {
		t.Fatalf("the state has no line: %v", err)
	}
	if info, _ := os.Stat(filepath.Join(o.dir, gateway.StateFile)); info.Mode().Perm() != 0o600 {
		t.Errorf("others may read it: %o", info.Mode().Perm())
	}
	st.away(t, o, w, "goodbye")
	o.stop()
	o.restart(t)
	waitFor(t, "the gateway serves phones", func() bool {
		c, err := net.Dial("tcp", netip.AddrPortFrom(o.gatewayIP, uint16(o.sipPort)).String())
		if err == nil {
			c.Close()
		}
		return err == nil
	})
	ph := dialPhone(t, o)
	ph.send(strings.Replace(invite(ph.c.LocalAddr().String(), "dev-77", "0112", "tcp", 1, sdp("127.0.0.3", 40000)), "SIP/2.0/UDP", "SIP/2.0/TCP", 1))
	var ok *sbc.Message
	for ok == nil || ok.Status < 200 {
		ok = ph.read()
	}
	if ok.Status != 200 || !strings.Contains(ok.Header("Contact"), "transport=tcp") {
		t.Fatalf("the phone on TCP hears %d, %s", ok.Status, ok.Header("Contact"))
	}
	ph.send(fmt.Sprintf("ACK %s SIP/2.0\r\nVia: SIP/2.0/TCP %s;branch=z9hG4bKa\r\nFrom: %s\r\nTo: %s\r\nCall-ID: tcp\r\nCSeq: 1 ACK\r\nContent-Length: 0\r\n\r\n",
		sbc.URI(ok.Header("Contact")), ph.c.LocalAddr(), ok.Header("From"), ok.Header("To")))
	a.set(func() { a.hangUp() })
	if m := ph.read(); m.Method != "BYE" || m.CallID() != "tcp" {
		t.Fatalf("the phone gets %s when the other side hangs up", m.Method)
	} else {
		ph.send(string(sbc.Response(m, 200, "OK")))
	}
	a.got("the call", "INVITE 112", "ACK")
	time.Sleep(200 * time.Millisecond)
	o.stop()
	o.restart(t)
	st.again(t, w)
	st.back(t, o, 15*time.Second)
	if call := st.called.wait(t, 1)[0]; call.Outcome != sbc.LineAnswered || call.User != "dev-77" {
		t.Errorf("the server is told %+v", call)
	}
	waitFor(t, "the gateway forgets it", func() bool {
		b, _ := os.ReadFile(filepath.Join(o.dir, gateway.UntoldFile))
		return !strings.Contains(string(b), "dev-77")
	})
}

// A gateway that does not know such a line gets neither it nor its password, and
// one whose site is forgotten loses it.
func TestOnlyAGatewayThatKnowsTheLineGetsIt(t *testing.T) {
	a := newAdapter(t)
	st, o, _ := lineOffice(t, a, "adapter-secret", 1)
	site, err := Get(st.ctx, st.db, o.site.ID)
	if err != nil {
		t.Fatal(err)
	}
	if w := lineText(st.svc.welcome(st.ctx, site, true).Line); !strings.Contains(w, "adapter-secret") {
		t.Errorf("a gateway that knows it gets %s", w)
	}
	if f := jsonFrame(sbc.FrameWelcome, st.svc.welcome(st.ctx, site, false)); strings.Contains(string(f.Body), "secret") || strings.Contains(string(f.Body), "emergency_line") {
		t.Errorf("an older gateway gets %s", f.Body)
	}
}

// password reports whether the gateway's state has the line's password.
func (o *office) password(t *testing.T) bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(o.dir, gateway.StateFile))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(b), "adapter-secret")
}

// A site whose gateway is forgotten or that is deleted leaves no password there: a
// connected gateway drops the line before its tunnel ends, and one that was away once
// the server has said for a while that it does not know it. Until then the line works,
// and after that the gateway answers and calls nothing any more. A server that cannot
// say, since somebody tried secrets from the same address or its database fails,
// changes nothing.
func TestAForgottenGatewayKeepsNoPassword(t *testing.T) {
	for _, how := range []string{"over QUIC", "over the WebSocket", "away", "too many failures", "the database fails"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			a := newAdapter(t)
			st := newStack(t, how != "over the WebSocket")
			o := st.office(t)
			st.giveLine(t, o, a, "adapter-secret", 1)
			if !o.password(t) {
				t.Fatal("the gateway has no line")
			}
			site, err := Get(st.ctx, st.db, o.site.ID)
			if err != nil {
				t.Fatal(err)
			}
			unpair := func() {
				if err := st.tx(func(tx *store.Tx) error { return Unpair(st.ctx, tx, site.ID) }); err != nil {
					t.Fatal(err)
				}
			}
			switch how {
			case "away":
				o.stop()
				unpair()
				st.svc.Forget(site)
				o.forgets = 3 * time.Second
				o.restart(t)
				waitFor(t, "the gateway is refused", func() bool { return strings.Contains(o.gw.Status().LastError, sbc.ReasonUnknownGateway) })
				ph := newPhone(t, o, o.mine)
				ph.dial("first")
				if m := ph.hears("first"); m.Status != 180 {
					t.Fatalf("the phone hears %d while the server may only be behind", m.Status)
				}
				waitFor(t, "the gateway drops the line", func() bool { return !o.password(t) })
				a.got("before that", "INVITE 112", "ACK")
				ph = newPhone(t, o, o.mine)
				ph.dial("sos")
				ph.refused("sos", atOnce)
				ph.send(ph.register("reg"))
				if m := ph.read(); m.Status != 503 {
					t.Errorf("a REGISTER hears %d", m.Status)
				}
				a.got("after that")
			case "too many failures":
				for range maxFailures {
					st.svc.failed("127.0.0.1:1", true)
				}
				st.svc.Drop(site.ID)
				waitFor(t, "the gateway is refused", func() bool { return strings.Contains(o.gw.Status().LastError, "too_many_failures") })
				if !o.password(t) {
					t.Error("the gateway dropped the line of a site that has it")
				}
			case "the database fails":
				rename := func(from, to string) {
					if err := st.tx(func(tx *store.Tx) error {
						_, err := tx.Exec(st.ctx, "ALTER TABLE "+from+" RENAME TO "+to)
						return err
					}); err != nil {
						t.Fatal(err)
					}
				}
				rename("sites", "sites_away")
				st.svc.Drop(site.ID)
				waitFor(t, "the gateway is refused", func() bool { return strings.Contains(o.gw.Status().LastError, "server_error") })
				rename("sites_away", "sites")
				st.back(t, o, 15*time.Second)
				if !o.password(t) {
					t.Error("the gateway dropped the line of a site that has it")
				}
			default: // in the route's order
				unpair()
				st.svc.Forget(site)
				if o.password(t) {
					t.Error("the tunnel ended before the gateway dropped the line")
				}
			}
		})
	}
}

// A line the server cannot read at the moment is not a site without one: the gateway
// keeps what it has, with new settings and at its next welcome.
func TestTheGatewayKeepsALineTheServerCannotRead(t *testing.T) {
	a := newAdapter(t)
	st, o, _ := lineOffice(t, a, "adapter-secret", 1)
	st.broken.Store(true)
	st.svc.Push(st.ctx, o.site.ID)
	reconnects := o.gw.Status().Reconnects
	st.svc.mu.Lock()
	sc := st.svc.live[o.site.ID]
	st.svc.mu.Unlock()
	sc.current().Close("cut")
	waitFor(t, "the gateway is back", func() bool { s := o.gw.Status(); return s.Connected && s.Reconnects > reconnects })
	time.Sleep(200 * time.Millisecond)
	if !o.password(t) {
		t.Fatal("the gateway lost its line")
	}
	// It is pushed again once it can be read
	st.broken.Store(false)
	sc.lineChanged(st.ctx)
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if !strings.Contains(sc.line.pushed, "adapter-secret") {
		t.Errorf("the server gave it %q", sc.line.pushed)
	}
}

// A gateway that starts after a power cut, with nobody to resolve the server's name
// and no address given, names its address toward the phone, so the caller is heard.
func TestALineCallNamesTheAddressTowardThePhone(t *testing.T) {
	a := newAdapter(t)
	st, o, w := lineOffice(t, a, "", 1)
	st.away(t, o, w, "goodbye")
	o.stop()
	state, err := gateway.LoadState(o.dir)
	if err != nil {
		t.Fatal(err)
	}
	state.Server = "https://pbx.invalid"
	state.Settings.SIPPort, state.Settings.ProvisioningPort = freePort(t, "0.0.0.0"), 0
	if err := gateway.SaveState(o.dir, state); err != nil {
		t.Fatal(err)
	}
	gw := &gateway.Gateway{Dir: o.dir, Version: "0.0.1", NoPnP: true, QUICTimeout: time.Second, Backoff: 50 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- gw.Run(ctx) }()
	defer func() { cancel(); <-done }()
	ph := newPhone(t, o, o.mine)
	ph.gw = netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(state.Settings.SIPPort))
	waitFor(t, "the gateway serves phones", func() bool {
		c, err := net.Dial("tcp", ph.gw.String())
		if err == nil {
			c.Close()
		}
		return err == nil
	})
	ph.dial("sos")
	ok := ph.hears("sos")
	for ok.Status < 200 {
		ok = ph.hears("sos")
	}
	if want := "@" + ph.gw.String() + ">"; ok.Status != 200 || !strings.Contains(ok.Header("Contact"), want) {
		t.Fatalf("the phone hears %d with %s, want %s", ok.Status, ok.Header("Contact"), want)
	}
	ph.talks(ok)
	ph.inCall("BYE", ok)
	a.got("the call", "INVITE 112", "ACK", "BYE")
}

// A device that only says it is trying does not keep the call from a server that is
// back: it gets the call at once, and once it answers, the device is told that the
// call is over. No call over the line is written down then, the server has its own.
func TestALineThatOnlyTriesLeavesTheCallToAServerThatIsBack(t *testing.T) {
	a := newAdapter(t)
	a.set(func() { a.tries = true })
	st, o, w := lineOffice(t, a, "", 1)
	st.away(t, o, w, "goodbye")
	ph := newPhone(t, o, o.mine)
	ph.dial("sos")
	a.got("while the server is away", "INVITE 112")
	st.again(t, w)
	st.back(t, o, 15*time.Second)
	m, from := st.asteriskRead(t)
	if m.Method != "INVITE" || m.CallID() != "sos" {
		t.Fatalf("Asterisk gets %s %s", m.Method, m.CallID())
	}
	st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 180, "", "")), from)
	if got := ph.hears("sos"); got.Status != 180 {
		t.Fatalf("the phone hears %d", got.Status)
	}
	a.got("once the server has it", "CANCEL")
	time.Sleep(hangUpWait)
	st.called.mu.Lock()
	defer st.called.mu.Unlock()
	if len(st.called.calls) != 0 {
		t.Errorf("the server is told of %+v", st.called.calls)
	}
}

// The server is back while the line still tries, and asks the phone for its password, as
// Asterisk does with every call. The line goes on until the server takes the phone's
// second INVITE, and the emergency services hear of the call once.
func TestTheLineGoesOnWhileThePhoneAnswersAChallenge(t *testing.T) {
	for name, then := range map[string]func(t *testing.T, st *stack, a *adapter, ph *phone, again func()){
		"the server takes the call": func(t *testing.T, st *stack, a *adapter, ph *phone, again func()) {
			again()
			m, from := st.asteriskRead(t)
			if m.Method != "INVITE" || m.CSeqNumber() != 2 {
				t.Fatalf("Asterisk gets %s %d", m.Method, m.CSeqNumber())
			}
			a.got("before the server took it")
			st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 180, "", "")), from)
			if got := ph.hears("sos"); got.Status != 180 || got.CSeqNumber() != 2 {
				t.Fatalf("the phone hears %d", got.Status)
			}
			a.got("once the server has it", "CANCEL")
		},
		"the server refuses it": func(t *testing.T, st *stack, a *adapter, ph *phone, again func()) {
			again()
			m, from := st.asteriskRead(t)
			st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 503, "", "")), from)
			time.Sleep(200 * time.Millisecond)
			a.set(func() { a.ring() })
			talksOverTheLine(t, a, ph)
		},
		"the line rings before the phone calls again": func(t *testing.T, st *stack, a *adapter, ph *phone, again func()) {
			a.set(func() { a.ring() })
			time.Sleep(200 * time.Millisecond)
			again()
			talksOverTheLine(t, a, ph)
			ph.dial("next")
			st.gets(t, "INVITE next") // and nothing of the call before
		},
		"the phone's first INVITE comes once more": func(t *testing.T, st *stack, a *adapter, ph *phone, again func()) {
			ph.send(invite(ph.sip.LocalAddr().String(), ph.user, "112", "sos", 1, sdp("127.0.0.3", ph.rtp.LocalAddr().(*net.UDPAddr).Port)))
			m, from := st.asteriskRead(t)
			if m.Method != "INVITE" || m.CSeqNumber() != 1 {
				t.Fatalf("Asterisk gets %s %d", m.Method, m.CSeqNumber())
			}
			a.set(func() { a.ring() })
			time.Sleep(200 * time.Millisecond)
			again()
			talksOverTheLine(t, a, ph)
			st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 401, "WWW-Authenticate: Digest realm=\"neopbx\", nonce=\"n1\"\r\n", "")), from)
			ph.dial("next")
			st.gets(t, "INVITE next") // and nothing of the second one with the password
		},
		"the phone does not call again": func(t *testing.T, _ *stack, a *adapter, _ *phone, _ func()) {
			a.got("once the phone had its time", "CANCEL")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAdapter(t)
			a.set(func() { a.tries = true })
			st, o, w := lineOffice(t, a, "", 1)
			st.away(t, o, w, "goodbye")
			ph := newPhone(t, o, o.mine)
			ph.dial("sos")
			a.got("while the server is away", "INVITE 112")
			st.again(t, w)
			st.back(t, o, 15*time.Second)
			m, from := st.asteriskRead(t)
			if m.Method != "INVITE" || m.CallID() != "sos" {
				t.Fatalf("Asterisk gets %s %s", m.Method, m.CallID())
			}
			st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 401, "WWW-Authenticate: Digest realm=\"neopbx\", nonce=\"n1\"\r\n", "")), from)
			if got := ph.hears("sos"); got.Status != 401 {
				t.Fatalf("the phone hears %d", got.Status)
			}
			then(t, st, a, ph, func() {
				ph.send(invite(ph.sip.LocalAddr().String(), ph.user, "112", "sos", 2, sdp("127.0.0.3", ph.rtp.LocalAddr().(*net.UDPAddr).Port)))
			})
		})
	}
}

// Asterisk says 100 to every call it takes, before it dials. The line gives the call up
// then, since the server may dial the emergency services itself. When the server's lines
// do not take it, the site's own dials again, and the phone hears nothing of the refusal.
// No moment has a call at both.
func TestTheLineDialsAgainWhenTheServerRefusesTheCallItTook(t *testing.T) {
	type at struct {
		*testing.T
		st *stack
		a  *adapter
		ph *phone
		w  *wire
		o  *office
		// says has Asterisk answer the phone's INVITE
		says func(status int)
		// hangsUp has the phone send its CANCEL
		hangsUp func()
	}
	rings := func(t at) { // the call it has, once it has it
		t.Helper()
		waitFor(t.T, "the device has the call", func() (has bool) {
			t.a.set(func() { has = t.a.open[t.a.rung] })
			return has
		})
		t.a.set(func() { t.a.ring() })
	}
	again := func(t at) { // the line has the call once more, alone
		t.a.got("after the refusal", "INVITE 112")
		rings(t)
		talksOverTheLine(t.T, t.a, t.ph)
	}
	hears := func(t at, want ...int) {
		t.Helper()
		for _, status := range want {
			if m := t.ph.hears("sos"); m.Status != status || m.CSeqNumber() != 2 {
				t.Fatalf("the phone hears %d to its INVITE %d, want %d", m.Status, m.CSeqNumber(), status)
			}
		}
	}
	cancelled := func(t at) {
		t.Helper()
		if m := t.ph.hears("sos"); m.Status != 200 || m.CSeqMethod() != "CANCEL" {
			t.Fatalf("the phone hears %d to its CANCEL", m.Status)
		}
	}
	for name, then := range map[string]func(t at){
		"at once": func(t at) {
			t.says(503)
			t.a.got("the try", "CANCEL", "INVITE 112")
			rings(t)
			talksOverTheLine(t.T, t.a, t.ph)
		},
		"after a while": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			time.Sleep(time.Second)
			t.a.got("while the server dials")
			t.says(503)
			again(t)
		},
		"after it rang": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			t.says(180)
			hears(t, 180)
			time.Sleep(300 * time.Millisecond)
			t.a.got("while it rings at the server")
			t.says(503)
			again(t)
		},
		"the device needs a second to end the first try": func(t at) {
			t.says(503)
			t.a.got("once the server has it", "CANCEL")
			again(t)
		},
		"the device does not confirm the end": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			t.says(503)
			began := time.Now()
			time.Sleep(4 * time.Second)
			t.a.got("in time", "INVITE 112")
			// As long as the CANCEL is sent again: a device with one line is busy until then
			if waited := time.Since(began); waited < 6*time.Second || waited > 10*time.Second {
				t.Errorf("the line dials after %s", waited)
			}
		},
		"the device says its first word late": func(t at) {
			t.says(503)
			time.Sleep(4500 * time.Millisecond) // longer than it is waited for, and than a try is
			t.a.got("while it stands still")
			t.a.goesOn()
			// The first is taken back at its first word, and only then comes the second
			t.a.got("once it goes on", "INVITE 112", "CANCEL", "INVITE 112")
			rings(t)
			talksOverTheLine(t.T, t.a, t.ph)
		},
		"the device never says a word": func(t at) {
			t.says(503)
			began := time.Now()
			time.Sleep(5 * time.Second)
			hears(t, 503)
			if waited := time.Since(began); waited > 12*time.Second {
				t.Errorf("the phone hears it after %s", waited)
			}
			t.a.goesOn()
			t.a.got("once it goes on, with nobody waiting", "INVITE 112", "CANCEL")
			time.Sleep(300 * time.Millisecond)
			if t.a.set(func() {}); len(t.a.open) != 0 {
				t.Error("the device goes on with a call nobody is in")
			}
		},
		"a device that answers no check stands still": func(t at) {
			t.says(503)
			time.Sleep(4500 * time.Millisecond)
			t.a.goesOn()
			// Nobody can tell that it stands still, so it was dialled again after 3 seconds. The
			// first is taken back at its first word, and the line, busy until then, takes the next
			t.a.got("once it goes on", "INVITE 112", "INVITE 112", "CANCEL", "INVITE 112")
			rings(t)
			talksOverTheLine(t.T, t.a, t.ph)
		},
		"the device never got the first try": func(t at) {
			time.Sleep(500 * time.Millisecond) // the gateway sends the first one no more
			t.a.set(func() { t.a.mute = false })
			t.says(503)
			again(t)
		},
		"the line does not take it either": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			t.a.set(func() { t.a.refuses = 503 })
			t.says(503)
			hears(t, 503)
			if m := t.a.sees(); len(m) == 0 || m[0] != "INVITE 112" {
				t.Errorf("the adapter got %q", m)
			}
		},
		"somebody said no": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			t.says(486)
			hears(t, 486)
			time.Sleep(300 * time.Millisecond)
			t.a.got("after the no")
		},
		"the server's lines take it": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			t.says(180)
			t.says(200)
			hears(t, 180, 200)
			time.Sleep(300 * time.Millisecond)
			t.a.got("for a call the server has")
		},
		"the phone hangs up while the server dials": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			t.hangsUp()
			t.st.gets(t.T, "CANCEL sos")
			cancelled(t)
			t.says(487)
			hears(t, 487)
			time.Sleep(300 * time.Millisecond)
			t.a.got("after the phone hung up")
		},
		"the phone hangs up while the line dials again": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			t.says(503)
			t.a.got("after the refusal", "INVITE 112")
			t.hangsUp()
			cancelled(t)
			hears(t, 487)
			t.a.got("after the phone hung up", "CANCEL")
		},
		"the phone hangs up before the line dials again": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			t.says(503)
			time.Sleep(200 * time.Millisecond)
			t.hangsUp()
			cancelled(t)
			hears(t, 487)
			time.Sleep(1500 * time.Millisecond)
			t.a.got("after the phone hung up")
		},
		"the tunnel breaks in between": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			t.st.svc.Drop(t.o.site.ID)
			time.Sleep(3 * time.Second)
			t.a.got("while Asterisk may still dial")
			waitFor(t.T, "the gateway is back", func() bool { return t.o.gw.Status().Connected })
			for range 3 { // Asterisk sends it again until somebody confirms it
				t.says(503)
				time.Sleep(sipAgain)
			}
			again(t)
		},
		"the server goes away again": func(t at) {
			t.a.got("once the server has it", "CANCEL")
			t.st.away(t.T, t.o, t.w, "goodbye")
			time.Sleep(3 * time.Second)
			t.a.got("while Asterisk may still dial")
			t.st.again(t.T, t.w)
			t.st.back(t.T, t.o, 15*time.Second)
			t.says(503)
			again(t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAdapter(t)
			a.set(func() { a.tries, a.one = true, true })
			switch name {
			case "the device needs a second to end the first try", "the phone hangs up before the line dials again":
				a.clears = time.Second
			case "the device does not confirm the end":
				a.clears = time.Minute
			}
			a.set(func() { a.deaf = name == "a device that answers no check stands still" })
			st, o, w := lineOffice(t, a, "", 1)
			ph := newPhone(t, o, o.mine)
			st.signIn(t, ph)
			st.away(t, o, w, "goodbye")
			deaf := name == "a device that answers no check stands still"
			stands := deaf || name == "the device says its first word late" || name == "the device never says a word"
			lost := name == "the device never got the first try"
			dialled := time.Now()
			if stands || lost {
				a.set(func() { a.stands, a.mute = stands, lost })
				ph.dial("sos")
				time.Sleep(300 * time.Millisecond)
			} else {
				ph.dial("sos")
				a.got("while the server is away", "INVITE 112")
			}
			st.again(t, w)
			st.back(t, o, 15*time.Second)
			m, from := st.asteriskRead(t)
			st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 401, "WWW-Authenticate: Digest realm=\"neopbx\", nonce=\"n1\"\r\n", "")), from)
			if got := ph.hears("sos"); got.Status != 401 {
				t.Fatalf("the phone hears %d", got.Status)
			}
			signed := invite(ph.sip.LocalAddr().String(), ph.user, "112", "sos", 2, sdp("127.0.0.3", ph.rtp.LocalAddr().(*net.UDPAddr).Port))
			ph.send(signed)
			m, from = st.asteriskRead(t)
			if m.Method != "INVITE" || m.CSeqNumber() != 2 {
				t.Fatalf("Asterisk gets %s %d", m.Method, m.CSeqNumber())
			}
			says := func(status int) { st.asterisk.WriteToUDPAddrPort([]byte(reply(m, status, "", "")), from) }
			if (stands || lost) && time.Since(dialled) > 3500*time.Millisecond {
				t.Skip("the server took too long to be back: the line's first try is over after 4 seconds")
			}
			says(100)
			then(at{T: t, st: st, a: a, ph: ph, w: w, o: o, says: says, hangsUp: func() { ph.send(string(sbc.Cancel(mustParse(t, signed)))) }})
			// Only a device that never confirms the end, or never answers a check, is dialled all the same
			if a.set(func() {}); a.second > 0 && !deaf && name != "the device does not confirm the end" {
				t.Errorf("%d calls came while the device had one", a.second)
			}
		})
	}
}

// The server is away, and nobody but the line can take the call. A device that answered the
// last check and says nothing to the call gets it once more as soon as it is there again,
// and never two at once.
func TestASlowDeviceGetsTheWaitingCallOnceMore(t *testing.T) {
	type at struct {
		*testing.T
		st *stack
		a  *adapter
		ph *phone
		w  *wire
		o  *office
	}
	talks := func(t at) {
		t.Helper()
		waitFor(t.T, "the device has the call", func() (has bool) {
			t.a.set(func() { has = t.a.open[t.a.rung] })
			return has
		})
		t.a.set(func() { t.a.ring() })
		for _, want := range []int{180, 200} {
			m := t.ph.hears("sos")
			if m.Status != want {
				t.Fatalf("the phone hears %d, want %d", m.Status, want)
			}
			if want == 200 {
				t.ph.talks(m)
				t.a.got("the call", "ACK")
				t.ph.inCall("BYE", m)
			}
		}
	}
	const late = 6 * time.Second // longer than a try is waited for
	for name, tc := range map[string]struct {
		lost, deaf, loses bool
		then              func(t at)
	}{
		"its first word comes late": {then: func(t at) {
			time.Sleep(late)
			t.a.goesOn()
			t.a.got("once it goes on", "INVITE 112", "CANCEL", "INVITE 112")
			talks(t)
		}},
		"it never got the first try": {lost: true, then: func(t at) {
			time.Sleep(late)
			t.a.set(func() { t.a.mute = false })
			t.a.got("once it is there", "INVITE 112")
			talks(t)
		}},
		"it stays away": {then: func(t at) {
			began := time.Now()
			time.Sleep(late)
			if m := t.ph.hears("sos"); m.Status != 503 || time.Since(began) > 13*time.Second {
				t.Errorf("the phone hears %d after %s", m.Status, time.Since(began))
			}
			t.a.goesOn()
			t.a.got("once it goes on, with nobody waiting", "INVITE 112", "CANCEL")
		}},
		"it answers checks and no call": {loses: true, then: func(t at) {
			time.Sleep(13 * time.Second) // two tries of 4 seconds, and time for a third
			n := 0
			if t.a.set(func() { n = len(t.a.lost) }); n != 2 {
				t.Fatalf("the line dials %d times, want 2", n)
			}
			if m := t.ph.hears("sos"); m.Status != 503 {
				t.Errorf("the phone hears %d", m.Status)
			}
		}},
		"it never answered a check": {deaf: true, then: func(t at) {
			began := time.Now()
			if m := t.ph.hears("sos"); m.Status != 503 || time.Since(began) > late {
				t.Errorf("the phone hears %d after %s", m.Status, time.Since(began))
			}
		}},
		"the phone hangs up meanwhile": {then: func(t at) {
			time.Sleep(late)
			t.ph.send(string(sbc.Cancel(mustParse(t.T, invite(t.ph.sip.LocalAddr().String(), t.ph.user, "112", "sos", 1, sdp("127.0.0.3", t.ph.rtp.LocalAddr().(*net.UDPAddr).Port))))))
			for _, want := range []int{200, 487} {
				if m := t.ph.hears("sos"); m.Status != want {
					t.Fatalf("the phone hears %d, want %d", m.Status, want)
				}
			}
			t.a.goesOn()
			t.a.got("after the phone hung up", "INVITE 112", "CANCEL")
			time.Sleep(time.Second)
			t.a.got("later")
		}},
		"the server is back and takes the call": {then: func(t at) {
			time.Sleep(4500 * time.Millisecond)
			t.st.again(t.T, t.w)
			t.st.back(t.T, t.o, 15*time.Second)
			m, from := t.st.asteriskRead(t.T)
			if m.Method != "INVITE" || m.CallID() != "sos" {
				t.Fatalf("Asterisk gets %s %s", m.Method, m.CallID())
			}
			t.st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 180, "", "")), from)
			if m := t.ph.hears("sos"); m.Status != 180 {
				t.Fatalf("the phone hears %d", m.Status)
			}
			t.a.goesOn()
			t.a.got("for a call the server has", "INVITE 112", "CANCEL")
			time.Sleep(time.Second)
			t.a.got("later")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := newAdapter(t)
			a.set(func() { a.tries, a.one, a.deaf = true, true, tc.deaf })
			st, o, w := lineOffice(t, a, "", 1)
			ph := newPhone(t, o, o.mine)
			st.signIn(t, ph)
			st.away(t, o, w, "goodbye")
			a.set(func() { a.stands, a.mute, a.loses = !tc.lost && !tc.loses, tc.lost, tc.loses })
			ph.dial("sos")
			tc.then(at{T: t, st: st, a: a, ph: ph, w: w, o: o})
			if a.set(func() {}); a.second > 0 {
				t.Errorf("%d calls came while the device had one", a.second)
			}
		})
	}
}

// talksOverTheLine checks that the phone hears the line's answer to its second INVITE
// and has sound both ways.
func talksOverTheLine(t *testing.T, a *adapter, ph *phone) {
	t.Helper()
	for _, want := range []int{180, 200} {
		m := ph.hears("sos")
		if m.Status != want || m.CSeqNumber() != 2 {
			t.Fatalf("the phone hears %d to its INVITE %d, want %d", m.Status, m.CSeqNumber(), want)
		}
		if want == 200 {
			ph.talks(m)
			a.got("the call", "ACK")
			ph.inCall("BYE", m)
		}
	}
}

// sipAgain is the first pause before SIP sends something again.
const sipAgain = 500 * time.Millisecond

// hangUpWait is longer than the gateway asks a device to end a call it does not
// answer about.
const hangUpWait = 9 * time.Second

// A gateway may tell of far more calls at once than it can keep, and each is written
// down once. Whatever comes on top waits for its turn, and none is dropped.
func TestAGatewaysReportsHaveALimit(t *testing.T) {
	var mu sync.Mutex
	written := map[string]int{}
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(written) }
	s := &Service{o: Options{LineCalled: func(_ context.Context, _ int64, c sbc.LineCall) error {
		mu.Lock()
		defer mu.Unlock()
		written[c.ID]++
		return nil
	}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sc := &siteConn{s: s, id: 1, name: "Hamburg office", ctx: ctx}
	tell := func(id string) {
		b, err := json.Marshal(sbc.LineMessage{Call: &sbc.LineCall{ID: id, Number: "112"}})
		if err != nil {
			t.Fatal(err)
		}
		sc.fromLine(b)
	}
	const more = 3
	for i := range reportsAtOnce + more {
		tell(fmt.Sprintf("%04x", i))
	}
	waitFor(t, "the first ones are written down", func() bool { return count() == reportsAtOnce })
	tell(fmt.Sprintf("%04x", reportsAtOnce+more-1)) // over a new tunnel, while it waits
	time.Sleep(100 * time.Millisecond)
	if n := count(); n != reportsAtOnce {
		t.Fatalf("%d calls are written down at once, want %d", n, reportsAtOnce)
	}
	sc.mu.Lock()
	waits := len(sc.waits)
	sc.mu.Unlock()
	if waits != more {
		t.Errorf("%d calls wait for their turn, want %d", waits, more)
	}
	// Another site has its own share, and time gives the first one more
	now := time.Now()
	if s.reportWait(2, now) != 0 {
		t.Error("another site waits too")
	}
	if w := s.reportWait(1, now); w <= 0 || w > reportEvery {
		t.Errorf("the next one waits %s", w)
	}
	for i := range more {
		if w := s.reportWait(1, now.Add(more*reportEvery)); w != 0 {
			t.Errorf("number %d still waits %s after %s", i+1, w, more*reportEvery)
		}
	}
	for id, n := range written {
		if n != 1 {
			t.Errorf("call %s is written down %d times", id, n)
		}
	}
}

// A site has one queue for them, also when its tunnel comes back while calls wait: each
// is written down once, one after the other, in the order they came.
func TestAGatewaysReportsStayInOneQueue(t *testing.T) {
	var mu sync.Mutex
	var written []string
	var writing, most int
	next := make(chan struct{})
	s := &Service{o: Options{Now: time.Now, LineCalled: func(_ context.Context, _ int64, c sbc.LineCall) error {
		mu.Lock()
		writing++
		most = max(most, writing)
		mu.Unlock()
		<-next
		mu.Lock()
		defer mu.Unlock()
		writing--
		written = append(written, c.ID)
		return nil
	}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sc := &siteConn{s: s, id: 1, name: "Hamburg office", ctx: ctx}
	s.live = map[int64]*siteConn{1: sc}
	var want []string
	for tunnel := range 4 {
		if s.attach(Site{ID: 1}, &deafLink{}, "203.0.113.7:4000", lineConn{}) != sc {
			t.Fatal("the tunnel does not come back")
		}
		for i := range 3 {
			want = append(want, fmt.Sprintf("%d-%d", tunnel, i))
		}
		for _, id := range want { // what is not noted yet comes again
			sc.report(sbc.LineCall{ID: id, Number: "112"})
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(next)
	waitFor(t, "they are written down", func() bool { mu.Lock(); defer mu.Unlock(); return len(written) >= len(want) })
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if most != 1 || !slices.Equal(written, want) {
		t.Errorf("%d are written at once, in the order %v", most, written)
	}
}

// deafLink is a tunnel nobody listens at.
type deafLink struct{ sbc.Link }

func (*deafLink) WriteFrame(sbc.Frame) error { return nil }
func (*deafLink) Close(string) error         { return nil }

// A gateway says about a call what such a call can have, whatever it sends.
func TestAGatewaysReportIsCut(t *testing.T) {
	long := strings.Repeat("9", 500)
	for _, c := range []struct{ in, want sbc.LineCall }{
		{sbc.LineCall{Number: "112", LANAddress: "192.168.1.20", User: "dev-7"}, sbc.LineCall{Number: "112", LANAddress: "192.168.1.20", User: "dev-7"}},
		{sbc.LineCall{Number: "1<b>12\n", LANAddress: "<b>", User: "a\nb"}, sbc.LineCall{Number: "112", User: "ab"}},
		{sbc.LineCall{Number: long, LANAddress: long, User: long}, sbc.LineCall{Number: long[:32], User: clip(long)}},
	} {
		if got := clean(c.in); got != c.want {
			t.Errorf("%+v becomes %+v", c.in, got)
		}
	}
}

// A test call goes to an ordinary number only, one at a time and a few a day, plays
// a tone, and gives way to an emergency call.
func TestATestCallOverTheLine(t *testing.T) {
	a := newAdapter(t)
	st, o, w := lineOffice(t, a, "", 1)
	site, _ := Get(st.ctx, st.db, o.site.ID)
	// As the route does: the audit entry comes before the call
	start := func(number string) error {
		var err error
		if err := st.tx(func(tx *store.Tx) error {
			if number, err = st.svc.CheckLineTest(st.ctx, tx, site, number); err != nil {
				return err
			}
			return auditlog.Write(st.ctx, tx, auditlog.Actor{}, auditlog.Entry{Action: ActionLineTested, TargetType: "site", TargetID: itoa(site.ID)})
		}); err != nil {
			return err
		}
		return st.svc.StartLineTest(site.ID, number)
	}
	for _, n := range []string{"112", "0112", "110", "911", "1 1 2", "", "+", "12", "sip:1", "*31#112"} {
		if err := start(n); err != ErrLineTestNumber {
			t.Errorf("a test call to %q: %v", n, err)
		}
	}
	test := func() *LineTest { return st.svc.LineStatus(o.site.ID).Test }
	if err := start("+49 30 23125 000"); err != nil {
		t.Fatal(err)
	}
	if err := start("+493023125000"); err != ErrLineTestRunning {
		t.Errorf("a second test at once: %v", err)
	}
	waitFor(t, "the test is over", func() bool { return test().Outcome != "" })
	if got := test(); got.Outcome != sbc.LineAnswered || got.Number != "+493023125000" {
		t.Errorf("the test ends as %+v", got)
	}
	a.got("the test call", "INVITE +493023125000", "ACK", "BYE")
	if heard := a.heard.Load(); heard < 100 {
		t.Errorf("whoever took it heard %d packets of the tone", heard)
	}

	a.set(func() { a.rings = time.Hour })
	if err := start("+493023125000"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "it rings", func() bool { n := 0; a.set(func() { n = len(a.seen) }); return n == 1 })
	st.away(t, o, w, "goodbye")
	ph := newPhone(t, o, o.mine)
	ph.dial("sos")
	if m := ph.hears("sos"); m.Status != 180 {
		t.Fatalf("112 beside a test call hears %d", m.Status)
	}
	a.got("112 ends the test call", "INVITE +493023125000", "CANCEL", "INVITE 112")
	if len(st.called.wait(t, 0)) != 0 {
		t.Error("a test call counts as an emergency call")
	}
}

// The tenth test call of a day is the last, and yesterday's do not count.
func TestTestCallsAreLimitedPerDay(t *testing.T) {
	a := newAdapter(t)
	st, o, _ := lineOffice(t, a, "", 1)
	site, _ := Get(st.ctx, st.db, o.site.ID)
	made := func(n int, ago time.Duration) {
		if err := st.tx(func(tx *store.Tx) error {
			for range n {
				if err := auditlog.Write(st.ctx, tx, auditlog.Actor{}, auditlog.Entry{Action: ActionLineTested, TargetType: "site", TargetID: itoa(site.ID)}); err != nil {
					return err
				}
			}
			_, err := tx.Exec(st.ctx, `UPDATE audit_log SET at = ? WHERE action = ? AND at > ?`, store.TimeValue(time.Now().Add(-ago)), ActionLineTested, store.TimeValue(time.Now().Add(-time.Minute)))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	check := func() error { _, err := st.svc.CheckLineTest(st.ctx, st.db, site, "+493023125000"); return err }
	made(TestsPerDay, 25*time.Hour)
	made(TestsPerDay-1, 2*time.Hour)
	if err := check(); err != nil {
		t.Errorf("the tenth: %v", err)
	}
	made(1, 2*time.Hour)
	if err := check(); err != ErrLineTestLimit {
		t.Errorf("the eleventh: %v", err)
	}
}

// A number that reads as an emergency number through the site's outside-line prefix is
// refused by CheckLineTest before consuming test quota or reaching the gateway.
func TestCheckLineTestRefusesOutsideLineEmergencyNumber(t *testing.T) {
	a := newAdapter(t)
	st, o, _ := lineOffice(t, a, "", 1)
	site, _ := Get(st.ctx, st.db, o.site.ID)
	now := store.TimeValue(time.Now().UTC())
	if err := st.tx(func(tx *store.Tx) error {
		_, err := tx.Exec(st.ctx, `INSERT INTO outbound_rules (name, prefix, strip_digits, created_at, updated_at) VALUES ('outside 9', '9', 1, ?, ?)`, now, now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.svc.CheckLineTest(st.ctx, st.db, site, "9112"); err != ErrLineTestNumber {
		t.Errorf("CheckLineTest(9112) with outside-line 9 = %v, want ErrLineTestNumber", err)
	}
}
