package sipws

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
)

// fakeCalls is the engine's side of a move.
type fakeCalls struct {
	mu        sync.Mutex
	down      bool
	failsafe  bool
	inCall    map[string]bool
	moving    []string
	moved     []string
	movingErr error
}

func (f *fakeCalls) Connected() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.down
}

func (f *fakeCalls) FailsafeCallsUp(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failsafe, nil
}

func (f *fakeCalls) DeviceMoving(_ context.Context, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.inCall[id] {
		return false, nil
	}
	f.moving = append(f.moving, id)
	return true, nil
}

func (f *fakeCalls) DeviceMoved(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.moved = append(f.moved, id)
	return nil
}

func (f *fakeCalls) set(fn func(*fakeCalls)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeCalls) counts() (moving, moved int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.moving), len(f.moved)
}

// parkingKeeperAt is keeperAt with the keeper's park.
func parkingKeeperAt(t *testing.T, ast *fakeAsterisk, socket, version string, park time.Duration) *sipkeep.Keeper {
	t.Helper()
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	k := &sipkeep.Keeper{Upstream: ast.url(), PeerUID: os.Getuid(), Logf: t.Logf, Version: version, ParkFor: park}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = k.Serve(ctx, ln); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	time.Sleep(5 * time.Millisecond)
	return k
}

// registered is Asterisk's acceptance of web1's REGISTER for 300 seconds.
const registered = "SIP/2.0 200 OK\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: <sip:dev-web1@pbx.example>;tag=b\r\nCall-ID: c\r\nCSeq: 1 REGISTER\r\nContact: <sip:dev-web1@client.invalid;transport=ws>;expires=300\r\n\r\n"

// registerWeb1 opens web1's socket and registers it.
func registerWeb1(t *testing.T, r *rig) *websocket.Conn {
	t.Helper()
	c := dialWeb1(t, r)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.ast.last().Write(ctx, websocket.MessageText, []byte(registered)); err != nil {
		t.Fatal(err)
	}
	if _, got, err := c.Read(ctx); err != nil || string(got) != registered {
		t.Fatalf("the browser got %q, %v", got, err)
	}
	return c
}

// moveRig is web1 registered on the keeper at base in the server's
// second minute, a newer keeper at base-b, and the old one drained. The
// old keeper parks for park.
type moveRig struct {
	*rig
	clk          *clock
	calls        *fakeCalls
	old, newer   *sipkeep.Keeper
	base         string
	c            *websocket.Conn
	stopMovement context.CancelFunc
}

func newMoveRig(t *testing.T, park time.Duration) *moveRig {
	t.Helper()
	r, base, clk := twoKeeperRigWithClock(t)
	m := &moveRig{rig: r, clk: clk, calls: &fakeCalls{inCall: map[string]bool{}}, base: base}
	m.old = parkingKeeperAt(t, r.ast, base, "test", park)
	clk.advance(2 * time.Minute)
	m.c = registerWeb1(t, r)
	m.newer = keeperAt(t, r.ast, base+"-b", "test")
	if _, err := sipkeep.Drain(context.Background(), base); err != nil {
		t.Fatal(err)
	}
	r.proxy.moveEvery = 20 * time.Millisecond
	r.proxy.moveApart = 10 * time.Millisecond
	return m
}

// start lets the server move devices.
func (m *moveRig) start() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.proxy.MoveFromOldKeepers(ctx, m.calls); close(done) }()
	m.t.Cleanup(func() { cancel(); <-done })
	m.stopMovement = cancel
}

// linkOf is the device's open socket.
func linkOf(t *testing.T, p *Proxy, device string) *link {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.open[device]
	if l == nil {
		t.Fatalf("%s has no open socket", device)
	}
	return l
}

// stays checks that the device's socket is not moved within 300 ms.
func stays(t *testing.T, p *Proxy, device, what string) {
	t.Helper()
	l := linkOf(t, p, device)
	time.Sleep(300 * time.Millisecond)
	if l.moved.Load() {
		t.Fatal(what)
	}
}

// quiet lets web1's socket go quiet long enough to move.
func (m *moveRig) quiet() { m.clk.advance(moveQuiet + time.Second) }

// An idle device on a drained keeper moves: the engine hears of it first,
// the keeper parks its connection, the client gets 4013, and its new
// socket goes to the newer keeper. Once Asterisk accepts its REGISTER
// there, the engine hears the move ended, and the old keeper ends empty
// when the park runs out.
func TestAnIdleDeviceMovesOffADrainedKeeper(t *testing.T) {
	m := newMoveRig(t, 300*time.Millisecond)
	m.quiet()
	m.start()
	if code := closeCode(t, m.c); code != CloseMoved {
		t.Fatalf("the client's socket ended with %d, want %d", code, CloseMoved)
	}
	if moving, _ := m.calls.counts(); moving != 1 {
		t.Fatalf("the engine heard of %d moves before the close", moving)
	}
	waitFor(t, func() bool { return m.proxy.Open() == 0 })
	c := registerWeb1(t, m.rig)
	if m.newer.Held() != 1 {
		t.Fatalf("the moved device's socket went elsewhere: newer %d", m.newer.Held())
	}
	waitFor(t, func() bool { _, moved := m.calls.counts(); return moved == 1 })
	// The old keeper's park runs out; it held nothing else, so it ends
	waitFor(t, func() bool { return !sipkeep.Answering(m.base) })
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// A client that does not know 4013 comes back late. After 1 or 8
// seconds, within the park and without a call to its old contact, it
// still goes to the newer keeper.
func TestALateClientWithoutACallGoesToTheNewerKeeper(t *testing.T) {
	for _, after := range []time.Duration{time.Second, 8 * time.Second} {
		t.Run(after.String(), func(t *testing.T) {
			m := newMoveRig(t, time.Minute)
			m.quiet()
			m.start()
			if code := closeCode(t, m.c); code != CloseMoved {
				t.Fatalf("close %d", code)
			}
			waitFor(t, func() bool { return m.proxy.Open() == 0 && m.old.Held() == 1 })
			m.clk.advance(after)
			c := registerWeb1(t, m.rig)
			if m.newer.Held() != 1 {
				t.Fatalf("the client back after %s did not go to the newer keeper", after)
			}
			// It came back after the engine's own wait, so the engine is
			// told again it moves, and that the move ended
			waitFor(t, func() bool { moving, moved := m.calls.counts(); return moving == 2 && moved == 1 })
			_ = c.Close(websocket.StatusNormalClosure, "")
		})
	}
}

// A call went to the device's old contact while it was away: it goes
// back to the old keeper, which hands the call over, and the move
// counts as failed. The next try waits ten minutes, the one after that
// thirty, and then the device stays until the server's next start.
func TestADeviceWithACallGoesBackAndTheMoveIsRetriedLater(t *testing.T) {
	m := newMoveRig(t, time.Minute)
	m.quiet()
	m.start()
	for try := 1; try <= 3; try++ {
		if code := closeCode(t, m.c); code != CloseMoved {
			t.Fatalf("try %d: close %d", try, code)
		}
		waitFor(t, func() bool { return m.proxy.Open() == 0 && m.old.Held() == 1 })
		m.calls.set(func(f *fakeCalls) { f.inCall["web1"] = true })
		m.clk.advance(8 * time.Second)
		m.c = dialWeb1(t, m.rig)
		if m.old.Held() != 1 || m.newer.Held() != 0 {
			t.Fatalf("try %d: the device with a call did not go back: old %d, newer %d", try, m.old.Held(), m.newer.Held())
		}
		m.calls.set(func(f *fakeCalls) { f.inCall["web1"] = false })
		// Asterisk accepts its refresh on the old keeper
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := m.ast.last().Write(ctx, websocket.MessageText, []byte(registered)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := m.c.Read(ctx); err != nil {
			t.Fatal(err)
		}
		cancel()
		m.quiet()
		if try == 3 {
			break
		}
		// Registered and quiet, but the retry waits
		wait := moveRetries[try-1]
		m.clk.advance(wait - time.Minute)
		refreshed(t, m)
		stays(t, m.proxy, "web1", fmt.Sprintf("try %d: the device moved again before %s", try, wait))
		m.clk.advance(time.Minute)
	}
	stays(t, m.proxy, "web1", "the device moved a fourth time")
	_ = m.c.Close(websocket.StatusNormalClosure, "")
}

// refreshed has Asterisk accept a refresh of web1's REGISTER now.
func refreshed(t *testing.T, m *moveRig) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	send(t, m.c, register("dev-web1"))
	m.waitArrived(register("dev-web1"))
	if err := m.ast.last().Write(ctx, websocket.MessageText, []byte(registered)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.c.Read(ctx); err != nil {
		t.Fatal(err)
	}
	m.quiet()
}

// A client that comes back after the park ran out (35 s) has nothing
// left on the old keeper and goes to the newer one.
func TestAClientBackAfterTheParkGoesToTheNewerKeeper(t *testing.T) {
	m := newMoveRig(t, 300*time.Millisecond)
	m.quiet()
	m.start()
	if code := closeCode(t, m.c); code != CloseMoved {
		t.Fatalf("close %d", code)
	}
	waitFor(t, func() bool { return m.proxy.Open() == 0 })
	m.clk.advance(35 * time.Second)
	waitFor(t, func() bool { return m.old.Held() == 0 })
	c := registerWeb1(t, m.rig)
	if m.newer.Held() != 1 {
		t.Fatal("the client back after the park did not go to the newer keeper")
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// What keeps a device where it is: a request without its answer, a
// message in the last two seconds, a REGISTER refresh that may be due
// within five seconds or none seen, a call (the engine says no), an
// engine without Asterisk or with calls in the failsafe, and the
// server's first minute.
func TestABusyDeviceDoesNotMove(t *testing.T) {
	cases := []struct {
		name string
		set  func(m *moveRig)
	}{
		{"request waits", func(m *moveRig) {
			send(t, m.c, "OPTIONS sip:pbx.example SIP/2.0\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: <sip:dev-web1@pbx.example>\r\nCall-ID: o\r\nCSeq: 7 OPTIONS\r\n\r\n")
			m.waitArrived("OPTIONS sip:pbx.example SIP/2.0\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: <sip:dev-web1@pbx.example>\r\nCall-ID: o\r\nCSeq: 7 OPTIONS\r\n\r\n")
			m.quiet()
		}},
		{"refresh due", func(m *moveRig) { m.clk.advance(150*time.Second - 5*time.Second) }},
		{"in a call", func(m *moveRig) { m.quiet(); m.calls.set(func(f *fakeCalls) { f.inCall["web1"] = true }) }},
		{"no Asterisk", func(m *moveRig) { m.quiet(); m.calls.set(func(f *fakeCalls) { f.down = true }) }},
		{"failsafe", func(m *moveRig) { m.quiet(); m.calls.set(func(f *fakeCalls) { f.failsafe = true }) }},
		{"not quiet", func(m *moveRig) {}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMoveRig(t, time.Minute)
			tc.set(m)
			m.start()
			stays(t, m.proxy, "web1", "the device moved")
			_ = m.c.Close(websocket.StatusNormalClosure, "")
		})
	}
	t.Run("first minute", func(t *testing.T) {
		m := newMoveRig(t, time.Minute)
		m.quiet()
		m.proxy.started = m.proxy.now().Add(-legacyKeeperFirst + 10*time.Second)
		m.start()
		stays(t, m.proxy, "web1", "the device moved in the server's first minute")
		_ = m.c.Close(websocket.StatusNormalClosure, "")
	})
	t.Run("no newer keeper", func(t *testing.T) {
		r, base, clk := twoKeeperRigWithClock(t)
		keeperAt(t, r.ast, base, "test")
		clk.advance(2 * time.Minute)
		c := registerWeb1(t, r)
		if _, err := sipkeep.Drain(context.Background(), base); err != nil {
			t.Fatal(err)
		}
		clk.advance(moveQuiet + time.Second)
		r.proxy.moveEvery = 20 * time.Millisecond
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go r.proxy.MoveFromOldKeepers(ctx, &fakeCalls{inCall: map[string]bool{}})
		stays(t, r.proxy, "web1", "the device moved with no keeper to go to")
		_ = c.Close(websocket.StatusNormalClosure, "")
	})
}

// A device on a keeper from before #2319 moves once a newer keeper runs,
// although that keeper is not drained: it cannot be updated otherwise.
func TestADeviceMovesOffAKeeperFromBeforeTheSlots(t *testing.T) {
	r, base, clk := twoKeeperRigWithClock(t)
	old := legacyKeeperAt(t, r.ast, base)
	c := registerWeb1(t, r)
	if old.Held() != 1 {
		t.Fatal("web1 is not on the old keeper")
	}
	newer := keeperAt(t, r.ast, base+"-b", "test")
	clk.advance(2*time.Minute + moveQuiet)
	calls := &fakeCalls{inCall: map[string]bool{}}
	r.proxy.moveEvery = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.proxy.MoveFromOldKeepers(ctx, calls)
	if code := closeCode(t, c); code != CloseMoved {
		t.Fatalf("close %d", code)
	}
	waitFor(t, func() bool { return r.proxy.Open() == 0 })
	c = registerWeb1(t, r)
	if newer.Held() != 1 {
		t.Fatalf("web1 did not go to the newer keeper: newer %d", newer.Held())
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// The old keeper cannot say it holds the device's connection: the server
// remembers it parked there, so a device a call went to meanwhile goes
// back to it.
func TestADeviceWithACallGoesBackToAKeeperFromBeforeTheSlots(t *testing.T) {
	r, base, clk := twoKeeperRigWithClock(t)
	old := legacyKeeperAt(t, r.ast, base)
	c := registerWeb1(t, r)
	newer := keeperAt(t, r.ast, base+"-b", "test")
	clk.advance(2*time.Minute + moveQuiet)
	calls := &fakeCalls{inCall: map[string]bool{}}
	r.proxy.moveEvery = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.proxy.MoveFromOldKeepers(ctx, calls)
	if code := closeCode(t, c); code != CloseMoved {
		t.Fatalf("close %d", code)
	}
	waitFor(t, func() bool { return r.proxy.Open() == 0 && old.Held() == 1 })
	calls.set(func(f *fakeCalls) { f.inCall["web1"] = true })
	clk.advance(8 * time.Second)
	c = dialWeb1(t, r)
	if old.Held() != 1 || newer.Held() != 0 {
		t.Fatalf("web1 with a call did not go back: old %d, newer %d", old.Held(), newer.Held())
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// The SIP the server follows of a socket.
func TestTheSocketKnowsWhenItsDeviceIsIdle(t *testing.T) {
	var s sipState
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	if s.idle(at) {
		t.Fatal("idle before any REGISTER")
	}
	reg := strings.Replace(register("dev-web1"), "\r\n\r\n", "\r\nExpires: 600\r\n\r\n", 1)
	s.saw([]byte(reg), true, at)
	if s.idle(at.Add(time.Minute)) {
		t.Fatal("idle while the REGISTER waits")
	}
	ok := "SIP/2.0 200 OK\r\nCall-ID: c\r\nCSeq: 1 REGISTER\r\nExpires: 600\r\nContact: <sip:x@y;transport=ws>;expires=120\r\n\r\n"
	if !s.saw([]byte(ok), false, at) {
		t.Fatal("the acceptance was not seen")
	}
	if s.idle(at.Add(time.Second)) {
		t.Fatal("idle within two seconds of a message")
	}
	if !s.idle(at.Add(3 * time.Second)) {
		t.Fatal("not idle after the REGISTER")
	}
	// The Contact's 120 s, not the header's 600: a refresh may be due
	// from 60 s on
	if s.idle(at.Add(55 * time.Second)) {
		t.Fatal("idle within five seconds of a refresh that may be due")
	}
	s.saw([]byte("\r\n\r\n"), true, at.Add(30*time.Second))
	if !s.idle(at.Add(31 * time.Second)) {
		t.Fatal("a keep-alive counts as a message")
	}
	invite := "INVITE sip:dev-web1@x SIP/2.0\r\nCall-ID: i\r\nCSeq: 2 INVITE\r\n\r\n"
	s.saw([]byte(invite), false, at.Add(31*time.Second))
	s.saw([]byte("SIP/2.0 180 Ringing\r\nCall-ID: i\r\nCSeq: 2 INVITE\r\n\r\n"), true, at.Add(31*time.Second))
	if s.idle(at.Add(40 * time.Second)) {
		t.Fatal("idle while an INVITE to it rings")
	}
	s.saw([]byte("SIP/2.0 486 Busy Here\r\nCall-ID: i\r\nCSeq: 2 INVITE\r\n\r\n"), true, at.Add(32*time.Second))
	s.saw([]byte("ACK sip:dev-web1@x SIP/2.0\r\nCall-ID: i\r\nCSeq: 2 ACK\r\n\r\n"), false, at.Add(32*time.Second))
	if !s.idle(at.Add(40 * time.Second)) {
		t.Fatal("not idle after the INVITE's final answer and its ACK")
	}
	s.saw([]byte("REGISTER sip:x SIP/2.0\r\nCall-ID: c\r\nCSeq: 3 REGISTER\r\n\r\n"), true, at.Add(41*time.Second))
	s.saw([]byte("SIP/2.0 200 OK\r\nCall-ID: c\r\nCSeq: 3 REGISTER\r\nContact: <sip:x@y>;expires=0\r\n\r\n"), false, at.Add(41*time.Second))
	if s.idle(at.Add(45 * time.Second)) {
		t.Fatal("idle after an unregister")
	}
}
