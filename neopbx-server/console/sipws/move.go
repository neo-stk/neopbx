package sipws

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/sipkeep"
)

// Moving devices off an old SIP keeper (#2319). An update starts a newer
// keeper beside the old one and drains the old one, which ends once it
// holds nothing. A device in a call stays where its call is; an idle one
// does not have to: the server moves it. It closes the device's side of
// the old keeper as going away (1001), so the keeper parks the connection
// and its registration stays for 30 seconds, and the client's socket with
// CloseMoved (4013). The client opens a new socket at once, which goes to
// the newer keeper, and registers there: Asterisk keeps one contact per
// device, so the new one replaces the old. The engine holds a call to the
// device until the new contact is registered, at most five seconds
// (engine.DeviceMoving).
//
// A client that does not know 4013 takes it as any lost connection and
// comes back later. Within the park it still goes to the newer keeper,
// unless a call went to its old contact meanwhile: then it goes back to
// the old keeper, which hands the call over, and the move counts as
// failed. After the park nothing of it is left on the old keeper.

// CloseMoved is the close a client gets when the server moves its device
// to another SIP keeper (4013): it reconnects at once and registers, as
// after CloseRestartHeld, but its calls are not kept, since it had none.
const CloseMoved = 4013

// The pace of the moves.
const (
	// DefaultMoveEvery is how often the server looks for devices to move.
	DefaultMoveEvery = 10 * time.Second
	// moveApart is the pause between two moves.
	moveApart = time.Second
	// moveQuiet is how long a socket must have carried no SIP message
	// either way before its device may move.
	moveQuiet = 2 * time.Second
	// moveRefreshMargin: a device whose REGISTER refresh may be due within
	// this time does not move.
	moveRefreshMargin = 5 * time.Second
	// emergencyCallback is how long after the end of a device's emergency
	// call it does not move: the emergency service may call back. Moves
	// also wait this long after the server could not see the failsafe's
	// calls (calm).
	emergencyCallback = time.Hour
	// timerB is SIP's transaction timeout: an open request older than that
	// is over for its sender
	timerB = 32 * time.Second
)

// moveRetries are the pauses after a failed move of a device: after the
// last one the server gives the device up until its next start.
var moveRetries = []time.Duration{10 * time.Minute, 30 * time.Minute}

// MoveCalls is the part of the call engine moves ask: whether it runs,
// whether Asterisk's failsafe has calls, and the device's move (package
// engine).
type MoveCalls interface {
	Connected() bool
	// UpSince is when the engine's connection to Asterisk came up the last
	// time; zero while it is down
	UpSince() time.Time
	FailsafeCallsUp(ctx context.Context) (bool, error)
	DeviceMoving(ctx context.Context, deviceID string) (bool, error)
	DeviceMoved(ctx context.Context, deviceID string) error
	// DeviceInCall reports whether the engine has the device in a call; it
	// changes nothing
	DeviceInCall(ctx context.Context, deviceID string) (bool, error)
}

// PBXCalls is MoveCalls of the server's link to Asterisk; nil without one.
func PBXCalls(s *pbx.Service) MoveCalls {
	if s == nil {
		return nil
	}
	return pbxCalls{s}
}

type pbxCalls struct{ s *pbx.Service }

func (c pbxCalls) Connected() bool { return c.s.Connected() }

func (c pbxCalls) UpSince() time.Time { return c.s.ConnectedSince() }

func (c pbxCalls) FailsafeCallsUp(ctx context.Context) (bool, error) {
	up, err := c.s.FailsafeCallsUp(ctx)
	if errors.Is(err, pbx.ErrNotRunning) {
		// No control socket to ask (a container without Asterisk's): the
		// engine's connection says enough
		return false, nil
	}
	return up, err
}

func (c pbxCalls) DeviceMoving(ctx context.Context, id string) (bool, error) {
	return c.s.DeviceMoving(ctx, id)
}

func (c pbxCalls) DeviceMoved(ctx context.Context, id string) error {
	return c.s.DeviceMoved(ctx, id)
}

func (c pbxCalls) DeviceInCall(ctx context.Context, id string) (bool, error) {
	return c.s.DeviceInCall(ctx, id)
}

// keeperMove is a device's move that may still end: until the old
// keeper's park runs out.
type keeperMove struct {
	device    string
	owner     string
	from      string
	parkUntil time.Time
	// done is closed once the move is over: the device registered on
	// another keeper, or the move failed
	done chan struct{}
	once sync.Once
}

// moveFails counts a device's failed moves.
type moveFails struct {
	n         int
	notBefore time.Time
}

func (m *keeperMove) finish() { m.once.Do(func() { close(m.done) }) }

func (m *keeperMove) over() bool {
	select {
	case <-m.done:
		return true
	default:
		return false
	}
}

// MoveCalmEnv shortens the hour of calm before moves (calm) on a test
// stack, whose update test cannot wait an hour: a Go duration. Never set
// on a server people call from; CheckMoveCalm refuses it there.
const MoveCalmEnv = "NEOPBX_TEST_KEEPER_MOVE_CALM"

// CheckMoveCalm refuses MoveCalmEnv on a server that is not a test stack:
// it shortens the hour that keeps a device in place after anything the
// server could not see, emergency calls in the failsafe among them. A
// test stack writes its mails into a folder (NEOPBX_MAIL_SINK_DIR, given
// as mailSink) instead of sending them, which no server people use does.
func CheckMoveCalm(getenv func(string) string, mailSink string) error {
	v := getenv(MoveCalmEnv)
	if v == "" {
		return nil
	}
	if mailSink == "" {
		return fmt.Errorf("%s is set, which only a test stack may use (it shortens the hour moves off an old SIP keeper wait after the start); remove it, or run as a test stack with NEOPBX_MAIL_SINK_DIR", MoveCalmEnv)
	}
	if d, err := time.ParseDuration(v); err != nil || d <= 0 {
		return fmt.Errorf("%s=%q is no positive Go duration", MoveCalmEnv, v)
	}
	return nil
}

// MoveFromOldKeepers moves idle devices off old SIP keepers until ctx
// ends. calls nil moves nothing.
func (p *Proxy) MoveFromOldKeepers(ctx context.Context, calls MoveCalls) {
	if p == nil || calls == nil {
		return
	}
	if d, err := time.ParseDuration(os.Getenv(MoveCalmEnv)); err == nil && d > 0 {
		logging.Logf("sipws", "WARN: %s=%s: moves off old SIP keepers wait %s instead of an hour", MoveCalmEnv, d, d)
		p.moveMu.Lock()
		p.moveCalm = d
		p.moveMu.Unlock()
	}
	p.moveMu.Lock()
	p.calls = calls
	p.moveMu.Unlock()
	every := p.moveEvery
	if every <= 0 {
		every = DefaultMoveEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.moveRound(ctx)
		}
	}
}

// oldKeepers are the keeper sockets devices move off: the ones an update
// drains, and keepers from before #2319 while a newer keeper runs. None
// while no keeper runs that is neither.
func (p *Proxy) oldKeepers(ctx context.Context) map[string]bool {
	old := map[string]bool{}
	target := false
	for _, socket := range sipkeep.Sockets(p.keeper) {
		if _, err := os.Stat(socket); err != nil {
			continue
		}
		kctx, cancel := context.WithTimeout(ctx, keeperTimeout)
		st, err := sipkeep.StatusOf(kctx, socket)
		cancel()
		switch {
		case err != nil:
		case st.Draining || st.Version == "":
			old[socket] = true
		default:
			target = true
		}
	}
	if !target {
		return nil
	}
	return old
}

// candidate is an open socket whose device may move.
type candidate struct {
	device string
	l      *link
}

// calmFor is how long the server keeps every device where it is after it
// could not see what Asterisk's failsafe did: its start, a time without
// the engine's connection, a call in the failsafe.
func (p *Proxy) calmFor() time.Duration {
	p.moveMu.Lock()
	defer p.moveMu.Unlock()
	if p.moveCalm > 0 {
		return p.moveCalm
	}
	return emergencyCallback
}

// calm reports whether moves may happen now. An emergency call placed in
// Asterisk's failsafe while the engine was away is in no journal, and the
// emergency services may call back within the hour; the failsafe rings
// devices with a plain Dial the engine neither sees nor holds. So nothing
// moves within an hour of the server's start, of the engine's last
// connect, or of a call seen in the failsafe, nor while the engine has no
// connection.
func (p *Proxy) calm(ctx context.Context, calls MoveCalls) bool {
	now := p.now()
	calm := p.calmFor()
	// Connected is the cheap first look; the hour after the last connect
	// below covers it too
	if now.Sub(p.started) < calm || !calls.Connected() {
		return false
	}
	if up := calls.UpSince(); up.IsZero() || now.Sub(up) < calm {
		return false
	}
	if up, err := calls.FailsafeCallsUp(ctx); up || err != nil {
		p.moveMu.Lock()
		p.failsafeSeen = now
		p.moveMu.Unlock()
		return false
	}
	p.moveMu.Lock()
	seen := p.failsafeSeen
	p.moveMu.Unlock()
	return seen.IsZero() || now.Sub(seen) >= calm
}

// moveRound moves the idle devices of old keepers, one after the other.
// What holds for all of them is checked again before each move.
func (p *Proxy) moveRound(ctx context.Context) {
	now := p.now()
	p.moveMu.Lock()
	calls := p.calls
	for k, m := range p.moves {
		if !now.Before(m.parkUntil) {
			delete(p.moves, k)
		}
	}
	p.moveMu.Unlock()
	if calls == nil || !p.calm(ctx, calls) {
		return
	}
	old := p.oldKeepers(ctx)
	if len(old) == 0 {
		return
	}
	var list []candidate
	p.mu.Lock()
	for dev, l := range p.open {
		if old[l.keeper] {
			list = append(list, candidate{dev, l})
		}
	}
	p.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].l.n < list[j].l.n })
	for _, c := range list {
		if ctx.Err() != nil || !p.calm(ctx, calls) {
			return
		}
		if !p.mayMove(ctx, c) {
			continue
		}
		ok, err := calls.DeviceMoving(ctx, c.device)
		if err != nil || !ok {
			continue
		}
		m := &keeperMove{device: c.device, owner: c.l.owner, from: c.l.keeper, parkUntil: p.now().Add(sipkeep.ParkFor), done: make(chan struct{})}
		key := c.device + "\x00" + c.l.owner
		p.moveMu.Lock()
		if p.moves == nil {
			p.moves = map[string]*keeperMove{}
		}
		p.moves[key] = m
		p.moveMu.Unlock()
		// A message of the client since the checks, or a socket that
		// ended: the device stays
		if !p.moveAway(c.device, c.l) {
			p.moveMu.Lock()
			if p.moves[key] == m {
				delete(p.moves, key)
			}
			p.moveMu.Unlock()
			_ = calls.DeviceMoved(ctx, c.device)
			continue
		}
		logging.Logf("sipws", "device %s: socket #%d: moving it off the SIP keeper at %s", c.device, c.l.n, c.l.keeper)
		wait := time.NewTimer(p.registerWaitFor())
		select {
		case <-m.done:
		case <-wait.C:
		case <-ctx.Done():
		}
		wait.Stop()
		apart := p.moveApart
		if apart <= 0 {
			apart = moveApart
		}
		pause := time.NewTimer(apart)
		select {
		case <-pause.C:
		case <-ctx.Done():
		}
		pause.Stop()
	}
}

// isOpen reports whether l is still the device's socket.
func (p *Proxy) isOpen(device string, l *link) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.open[device] == l && !l.over.Load()
}

// mayMove reports whether the device of an open socket may move now: the
// socket is still the device's, it is idle (sipState.idle), the device
// did not fail too often, and it made no emergency call in the last hour.
func (p *Proxy) mayMove(ctx context.Context, c candidate) bool {
	now := p.now()
	key := c.device + "\x00" + c.l.owner
	p.moveMu.Lock()
	f := p.fails[key]
	_, moving := p.moves[key]
	p.moveMu.Unlock()
	if moving || f.n > len(moveRetries) || now.Before(f.notBefore) {
		return false
	}
	if !p.isOpen(c.device, c.l) || !c.l.sip.idle(now) {
		return false
	}
	return !p.emergencyRecently(ctx, c.device, now)
}

// moveAway ends the link for its device's move, if it is still the
// device's socket and idle. Under the link's lock it is marked moved, so
// no message of the client goes to Asterisk after the last check; then
// the keeper's side is closed as going away, so the keeper parks the
// connection, and the client's with CloseMoved. A client that knows 4013
// sends a request it had no answer to again on its new socket, as after
// 4012.
func (p *Proxy) moveAway(device string, l *link) bool {
	l.fwd.Lock()
	if !p.isOpen(device, l) || !l.sip.idle(p.now()) {
		l.fwd.Unlock()
		return false
	}
	l.moved.Store(true)
	l.ending.Store(true)
	l.setReason("moved")
	l.fwd.Unlock()
	_ = l.ast.Close(websocket.StatusGoingAway, "the device moves to another SIP keeper")
	l.closeBrowser(CloseMoved, "moved to another connection")
	return true
}

// emergencyRecently reports whether an emergency call of the device, or of
// any device of its extension, is not over or ended within
// emergencyCallback: the emergency services call the number back, which
// rings every device of the extension. A failed look counts as one.
func (p *Proxy) emergencyRecently(ctx context.Context, device string, now time.Time) bool {
	if p.d == nil || p.d.Store == nil {
		return false
	}
	var n int
	err := p.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM calls WHERE emergency = 1
		AND (ended_at IS NULL OR ended_at > ?)
		AND (from_device_id = ? OR from_extension_id IN (SELECT CAST(extension_id AS TEXT) FROM devices WHERE CAST(id AS TEXT) = ?))`,
		store.TimeValue(now.Add(-emergencyCallback)), device, device).Scan(&n)
	if err != nil {
		logging.Logf("sipws", "WARN: device %s: could not look for its emergency calls, so it does not move: %v", device, err)
		return true
	}
	return n > 0
}

// moveOf is the device's move that may still end, or nil.
func (p *Proxy) moveOf(deviceID, owner string) *keeperMove {
	p.moveMu.Lock()
	defer p.moveMu.Unlock()
	m := p.moves[deviceID+"\x00"+owner]
	if m == nil || !p.now().Before(m.parkUntil) {
		return nil
	}
	return m
}

// moveFailed ends a move that did not reach the new keeper: the device's
// next socket goes back to the old keeper while its park lasts, where a
// call that went to its old contact meanwhile is handed over. The next
// try waits (moveRetries).
//
// A device whose new socket carries a call stays there (back is false):
// its call's dialog is on the new keeper.
func (p *Proxy) moveFailed(m *keeperMove, why string, back bool) {
	key := m.device + "\x00" + m.owner
	p.moveMu.Lock()
	if p.moves[key] == m {
		delete(p.moves, key)
	}
	if p.fails == nil {
		p.fails = map[string]moveFails{}
	}
	f := p.fails[key]
	f.n++
	if f.n <= len(moveRetries) {
		f.notBefore = p.now().Add(moveRetries[f.n-1])
	}
	p.fails[key] = f
	calls := p.calls
	p.moveMu.Unlock()
	m.finish()
	// A keeper from before #2319 cannot say it parks the connection: the
	// server remembers it for the device's return
	if back {
		p.keeperMu.Lock()
		if p.attachedTo == nil {
			p.attachedTo = map[string]keeperEntry{}
		}
		p.attachedTo[key] = keeperEntry{socket: m.from, n: -1, parkedUntil: m.parkUntil}
		p.keeperMu.Unlock()
	}
	if calls != nil {
		_ = calls.DeviceMoved(context.Background(), m.device)
	}
	if f.n > len(moveRetries) {
		logging.Logf("sipws", "WARN: device %s: moving it off the SIP keeper at %s failed %d times (%s); it stays there until the server's next start", m.device, m.from, f.n, why)
		return
	}
	logging.Logf("sipws", "device %s: moving it off the SIP keeper at %s failed (%s); it moves again in %s", m.device, m.from, why, moveRetries[f.n-1])
}

// moveAttached notes where a moving device's new socket went: back to
// the old keeper is a failed move; another keeper ends the move once the
// device registers there (moveRegistered), or fails it when Asterisk does
// not accept the REGISTER in time (watchRegister). It reports whether the
// socket went to another keeper.
func (p *Proxy) moveAttached(m *keeperMove, socket string) bool {
	if socket != m.from {
		return true
	}
	p.moveFailed(m, "it came back to the old keeper", true)
	return false
}

// registerWaitFor is how long a moved device's new socket may take until
// Asterisk accepts its REGISTER.
func (p *Proxy) registerWaitFor() time.Duration {
	if p.registerWait > 0 {
		return p.registerWait
	}
	return engine.MoveWait
}

// watchRegister fails the move when Asterisk does not accept the REGISTER
// on the new socket l in time: the device's contact is still the old one,
// where its calls go. The new socket is closed with CloseMoved, so the
// client comes back at once to the old keeper, inside the park. A socket
// that carries a call stays: an INVITE needs no registration, and a call
// the client placed right after the move, an emergency call too, would
// end with it.
func (p *Proxy) watchRegister(m *keeperMove, device string, l *link) {
	time.AfterFunc(p.registerWaitFor(), func() {
		if m.over() {
			return
		}
		why := "Asterisk did not accept its REGISTER on the new keeper in time"
		if p.carriesCall(device, l) {
			p.moveFailed(m, why+"; its call keeps the new socket", false)
			return
		}
		p.moveFailed(m, why, true)
		if !p.isOpen(device, l) {
			return
		}
		l.setReason("moved")
		l.closeBrowser(CloseMoved, "back to the connection before")
	})
}

// carriesCall reports whether the socket carries a call: an INVITE went
// either way on it, a request waits for its answer, or the engine has the
// device in a call. A failed look counts as a call.
func (p *Proxy) carriesCall(device string, l *link) bool {
	if l.sip.busy(p.now()) {
		return true
	}
	p.moveMu.Lock()
	calls := p.calls
	p.moveMu.Unlock()
	if calls == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	in, err := calls.DeviceInCall(ctx, device)
	return in || err != nil
}

// moveRegistered: Asterisk accepted the REGISTER of the device's socket l,
// and the client has the answer. A move of the device to l's keeper is
// over.
func (p *Proxy) moveRegistered(deviceID string, l *link) {
	p.moveMu.Lock()
	key := deviceID + "\x00" + l.owner
	m := p.moves[key]
	if m == nil || l.keeper == m.from || m.over() {
		p.moveMu.Unlock()
		return
	}
	delete(p.moves, key)
	delete(p.fails, key)
	calls := p.calls
	p.moveMu.Unlock()
	m.finish()
	if calls != nil {
		_ = calls.DeviceMoved(context.Background(), deviceID)
	}
	logging.Logf("sipws", "device %s: socket #%d: moved to the SIP keeper at %s", deviceID, l.n, l.keeper)
}

// sipState is what the server follows of the SIP on a socket to know
// whether its device is idle.
type sipState struct {
	mu sync.Mutex
	// open are the requests each way without a final answer, by Call-ID
	// and CSeq
	fromClient map[string]time.Time
	fromServer map[string]time.Time
	// last is when the last SIP message went either way (not a keep-alive)
	last time.Time
	// registered is when Asterisk last accepted a REGISTER, for expires
	registered time.Time
	expires    time.Duration
	// invite: an INVITE went either way on the socket
	invite bool
	// late: the client answered a check too late (cameBack); toldBack is
	// when that was said last
	late     bool
	toldBack time.Time
}

// busy reports whether the socket carries a call or a request: an INVITE
// went either way, or a request other than a REGISTER waits for its
// answer.
func (s *sipState) busy(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	if s.invite {
		return true
	}
	for _, open := range []map[string]time.Time{s.fromClient, s.fromServer} {
		for key := range open {
			if !strings.HasSuffix(key, " REGISTER") {
				return true
			}
		}
	}
	return false
}

// openINVITEs are the Call-IDs of the client's INVITEs without a final
// answer: calls that still ring, or that the engine does not have yet.
func (s *sipState) openINVITEs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for key := range s.fromClient {
		if id, cseq, _ := strings.Cut(key, " "); strings.HasSuffix(cseq, " INVITE") {
			ids = append(ids, id)
		}
	}
	return ids
}

// placedSince reports whether the client sent an INVITE since at that has no
// final answer yet.
func (s *sipState) placedSince(at time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, sent := range s.fromClient {
		if strings.HasSuffix(key, " INVITE") && !sent.Before(at) {
			return true
		}
	}
	return false
}

// pruneLocked drops requests older than SIP's timer B: their sender gave
// them up, so one the client never answers (an OPTIONS it ignores) does
// not keep the device in place for good.
func (s *sipState) pruneLocked(now time.Time) {
	for _, open := range []map[string]time.Time{s.fromClient, s.fromServer} {
		for k, at := range open {
			if now.Sub(at) > timerB {
				delete(open, k)
			}
		}
	}
}

// idle reports whether the socket's device may move at now: no request
// waits for its answer either way, nothing went for moveQuiet, and a
// REGISTER refresh cannot be due within moveRefreshMargin. JsSIP refreshes
// at a random point after half the time Asterisk granted, the apps at 80
// percent: so only the first half, less the margin, counts.
func (s *sipState) idle(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	if len(s.fromClient) > 0 || len(s.fromServer) > 0 || now.Sub(s.last) < moveQuiet {
		return false
	}
	if s.registered.IsZero() || s.expires <= 0 {
		return false
	}
	return now.Before(s.registered.Add(s.expires/2 - moveRefreshMargin))
}

// saw follows a message. fromClient is its way; it reports whether the
// message is Asterisk's acceptance of a REGISTER.
func (s *sipState) saw(msg []byte, fromClient bool, now time.Time) bool {
	h, ok := readHead(msg)
	if !ok {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fromClient == nil {
		s.fromClient, s.fromServer = map[string]time.Time{}, map[string]time.Time{}
	}
	s.last = now
	if h.method == "INVITE" || h.cseqMethod == "INVITE" {
		s.invite = true
	}
	key := h.callID + " " + h.cseq
	if h.status == 0 {
		if h.method == "ACK" {
			return false
		}
		if fromClient {
			s.fromClient[key] = now
		} else {
			s.fromServer[key] = now
		}
		return false
	}
	if h.status < 200 {
		return false
	}
	// A final answer to the other side's request
	if fromClient {
		// One not known any more was asked long ago (pruneLocked)
		asked, ok := s.fromServer[key]
		s.late = s.late || h.cseqMethod == "OPTIONS" && (!ok || now.Sub(asked) >= checkGivenUp)
		delete(s.fromServer, key)
		return false
	}
	delete(s.fromClient, key)
	if h.status >= 300 || h.cseqMethod != "REGISTER" {
		return false
	}
	if h.expires <= 0 {
		// An unregister
		s.registered = time.Time{}
		return false
	}
	s.registered, s.expires = now, time.Duration(h.expires)*time.Second
	return true
}

// checkGivenUp is when Asterisk gives a check up (OPTIONS, qualify_timeout) and
// calls the device unreachable until the next one, a minute later. backEvery is
// how often cameBack says it at most: on a line that is always this slow every
// answer comes too late.
const (
	checkGivenUp = 3 * time.Second
	backEvery    = 30 * time.Second
)

// cameBack reports that the client answered a check of Asterisk's too late: its
// line stood still and goes on again, with the socket and the registration it
// had, and Asterisk still calls it unreachable (#3299).
func (s *sipState) cameBack(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	late := s.late
	s.late = false
	if !late || !s.toldBack.IsZero() && now.Sub(s.toldBack) < backEvery {
		return false
	}
	s.toldBack = now
	return true
}

// sipHead is what saw reads of a SIP message.
type sipHead struct {
	method     string
	status     int
	callID     string
	cseq       string
	cseqMethod string
	// expires is what a REGISTER's answer grants: the Contact's expires,
	// else the Expires header; -1 for neither
	expires int
}

// readHead reads the start line and the headers saw needs. Keep-alives
// and anything that is not SIP report false.
func readHead(msg []byte) (sipHead, bool) {
	text := string(msg)
	head, _, _ := strings.Cut(text, "\r\n\r\n")
	lines := strings.Split(head, "\r\n")
	h := sipHead{expires: -1}
	first := lines[0]
	switch {
	case strings.HasPrefix(first, "SIP/2.0 "):
		code, _, _ := strings.Cut(strings.TrimPrefix(first, "SIP/2.0 "), " ")
		n, err := strconv.Atoi(code)
		if err != nil {
			return h, false
		}
		h.status = n
	case strings.HasSuffix(first, " SIP/2.0"):
		h.method, _, _ = strings.Cut(first, " ")
	default:
		return h, false
	}
	headerExpires := -1
	for _, line := range lines[1:] {
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "call-id", "i":
			h.callID = value
		case "cseq":
			h.cseq = value
			_, h.cseqMethod, _ = strings.Cut(value, " ")
			h.cseqMethod = strings.TrimSpace(h.cseqMethod)
		case "expires":
			if n, err := strconv.Atoi(value); err == nil {
				headerExpires = n
			}
		case "contact", "m":
			if h.expires >= 0 {
				continue
			}
			for _, param := range strings.Split(value, ";") {
				k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
				if ok && strings.EqualFold(k, "expires") {
					if n, err := strconv.Atoi(strings.Trim(v, " >,")); err == nil {
						h.expires = n
					}
				}
			}
		}
	}
	if h.expires < 0 {
		h.expires = headerExpires
	}
	return h, true
}

// movesOn asks the engine whether the moving device may go to a new
// keeper: not when a call went to its old contact meanwhile.
func (p *Proxy) movesOn(ctx context.Context, deviceID string) bool {
	p.moveMu.Lock()
	calls := p.calls
	p.moveMu.Unlock()
	if calls == nil {
		return true
	}
	ok, err := calls.DeviceMoving(ctx, deviceID)
	return ok && err == nil
}

// movedOff orders keepers for a moving device: its old keeper last, and
// none counts as holding it.
func movedOff(keepers []keeper, from string) []keeper {
	out := make([]keeper, 0, len(keepers))
	var old []keeper
	for _, k := range keepers {
		k.state.Holds = false
		if k.socket == from {
			old = append(old, k)
			continue
		}
		out = append(out, k)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].state, out[j].state
		if a.Draining != b.Draining {
			return !a.Draining
		}
		return a.Started.After(b.Started)
	})
	return append(out, old...)
}
