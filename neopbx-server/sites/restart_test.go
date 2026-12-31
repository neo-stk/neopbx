package sites

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// wire is the line between a gateway and the server's QUIC port: it can stand
// still, lose packets and take its time, and it leads to another server once
// that one has started.
type wire struct {
	conn *net.UDPConn

	mu    sync.Mutex
	to    netip.AddrPort
	cut   bool
	loss  float64
	delay time.Duration
	ends  map[netip.AddrPort]*net.UDPConn
}

func newWire(t *testing.T, port int) *wire {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	w := &wire{conn: c, ends: map[netip.AddrPort]*net.UDPConn{}}
	w.leadTo(port)
	t.Cleanup(func() {
		c.Close()
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, e := range w.ends {
			e.Close()
		}
	})
	go w.run()
	return w
}

func (w *wire) port() int { return w.conn.LocalAddr().(*net.UDPAddr).Port }

func (w *wire) leadTo(port int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.to = netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port))
}

func (w *wire) set(f func(w *wire)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f(w)
}

// pass sends a packet on, as the line is at the moment.
func (w *wire) pass(b []byte, send func([]byte)) {
	w.mu.Lock()
	lost, delay := w.cut || rand.Float64() < w.loss, w.delay
	w.mu.Unlock()
	if lost {
		return
	}
	b = append([]byte(nil), b...)
	time.AfterFunc(delay, func() {
		w.mu.Lock()
		lost := w.cut
		w.mu.Unlock()
		if !lost { // also what was on its way
			send(b)
		}
	})
}

func (w *wire) run() {
	buf := make([]byte, 65536)
	for {
		n, from, err := w.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		w.mu.Lock()
		end := w.ends[from]
		if end == nil {
			if end, err = net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}); err != nil {
				w.mu.Unlock()
				return
			}
			w.ends[from] = end
			go func() {
				buf := make([]byte, 65536)
				for {
					n, err := end.Read(buf)
					if err != nil {
						return
					}
					w.pass(buf[:n], func(b []byte) { w.conn.WriteToUDPAddrPort(b, from) })
				}
			}()
		}
		w.mu.Unlock()
		w.pass(buf[:n], func(b []byte) {
			w.mu.Lock()
			to := w.to
			w.mu.Unlock()
			end.WriteToUDPAddrPort(b, to)
		})
	}
}

// wired is an office whose tunnel runs over a wire.
func wired(t *testing.T) (*stack, *office, *wire) {
	t.Helper()
	st := newStack(t, true)
	w := newWire(t, st.quicPort)
	st.svc.SetTunnelPort(w.port())
	o := st.office(t)
	if got := o.gw.Status().Transport; got != "quic" {
		t.Fatalf("the tunnel runs over %s", got)
	}
	return st, o, w
}

// again starts the server's end anew behind the wire.
func (st *stack) again(t *testing.T, w *wire) {
	t.Helper()
	addr := st.https.Listener.Addr().String()
	st.start(t, addr, 0)
	st.svc.SetTunnelPort(w.port())
	w.leadTo(st.quicPort)
}

func (st *stack) back(t *testing.T, o *office, limit time.Duration) {
	t.Helper()
	start := time.Now()
	waitFor(t, "the gateway is back", func() bool { return st.svc.State(o.site.ID).Connected && o.gw.Status().Connected })
	if took := time.Since(start); took > limit {
		t.Errorf("the gateway was back after %s, want at most %s", took, limit)
	}
}

// gets reads what Asterisk gets next, in any order, and answers a CANCEL.
func (st *stack) gets(t *testing.T, want ...string) {
	t.Helper()
	var got []string
	for range want {
		m, from := st.asteriskRead(t)
		got = append(got, m.Method+" "+m.CallID())
		if m.Method == "CANCEL" {
			st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 200, "", "")), from)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("Asterisk got %q, want %q", got, want)
	}
}

// dial has a phone call 112 with a Call-ID of its own, and call any number.
func (p *phone) dial(callID string) { p.call("112", callID) }

func (p *phone) call(number, callID string) {
	p.send(invite(p.sip.LocalAddr().String(), p.user, number, callID, 1, sdp("127.0.0.3", p.rtp.LocalAddr().(*net.UDPAddr).Port)))
}

// refused reads the 503 of a call, which has to come within limit.
func (p *phone) refused(callID string, limit time.Duration) {
	p.t.Helper()
	start := time.Now()
	for {
		m := p.read()
		if m.CallID() != callID || m.Status == 100 {
			continue
		}
		if took := time.Since(start); m.Status != 503 || took > limit {
			p.t.Fatalf("the phone heard %d after %s, want 503 within %s", m.Status, took, limit)
		}
		return
	}
}

// atOnce is what a busy machine gets for something that waits for nothing.
const atOnce = 1500 * time.Millisecond

// A server that stops says goodbye. Its gateway answers the phones with 503 at
// once, also a call the server had not answered yet; an emergency call waits two
// seconds for the server to be back. The gateway is back as soon as the server
// answers again, over QUIC and over the WebSocket (#3209).
func TestAServerThatStopsSaysGoodbye(t *testing.T) {
	for _, transport := range []string{"quic", "websocket"} {
		t.Run(transport, func(t *testing.T) {
			t.Parallel()
			var st *stack
			var o *office
			var w *wire
			if transport == "quic" {
				st, o, w = wired(t)
			} else {
				st = newStack(t, false)
				o = st.office(t)
			}
			ph, sos := newPhone(t, o, o.mine), newPhone(t, o, o.mine)
			ph.call("202", "before")
			sos.dial("before-112")
			st.gets(t, "INVITE before", "INVITE before-112")
			gone := time.Now()
			st.svc.Stop()
			ph.refused("before", atOnce)
			// The phone sends its INVITE again, and the ACK of the refusal
			ph.call("202", "before")
			ph.refused("before", atOnce)
			ph.call("202", "while-down")
			ph.refused("while-down", atOnce)
			sos.refused("before-112", 5*time.Second)
			if took := time.Since(gone); took < 1900*time.Millisecond {
				t.Errorf("112 was refused after %s", took)
			}
			sos.dial("while-down-112")
			sos.refused("while-down-112", atOnce)
			st.down()
			st.https.CloseClientConnections()
			st.https.Close()
			if w != nil {
				st.again(t, w)
			} else {
				st.start(t, st.https.Listener.Addr().String(), 0)
			}
			st.back(t, o, 5*time.Second)
			if got := o.gw.Status().Transport; got != transport {
				t.Errorf("the tunnel is back over %s", got)
			}
			// Asterisk had the first calls, and their phones gave up
			st.gets(t, "CANCEL before", "CANCEL before-112")
			ph.call("202", "after")
			st.gets(t, "INVITE after")
		})
	}
}

// A server that is back within two seconds of its goodbye gets the emergency
// call that was dialled in between, and no phone hears a 503 for it (#3209).
func TestAnEmergencyCallWaitsOutAShortStop(t *testing.T) {
	st, o, w := wired(t)
	ph := newPhone(t, o, o.mine)
	st.svc.Stop()
	waitFor(t, "the goodbye is heard", func() bool { return !o.gw.Status().Connected })
	ph.dial("in-between")
	st.down()
	st.https.CloseClientConnections()
	st.https.Close()
	st.again(t, w)
	m, from := st.asteriskRead(t)
	if m.Method != "INVITE" || m.CallID() != "in-between" {
		t.Fatalf("Asterisk got %s %s", m.Method, m.CallID())
	}
	st.asterisk.WriteToUDPAddrPort([]byte(reply(m, 180, "", "")), from)
	if m := ph.read(); m.Status != 180 {
		t.Errorf("the phone heard %d", m.Status)
	}
}

// A server that vanishes without a word, as with a power cut: ordinary calls
// hear 503 after twelve seconds of silence, 112 never does while it may only be
// the line, and gets there once the gateway found the server again. A server
// that is back before anybody noticed says that it does not know the tunnel, and
// takes every call that waited (#3209).
func TestAServerThatVanishesIsNoticed(t *testing.T) {
	for _, away := range []time.Duration{time.Second, 16 * time.Second} {
		t.Run(fmt.Sprintf("away for %s", away), func(t *testing.T) {
			t.Parallel()
			st, o, w := wired(t)
			ph, sos := newPhone(t, o, o.mine), newPhone(t, o, o.mine)
			w.set(func(w *wire) { w.cut = true })
			st.down()
			st.https.CloseClientConnections()
			st.https.Close()
			start := time.Now()
			ph.call("202", "gap")
			sos.dial("gap-112")
			want := []string{"INVITE gap", "INVITE gap-112"}
			if away > goneAfter {
				time.Sleep(7 * time.Second)
				late := newPhone(t, o, o.mine)
				late.call("202", "late")
				late.dial("late-112")
				ph.refused("gap", 8*time.Second)
				if took := time.Since(start); took < goneAfter-time.Second {
					t.Errorf("an ordinary call was refused after %s", took)
				}
				late.refused("late", atOnce)
				late.call("202", "later")
				late.refused("later", atOnce)
				late.dial("later-112")
				// Asterisk may have the refused calls: it gets their CANCEL
				want = []string{"CANCEL gap", "CANCEL late", "INVITE gap-112", "INVITE late-112", "INVITE later-112"}
			}
			time.Sleep(time.Until(start.Add(away)))
			st.again(t, w)
			w.set(func(w *wire) { w.cut = false })
			// The phones sent them once: the gateway sends them on by itself
			st.gets(t, want...)
			st.back(t, o, 5*time.Second)
			for _, p := range []*phone{ph, sos} {
				p.sip.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
				buf := make([]byte, 65536)
				if n, _, err := p.sip.ReadFromUDPAddrPort(buf); err == nil {
					t.Errorf("a phone heard %.40q", buf[:n])
				}
			}
		})
	}
}

// goneAfter is when the gateway gives a silent server up for ordinary calls.
const goneAfter = 12 * time.Second

// A line that stands still ends no tunnel and no call. After four seconds the
// tunnel is the same, and a 112 call dialled meanwhile gets there. After eight
// the call that is up has its sound at once, and the 112 call gets there as
// well. After sixteen an ordinary call's phone has heard 503: Asterisk, which
// answered the call long ago, gets its CANCEL, and the phone none of the answers.
// A 112 call goes on where it was (#3209).
func TestALineThatStandsStillEndsNothing(t *testing.T) {
	t.Parallel()
	st, o, w := wired(t)
	st.noSockets.Store(true) // the whole line stands still, not UDP alone
	ph := newPhone(t, o, o.mine)
	got := wanted(t, st.asterisk)
	astRTP, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer astRTP.Close()
	ph.dial("phone-1")
	call := <-got
	st.asterisk.WriteToUDPAddrPort([]byte(reply(call.m, 200, "", sdp("203.0.113.5", astRTP.LocalAddr().(*net.UDPAddr).Port))), call.from)
	taken := ph.read()
	toPhone, toAsterisk := sbc.MediaLines(call.m.Body)[0], sbc.MediaLines(taken.Body)[0]
	ph.exchange("before", astRTP, toPhone, toAsterisk)

	before := o.gw.Status().Reconnects
	w.set(func(w *wire) { w.cut = true })
	time.Sleep(4 * time.Second)
	w.set(func(w *wire) { w.cut = false })
	ph.exchange("after a short break", astRTP, toPhone, toAsterisk)
	time.Sleep(4 * time.Second)
	if n := o.gw.Status().Reconnects - before; n != 0 {
		t.Fatalf("a break of four seconds ended %d tunnels", n)
	}

	stand := func(d time.Duration, callID string) {
		w.set(func(w *wire) { w.cut = true })
		ph.dial(callID)
		time.Sleep(d - time.Second)
		ph.dial(callID) // the phone sends its INVITE again
		time.Sleep(time.Second)
		w.set(func(w *wire) { w.cut = false })
		waitFor(t, "the server is heard again", func() bool { return o.gw.Status().LastError == "" })
		ph.exchange(fmt.Sprintf("after %s", d), astRTP, toPhone, toAsterisk)
	}
	stand(8*time.Second, "phone-2")
	c := <-got
	if c.m.CallID() != "phone-2" || c.m.Method != "INVITE" {
		t.Fatalf("Asterisk got %s of %s", c.m.Method, c.m.CallID())
	}
	st.asterisk.WriteToUDPAddrPort([]byte(reply(c.m, 100, "", "")), c.from)
	if m := ph.read(); m.CallID() != "phone-2" || m.Status != 100 {
		t.Fatalf("the phone heard %d for %s, want the answer of Asterisk", m.Status, m.CallID())
	}

	// The INVITEs get there, and the line breaks before their answers are back
	sos := newPhone(t, o, o.mine)
	ph.call("202", "phone-3")
	sos.dial("phone-112")
	type wantedMessage = struct {
		m    *sbc.Message
		from netip.AddrPort
	}
	next := func(method, callID string) {
		for c := range got {
			if c.m.CallID() == callID && c.m.Method == method {
				return
			}
		}
	}
	first := map[string]wantedMessage{}
	for len(first) < 2 {
		if c := <-got; c.m.Method == "INVITE" && c.m.CallID() != "phone-2" {
			first[c.m.CallID()] = c
		}
	}
	call = first["phone-3"]
	w.set(func(w *wire) { w.cut = true })
	st.asterisk.WriteToUDPAddrPort([]byte(reply(call.m, 100, "", "")), call.from)
	time.Sleep(16 * time.Second)
	w.set(func(w *wire) { w.cut = false })
	ph.refused("phone-3", atOnce)
	next("CANCEL", "phone-3")
	emergency := first["phone-112"]
	st.asterisk.WriteToUDPAddrPort([]byte(reply(emergency.m, 200, "", sdp("203.0.113.5", astRTP.LocalAddr().(*net.UDPAddr).Port))), emergency.from)
	if m := sos.read(); m.CallID() != "phone-112" || m.Status != 200 {
		t.Errorf("the phone that called 112 heard %d for %s", m.Status, m.CallID())
	}
	for _, status := range []int{100, 180, 200, 487} {
		st.asterisk.WriteToUDPAddrPort([]byte(reply(call.m, status, "", "")), call.from)
	}
	ph.sip.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 65536)
	if n, _, err := ph.sip.ReadFromUDPAddrPort(buf); err == nil {
		t.Errorf("the phone gave the call up and got %.60q", buf[:n])
	}
	ph.exchange("after sixteen seconds", astRTP, toPhone, toAsterisk)
}

// A bad line, with a third of the packets lost each way, and the server is not
// taken for gone (#3209).
func TestALossyLineIsNoSilence(t *testing.T) {
	t.Parallel()
	_, o, w := wired(t)
	before := o.gw.Status().Reconnects
	w.set(func(w *wire) { w.loss, w.delay = 0.3, 50*time.Millisecond })
	for end := time.Now().Add(25 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if s := o.gw.Status(); s.Reconnects != before || s.LastError != "" {
			t.Fatalf("on a lossy line: %+v", s)
		}
	}
}

// A gateway the server refuses asks in rounds with growing pauses, not at full
// speed: it would be locked out as somebody who tries secrets.
func TestARefusedGatewayAsksInRounds(t *testing.T) {
	t.Parallel()
	st := newStack(t, true)
	o := st.office(t)
	if err := st.tx(func(tx *store.Tx) error { return Unpair(st.ctx, tx, o.site.ID) }); err != nil {
		t.Fatal(err)
	}
	st.svc.Drop(o.site.ID)
	time.Sleep(2500 * time.Millisecond)
	if st.svc.failed("127.0.0.1:1", false) {
		t.Fatalf("%d failed hellos in 2.5 seconds", maxFailures)
	}
	if e := o.gw.Status().LastError; !strings.Contains(e, "site_auth_failed") {
		t.Errorf("the gateway says %q", e)
	}
}

// The gateway refused a call to its phone, and Asterisk may have answered it meanwhile: the
// server ends it with the CANCEL. A phone's own CANCEL ends nothing that was answered, since
// the phone confirms the answer and hangs up itself (#3215).
func TestACallTheGatewayGaveUpEndsAtTheServer(t *testing.T) {
	st, o, w := wired(t)
	ended := make(chan string, 8)
	var tries atomic.Int32
	st.hangUp = func(_ context.Context, device, callID string, _ uint64) error {
		if tries.Add(1) == 1 {
			return errors.New("Asterisk says nothing")
		}
		ended <- device + " " + callID
		return nil
	}
	ph := newPhone(t, o, o.mine)
	ph.call("202", "given-up")
	st.gets(t, "INVITE given-up")
	st.svc.Stop()
	ph.refused("given-up", atOnce)
	st.down()
	st.https.CloseClientConnections()
	st.https.Close()
	st.again(t, w)
	st.back(t, o, 5*time.Second)
	st.gets(t, "CANCEL given-up")
	select {
	case got := <-ended:
		if want := ph.user + " given-up"; got != want {
			t.Errorf("the server ends %q, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the server does not end the call")
	}
	// Asterisk has this one, so the phone waits for its answers alone
	ph.call("202", "own")
	call, from := st.asteriskRead(t)
	for call.CallID() != "own" {
		call, from = st.asteriskRead(t)
	}
	st.asterisk.WriteToUDPAddrPort([]byte(reply(call, 100, "", "")), from)
	if m := ph.read(); m.Status != 100 {
		t.Fatalf("the phone got %d", m.Status)
	}
	// Nor when it writes the gateway's mark itself
	ph.send(strings.NewReplacer("INVITE sip", "CANCEL sip", "1 INVITE\r\n", "1 CANCEL\r\nx-neopbx-GIVEN-up :\r\n yes\r\n").Replace(invite(ph.sip.LocalAddr().String(), ph.user, "202", "own", 1, "")))
	st.gets(t, "CANCEL own")
	select {
	case got := <-ended:
		t.Errorf("the server ends %q, whose phone sent the CANCEL itself", got)
	case <-time.After(3 * givenUpAfter):
	}
}

// What the server does with a CANCEL the gateway marked, message by message.
func TestWhatAGivenUpCallEnds(t *testing.T) {
	const mark = sbc.GivenUpHeader + ": yes\r\n"
	for name, tc := range map[string]struct {
		run  func(sc *siteConn, send func(method string, seq int, more string))
		want []uint64
	}{
		"the call it is for": {func(_ *siteConn, send func(string, int, string)) {
			send("INVITE", 1, "")
			send("CANCEL", 1, mark)
		}, []uint64{1}},
		"sent twice, the call ends once": {func(_ *siteConn, send func(string, int, string)) {
			send("INVITE", 1, "")
			send("CANCEL", 1, mark)
			send("CANCEL", 1, mark)
		}, []uint64{1}},
		"the phone called again before it came": {func(_ *siteConn, send func(string, int, string)) {
			send("INVITE", 1, "")
			send("INVITE", 2, "")
			send("CANCEL", 1, mark)
		}, nil},
		"the phone calls again before the call ends": {func(_ *siteConn, send func(string, int, string)) {
			send("INVITE", 1, "")
			send("CANCEL", 1, mark)
			time.Sleep(givenUpAfter / 2)
			send("INVITE", 2, "")
		}, nil},
		"the next call is given up as well": {func(_ *siteConn, send func(string, int, string)) {
			send("INVITE", 1, "")
			send("CANCEL", 1, mark)
			send("INVITE", 2, "")
			send("CANCEL", 2, mark)
		}, []uint64{2}},
		"without the mark": {func(_ *siteConn, send func(string, int, string)) {
			send("INVITE", 1, "")
			send("CANCEL", 1, "")
		}, nil},
		"from a gateway that does not say the mark is its own": {func(sc *siteConn, send func(string, int, string)) {
			sc.mu.Lock()
			sc.line.marks = false
			sc.mu.Unlock()
			send("INVITE", 1, "")
			send("CANCEL", 1, mark)
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, o, _ := wired(t)
			var mu sync.Mutex
			var ended []uint64
			var at time.Time
			st.svc.o.HangUp = func(_ context.Context, _, _ string, seq uint64) error {
				mu.Lock()
				defer mu.Unlock()
				ended, at = append(ended, seq), time.Now()
				return nil
			}
			st.svc.mu.Lock()
			sc := st.svc.live[o.site.ID]
			st.svc.mu.Unlock()
			var cancelled time.Time
			tc.run(sc, func(method string, seq int, more string) {
				raw := strings.NewReplacer("INVITE sip", method+" sip", fmt.Sprintf("%d INVITE\r\n", seq), fmt.Sprintf("%d %s\r\n%s", seq, method, more)).
					Replace(invite("127.0.0.3:5060", fmt.Sprintf("dev-%d", o.mine), "112", "again", seq, ""))
				if method == "CANCEL" {
					cancelled = time.Now()
				}
				sc.fromGateway(sc.current(), "127.0.0.3:5060", []byte(raw))
				if m, _ := st.asteriskRead(t); m.Method != method || m.Header(sbc.GivenUpHeader) != "" {
					t.Errorf("Asterisk gets %s with the mark %q", m.Method, m.Header(sbc.GivenUpHeader))
				}
			})
			time.Sleep(3 * givenUpAfter)
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(ended, tc.want) {
				t.Fatalf("the server ends the calls of the INVITEs %v, want %v", ended, tc.want)
			}
			// Asterisk has the time to carry out the CANCEL itself
			if waited := at.Sub(cancelled); len(ended) > 0 && waited < givenUpAfter-50*time.Millisecond {
				t.Errorf("the server ends the call %s after the CANCEL", waited)
			}
		})
	}
}

// The numbers of the INVITEs are kept for the newest calls only.
func TestTheInvitesOfASiteHaveALimit(t *testing.T) {
	var i invites
	name := func(n int) invited { return invited{byte(n), byte(n >> 8), byte(n >> 16)} }
	for n := range maxInvites + 3 {
		i.note(name(n), 2)
	}
	i.note(name(maxInvites), 5)
	i.note(name(maxInvites), 4)
	if len(i.seq) != maxInvites || len(i.order) != maxInvites || i.seq[name(2)] != 0 || i.seq[name(3)] != 2 || i.seq[name(maxInvites)] != 5 {
		t.Errorf("%d and %d kept, the third has %d, the fourth %d, one sent again %d", len(i.seq), len(i.order), i.seq[name(2)], i.seq[name(3)], i.seq[name(maxInvites)])
	}
}
