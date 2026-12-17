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

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
)

// fakeCalls is the engine's side of a move. onMoving and onMoved run
// when the engine is told, before it answers.
type fakeCalls struct {
	mu       sync.Mutex
	down     bool
	failsafe bool
	upSince  time.Time
	inCall   map[string]bool
	moving   []string
	moved    []string
	onMoving func(id string)
	onMoved  func(id string)
}

func (f *fakeCalls) Connected() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.down
}

func (f *fakeCalls) UpSince() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return time.Time{}
	}
	return f.upSince
}

func (f *fakeCalls) FailsafeCallsUp(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failsafe, nil
}

func (f *fakeCalls) DeviceMoving(_ context.Context, id string) (bool, error) {
	f.mu.Lock()
	hook := f.onMoving
	if f.inCall[id] {
		f.mu.Unlock()
		return false, nil
	}
	f.moving = append(f.moving, id)
	f.mu.Unlock()
	if hook != nil {
		hook(id)
	}
	return true, nil
}

func (f *fakeCalls) DeviceMoved(_ context.Context, id string) error {
	f.mu.Lock()
	hook := f.onMoved
	f.moved = append(f.moved, id)
	f.mu.Unlock()
	if hook != nil {
		hook(id)
	}
	return nil
}

// readyToMove makes r's server one that moves: its start and the engine's
// connection two hours back, its rounds quick. It returns the engine.
func readyToMove(r *rig, clk *clock) *fakeCalls {
	r.proxy.started = clk.now().Add(-2 * time.Hour)
	r.proxy.moveEvery = 20 * time.Millisecond
	r.proxy.moveApart = 10 * time.Millisecond
	r.proxy.registerWait = 300 * time.Millisecond
	return &fakeCalls{inCall: map[string]bool{}, upSince: clk.now().Add(-2 * time.Hour)}
}

func (f *fakeCalls) DeviceInCall(_ context.Context, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inCall[id], nil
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
var registered = registeredFor("dev-web1")

func registeredFor(user string) string {
	return "SIP/2.0 200 OK\r\nFrom: <sip:" + user + "@pbx.example>;tag=a\r\nTo: <sip:" + user + "@pbx.example>;tag=b\r\nCall-ID: c\r\nCSeq: 1 REGISTER\r\nContact: <sip:" + user + "@client.invalid;transport=ws>;expires=300\r\n\r\n"
}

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
	m := &moveRig{rig: r, clk: clk, base: base}
	m.old = parkingKeeperAt(t, r.ast, base, "test", park)
	clk.advance(2 * time.Minute)
	m.c = registerWeb1(t, r)
	m.newer = keeperAt(t, r.ast, base+"-b", "test")
	if _, err := sipkeep.Drain(context.Background(), base); err != nil {
		t.Fatal(err)
	}
	m.calls = readyToMove(r, clk)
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

// refreshedOn has Asterisk accept a refresh of web1's REGISTER on c now
// and lets the socket go quiet.
func refreshedOn(t *testing.T, r *rig, c *websocket.Conn, clk *clock) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	send(t, c, register("dev-web1"))
	r.waitArrived(register("dev-web1"))
	if err := r.ast.last().Write(ctx, websocket.MessageText, []byte(registered)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Read(ctx); err != nil {
		t.Fatal(err)
	}
	clk.advance(moveQuiet + time.Second)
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
// engine without Asterisk or with calls in the failsafe, and the hour
// after the server's start, after the engine's last connect and after a
// call seen in the failsafe.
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
	hour := []struct {
		name string
		set  func(t *testing.T, m *moveRig)
	}{
		{"server's start", func(t *testing.T, m *moveRig) { m.proxy.started = m.clk.now().Add(-59 * time.Minute) }},
		{"engine's connect", func(t *testing.T, m *moveRig) {
			m.calls.set(func(f *fakeCalls) { f.upSince = m.clk.now().Add(-59 * time.Minute) })
		}},
		{"failsafe call", func(t *testing.T, m *moveRig) {
			// A round sees a call in the failsafe; it is over a minute later
			m.calls.set(func(f *fakeCalls) { f.failsafe = true })
			m.start()
			waitFor(t, func() bool {
				m.proxy.moveMu.Lock()
				defer m.proxy.moveMu.Unlock()
				return !m.proxy.failsafeSeen.IsZero()
			})
			m.calls.set(func(f *fakeCalls) { f.failsafe = false })
			m.clk.advance(59 * time.Minute)
			refreshedOn(t, m.rig, m.c, m.clk)
		}},
	}
	for _, tc := range hour {
		t.Run("within the hour after the "+tc.name, func(t *testing.T) {
			m := newMoveRig(t, time.Minute)
			m.quiet()
			tc.set(t, m)
			if tc.name != "failsafe call" {
				m.start()
			}
			stays(t, m.proxy, "web1", "the device moved within the hour after the "+tc.name)
			_ = m.c.Close(websocket.StatusNormalClosure, "")
		})
	}
	t.Run("an emergency call 59 minutes ago", func(t *testing.T) {
		m := newMoveRig(t, time.Minute)
		db := storetest.Migrated(t)
		ended := m.clk.now().Add(-59 * time.Minute)
		if _, err := db.Exec(context.Background(), `INSERT INTO calls (id, department_id, direction, from_device_id, emergency, started_at, ended_at)
			VALUES ('c-112', 1, 'outbound', 'web1', 1, ?, ?)`, store.TimeValue(ended.Add(-time.Minute)), store.TimeValue(ended)); err != nil {
			t.Fatal(err)
		}
		m.proxy.d.Store = db
		m.quiet()
		m.start()
		stays(t, m.proxy, "web1", "the device moved within the hour after its emergency call")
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
		calls := readyToMove(r, clk)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go r.proxy.MoveFromOldKeepers(ctx, calls)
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
	calls := readyToMove(r, clk)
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
	calls := readyToMove(r, clk)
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
	// An OPTIONS the client never answers is over after timer B
	s.saw([]byte("OPTIONS sip:dev-web1@x SIP/2.0\r\nCall-ID: o\r\nCSeq: 5 OPTIONS\r\n\r\n"), false, at.Add(36*time.Second))
	if s.idle(at.Add(40 * time.Second)) {
		t.Fatal("idle while an OPTIONS to it waits")
	}
	s.idle(at.Add(36*time.Second + timerB + time.Second))
	if len(s.fromServer) != 0 {
		t.Fatal("an OPTIONS the client never answers keeps the device for good")
	}
	s.saw([]byte("REGISTER sip:x SIP/2.0\r\nCall-ID: c\r\nCSeq: 3 REGISTER\r\n\r\n"), true, at.Add(41*time.Second))
	s.saw([]byte("SIP/2.0 200 OK\r\nCall-ID: c\r\nCSeq: 3 REGISTER\r\nContact: <sip:x@y>;expires=0\r\n\r\n"), false, at.Add(41*time.Second))
	if s.idle(at.Add(45 * time.Second)) {
		t.Fatal("idle after an unregister")
	}
}

// registerWeb2 opens web2's socket and registers it.
func registerWeb2(t *testing.T, r *rig) *websocket.Conn {
	t.Helper()
	c, status := r.dial("account-2", "web2")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c, register("dev-web2"))
	r.waitArrived(register("dev-web2"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.ast.last().Write(ctx, websocket.MessageText, []byte(registeredFor("dev-web2"))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Read(ctx); err != nil {
		t.Fatal(err)
	}
	return c
}

// The engine's connection and the failsafe are checked before each move,
// not once a round: a round can last minutes (review 109).
func TestEachMoveChecksTheEngineAndTheFailsafeAgain(t *testing.T) {
	for _, what := range []string{"no Asterisk", "failsafe"} {
		t.Run(what, func(t *testing.T) {
			r, base, clk := twoKeeperRigWithClock(t)
			keeperAt(t, r.ast, base, "test")
			clk.advance(2 * time.Minute)
			c1 := registerWeb1(t, r)
			c2 := registerWeb2(t, r)
			keeperAt(t, r.ast, base+"-b", "test")
			if _, err := sipkeep.Drain(context.Background(), base); err != nil {
				t.Fatal(err)
			}
			clk.advance(moveQuiet + time.Second)
			calls := readyToMove(r, clk)
			// The engine loses Asterisk, or the failsafe gets a call, as the
			// first device moves
			calls.onMoving = func(string) {
				calls.set(func(f *fakeCalls) {
					if what == "failsafe" {
						f.failsafe = true
					} else {
						f.down = true
					}
				})
			}
			l2 := linkOf(t, r.proxy, "web2")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go r.proxy.MoveFromOldKeepers(ctx, calls)
			if code := closeCode(t, c1); code != CloseMoved {
				t.Fatalf("close %d", code)
			}
			time.Sleep(800 * time.Millisecond)
			if l2.moved.Load() {
				t.Fatal("the second device moved after the first move's checks failed")
			}
			_ = c2.Close(websocket.StatusNormalClosure, "")
		})
	}
}

// A device whose socket ended since the round listed it is skipped: its
// state is frozen and may look idle (review 109).
func TestASocketThatEndedDoesNotMove(t *testing.T) {
	m := newMoveRig(t, time.Minute)
	m.quiet()
	l := linkOf(t, m.proxy, "web1")
	_ = m.c.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { return m.proxy.Open() == 0 })
	if m.proxy.mayMove(context.Background(), candidate{"web1", l}) {
		t.Fatal("a socket that ended may move")
	}
	if m.proxy.moveAway("web1", l) {
		t.Fatal("a socket that ended was moved")
	}
}

// The engine hears of the move before anything closes; a request of the
// client that comes after the checks stops the move, and the engine
// hears it ended (review 109).
func TestTheEngineHearsFirstAndALastRequestStopsTheMove(t *testing.T) {
	t.Run("engine first", func(t *testing.T) {
		m := newMoveRig(t, time.Minute)
		m.quiet()
		l := linkOf(t, m.proxy, "web1")
		closedFirst := make(chan bool, 1)
		m.calls.onMoving = func(string) { closedFirst <- l.moved.Load() || l.over.Load() }
		m.start()
		if code := closeCode(t, m.c); code != CloseMoved {
			t.Fatalf("close %d", code)
		}
		if <-closedFirst {
			t.Fatal("the socket closed before the engine heard of the move")
		}
	})
	t.Run("a last request", func(t *testing.T) {
		m := newMoveRig(t, time.Minute)
		m.quiet()
		options := "OPTIONS sip:pbx.example SIP/2.0\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: <sip:dev-web1@pbx.example>\r\nCall-ID: last\r\nCSeq: 9 OPTIONS\r\n\r\n"
		once := sync.Once{}
		m.calls.onMoving = func(string) {
			once.Do(func() {
				send(t, m.c, options)
				m.waitArrived(options)
			})
		}
		l := linkOf(t, m.proxy, "web1")
		m.start()
		waitFor(t, func() bool { _, moved := m.calls.counts(); return moved >= 1 })
		if l.moved.Load() {
			t.Fatal("the device moved although its request came after the checks")
		}
		_ = m.c.Close(websocket.StatusNormalClosure, "")
	})
}

// The client gets the REGISTER's answer before the engine hears that the
// move ended and sends a held call to the new contact (review 109).
func TestTheRegisterAnswerReachesTheClientBeforeTheEngine(t *testing.T) {
	m := newMoveRig(t, time.Minute)
	m.quiet()
	got := make(chan struct{})
	lateEngine := make(chan bool, 1)
	m.calls.onMoved = func(string) {
		select {
		case <-got:
			lateEngine <- false
		case <-time.After(2 * time.Second):
			lateEngine <- true
		}
	}
	m.start()
	if code := closeCode(t, m.c); code != CloseMoved {
		t.Fatalf("close %d", code)
	}
	waitFor(t, func() bool { return m.proxy.Open() == 0 })
	c := dialWeb1(t, m.rig)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.ast.last().Write(ctx, websocket.MessageText, []byte(registered)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Read(ctx); err != nil {
		t.Fatal(err)
	}
	close(got)
	if <-lateEngine {
		t.Fatal("the engine heard of the move's end before the client had the REGISTER's answer")
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// A REGISTER on the new keeper that Asterisk does not answer in time is a
// failed move: the new socket closes, the client comes back to the old
// keeper inside its park, and a call that went to the old contact
// meanwhile reaches it (review 109).
func TestARegisterWithoutAnswerSendsTheDeviceBackToItsCall(t *testing.T) {
	m := newMoveRig(t, time.Minute)
	m.quiet()
	m.start()
	if code := closeCode(t, m.c); code != CloseMoved {
		t.Fatalf("close %d", code)
	}
	waitFor(t, func() bool { return m.proxy.Open() == 0 && m.old.Held() == 1 })
	oldConn := m.ast.conns[0]
	c := dialWeb1(t, m.rig)
	if m.newer.Held() != 1 {
		t.Fatalf("the moved device did not go to the newer keeper: newer %d", m.newer.Held())
	}
	// A call to the old contact meanwhile: Asterisk sends its INVITE on the
	// parked connection
	invite := "INVITE sip:dev-web1@client.invalid SIP/2.0\r\nCall-ID: call-6s\r\nCSeq: 1 INVITE\r\n\r\n"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := oldConn.Write(ctx, websocket.MessageText, []byte(invite)); err != nil {
		t.Fatal(err)
	}
	if code := closeCode(t, c); code != CloseMoved {
		t.Fatalf("the new socket without a REGISTER answer ended with %d", code)
	}
	m.proxy.moveMu.Lock()
	fails := m.proxy.fails["web1\x00"+linkOwner(t)]
	m.proxy.moveMu.Unlock()
	if fails.n != 1 {
		t.Fatalf("the move without a REGISTER answer counted %d failures", fails.n)
	}
	waitFor(t, func() bool { return m.proxy.Open() == 0 && m.newer.Held() == 0 })
	c, status := m.dial("account-1", "web1")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	if _, data, err := c.Read(ctx); err != nil || string(data) != invite {
		t.Fatalf("the call did not reach the device back on the old keeper: %q, %v", data, err)
	}
	if m.old.Held() != 1 {
		t.Fatalf("old %d", m.old.Held())
	}
	_ = c.Close(websocket.StatusNormalClosure, "")
}

// linkOwner is the keeper owner of account-1's sockets in the rig.
func linkOwner(t *testing.T) string {
	t.Helper()
	return "1:web:11"
}

// A REGISTER on the new keeper without an answer still fails the move,
// but a socket that carries a call stays: the client placed it right after
// the move, and an INVITE needs no registration. An emergency call too
// (review 111).
func TestAFailedMoveKeepsASocketThatCarriesACall(t *testing.T) {
	for _, number := range []string{"203", "112"} {
		t.Run(number, func(t *testing.T) {
			m := newMoveRig(t, time.Minute)
			m.quiet()
			m.start()
			if code := closeCode(t, m.c); code != CloseMoved {
				t.Fatalf("close %d", code)
			}
			waitFor(t, func() bool { return m.proxy.Open() == 0 && m.old.Held() == 1 })
			c := dialWeb1(t, m.rig)
			invite := "INVITE sip:" + number + "@pbx.example SIP/2.0\r\nFrom: <sip:dev-web1@pbx.example>;tag=a\r\nTo: <sip:" + number + "@pbx.example>\r\nCall-ID: call-" + number + "\r\nCSeq: 1 INVITE\r\n\r\n"
			send(t, c, invite)
			m.waitArrived(invite)
			l := linkOf(t, m.proxy, "web1")
			waitFor(t, func() bool {
				m.proxy.moveMu.Lock()
				defer m.proxy.moveMu.Unlock()
				return m.proxy.fails["web1\x00"+linkOwner(t)].n == 1
			})
			time.Sleep(200 * time.Millisecond)
			if l.serverClosed.Load() || l.over.Load() || m.proxy.Open() != 1 || m.newer.Held() != 1 {
				t.Fatalf("the failed move ended the socket with the call to %s: open %d, newer %d", number, m.proxy.Open(), m.newer.Held())
			}
			if _, moved := m.calls.counts(); moved == 0 {
				t.Fatal("the engine did not hear that the move ended")
			}
			_ = c.Close(websocket.StatusNormalClosure, "")
		})
	}
}

// The emergency services call the number back, which rings every device
// of the extension: an emergency call from another device of the same
// extension keeps the device in place for the hour (review 111).
func TestAnEmergencyCallFromAnotherDeviceOfTheExtensionKeepsTheDevice(t *testing.T) {
	r, base, clk := twoKeeperRigWithClock(t)
	r.devices.Add(3, "41", "203", "Carol Example", "pw-3")
	if _, err := r.devices.Issue(context.Background(), 3, Client{}, nil); err != nil {
		t.Fatal(err)
	}
	keeperAt(t, r.ast, base, "test")
	clk.advance(2 * time.Minute)
	c, status := r.dial("account-3", "41")
	if status != 101 {
		t.Fatalf("status %d", status)
	}
	send(t, c, register("dev-41"))
	r.waitArrived(register("dev-41"))
	ctx := context.Background()
	if err := r.ast.last().Write(ctx, websocket.MessageText, []byte(registeredFor("dev-41"))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Read(ctx); err != nil {
		t.Fatal(err)
	}
	keeperAt(t, r.ast, base+"-b", "test")
	if _, err := sipkeep.Drain(ctx, base); err != nil {
		t.Fatal(err)
	}
	db := storetest.Migrated(t)
	now := clk.now()
	for _, q := range []string{
		`INSERT INTO extensions (id, number, department_id, name, created_at, updated_at) VALUES (7, '203', 1, 'Carol Example', ?, ?)`,
		`INSERT INTO devices (id, extension_id, name, kind, sip_password, created_at, updated_at) VALUES (41, 7, 'App', 'app', 'x', ?, ?)`,
		`INSERT INTO devices (id, extension_id, name, kind, sip_password, created_at, updated_at) VALUES (42, 7, 'Desk', 'phone', 'x', ?, ?)`,
	} {
		if _, err := db.Exec(ctx, q, store.TimeValue(now), store.TimeValue(now)); err != nil {
			t.Fatal(err)
		}
	}
	// 112 from the desk phone, over 59 minutes ago
	ended := now.Add(-59 * time.Minute)
	if _, err := db.Exec(ctx, `INSERT INTO calls (id, department_id, direction, from_extension_id, from_device_id, emergency, started_at, ended_at)
		VALUES ('c-112', 1, 'outbound', '7', '42', 1, ?, ?)`, store.TimeValue(ended.Add(-time.Minute)), store.TimeValue(ended)); err != nil {
		t.Fatal(err)
	}
	r.proxy.d.Store = db
	clk.advance(moveQuiet + time.Second)
	calls := readyToMove(r, clk)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go r.proxy.MoveFromOldKeepers(runCtx, calls)
	stays(t, r.proxy, "41", "the app moved within the hour after its extension's emergency call from the desk phone")
	// An hour after that call it moves
	clk.advance(2 * time.Minute)
	if code := closeCode(t, c); code != CloseMoved {
		t.Fatalf("after the hour the app did not move: close %d", code)
	}
}

// The calm's override is a test stack's only: a server without a mail sink
// refuses to start with it, since it shortens the hour after anything the
// failsafe may have done.
func TestOnlyATestStackMayShortenTheCalm(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == MoveCalmEnv {
				return v
			}
			return ""
		}
	}
	if err := CheckMoveCalm(env(""), ""); err != nil {
		t.Errorf("refused without the variable: %v", err)
	}
	if err := CheckMoveCalm(env("20s"), ""); err == nil {
		t.Error("a server that is no test stack may shorten the calm")
	}
	if err := CheckMoveCalm(env("20s"), "/tmp/mail"); err != nil {
		t.Errorf("the test stack may not shorten the calm: %v", err)
	}
	if err := CheckMoveCalm(env("soon"), "/tmp/mail"); err == nil {
		t.Error("a value that is no duration was taken")
	}
}
