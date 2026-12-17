package sipws

import (
	"context"
	"errors"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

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
	// call it does not move: the emergency service may call back.
	emergencyCallback = time.Hour
)

// moveRetries are the pauses after a failed move of a device: after the
// last one the server gives the device up until its next start.
var moveRetries = []time.Duration{10 * time.Minute, 30 * time.Minute}

// MoveCalls is the part of the call engine moves ask: whether it runs,
// whether Asterisk's failsafe has calls, and the device's move (package
// engine).
type MoveCalls interface {
	Connected() bool
	FailsafeCallsUp(ctx context.Context) (bool, error)
	DeviceMoving(ctx context.Context, deviceID string) (bool, error)
	DeviceMoved(ctx context.Context, deviceID string) error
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

// keeperMove is a device's move that may still end: until the old
// keeper's park runs out.
type keeperMove struct {
	device    string
	from      string
	parkUntil time.Time
	// done is closed once the device registered on another keeper
	done chan struct{}
	once sync.Once
}

// moveFails counts a device's failed moves.
type moveFails struct {
	n         int
	notBefore time.Time
}

func (m *keeperMove) finish() { m.once.Do(func() { close(m.done) }) }

// MoveFromOldKeepers moves idle devices off old SIP keepers until ctx
// ends. calls nil moves nothing.
func (p *Proxy) MoveFromOldKeepers(ctx context.Context, calls MoveCalls) {
	if p == nil || calls == nil {
		return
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

// moveRound moves the idle devices of old keepers, one after the other.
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
	// The reconnects after the server's start settle first
	if calls == nil || now.Sub(p.started) < legacyKeeperFirst || !calls.Connected() {
		return
	}
	if up, err := calls.FailsafeCallsUp(ctx); up || err != nil {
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
		if ctx.Err() != nil {
			return
		}
		if !p.mayMove(ctx, calls, c) {
			continue
		}
		ok, err := calls.DeviceMoving(ctx, c.device)
		if err != nil || !ok {
			continue
		}
		// A message that came while the engine was asked: the device stays
		if !c.l.sip.idle(p.now()) {
			_ = calls.DeviceMoved(ctx, c.device)
			continue
		}
		m := &keeperMove{device: c.device, from: c.l.keeper, parkUntil: p.now().Add(sipkeep.ParkFor), done: make(chan struct{})}
		p.moveMu.Lock()
		if p.moves == nil {
			p.moves = map[string]*keeperMove{}
		}
		p.moves[c.device+"\x00"+c.l.owner] = m
		p.moveMu.Unlock()
		logging.Logf("sipws", "device %s: socket #%d: moving it off the SIP keeper at %s", c.device, c.l.n, c.l.keeper)
		c.l.moveAway()
		wait := time.NewTimer(engine.MoveWait)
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

// mayMove reports whether the device of an open socket may move now: it
// is idle (moveIdle), it did not fail too often, and it made no
// emergency call in the last hour.
func (p *Proxy) mayMove(ctx context.Context, calls MoveCalls, c candidate) bool {
	now := p.now()
	key := c.device + "\x00" + c.l.owner
	p.moveMu.Lock()
	f := p.fails[key]
	_, moving := p.moves[key]
	p.moveMu.Unlock()
	if moving || f.n > len(moveRetries) || now.Before(f.notBefore) {
		return false
	}
	if !c.l.sip.idle(now) {
		return false
	}
	return !p.emergencyRecently(ctx, c.device, now)
}

// emergencyRecently reports whether the device's last emergency call is
// not over or ended within emergencyCallback. A failed look counts as
// one.
func (p *Proxy) emergencyRecently(ctx context.Context, device string, now time.Time) bool {
	if p.d == nil || p.d.Store == nil {
		return false
	}
	var n int
	err := p.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM calls WHERE emergency = 1 AND from_device_id = ?
		AND (ended_at IS NULL OR ended_at > ?)`, device, store.TimeValue(now.Add(-emergencyCallback))).Scan(&n)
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

// moveAttached notes where a moving device's new socket went: back to
// the old keeper is a failed move; another keeper ends the move once the
// device registers there (moveRegistered).
func (p *Proxy) moveAttached(m *keeperMove, owner, socket string) {
	if socket != m.from {
		return
	}
	key := m.device + "\x00" + owner
	p.moveMu.Lock()
	delete(p.moves, key)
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
	if calls != nil {
		_ = calls.DeviceMoved(context.Background(), m.device)
	}
	if f.n > len(moveRetries) {
		logging.Logf("sipws", "WARN: device %s came back to the old SIP keeper at %s %d times; it stays there until the server's next start", m.device, m.from, f.n)
		return
	}
	logging.Logf("sipws", "device %s came back to the old SIP keeper at %s; it moves again in %s", m.device, m.from, moveRetries[f.n-1])
}

// moveRegistered: Asterisk accepted the REGISTER of the device's socket l.
// A move of the device to l's keeper is over.
func (p *Proxy) moveRegistered(deviceID string, l *link) {
	p.moveMu.Lock()
	key := deviceID + "\x00" + l.owner
	m := p.moves[key]
	if m == nil || l.keeper == m.from {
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

// moveAway ends the link for its device's move: the keeper's side first,
// as going away, so the keeper parks the connection, then the client's
// with CloseMoved.
func (l *link) moveAway() {
	l.moveOnce.Do(func() { close(l.move) })
}

// sipState is what the server follows of the SIP on a socket to know
// whether its device is idle.
type sipState struct {
	mu sync.Mutex
	// open are the requests each way without a final answer, by Call-ID
	// and CSeq
	fromClient map[string]bool
	fromServer map[string]bool
	// last is when the last SIP message went either way (not a keep-alive)
	last time.Time
	// registered is when Asterisk last accepted a REGISTER, for expires
	registered time.Time
	expires    time.Duration
}

// idle reports whether the socket's device may move at now: no request
// waits for its answer either way, nothing went for moveQuiet, and a
// REGISTER refresh cannot be due within moveRefreshMargin. JsSIP refreshes
// at a random point after half the time Asterisk granted, the apps at 80
// percent: so only the first half, less the margin, counts.
func (s *sipState) idle(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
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
		s.fromClient, s.fromServer = map[string]bool{}, map[string]bool{}
	}
	s.last = now
	key := h.callID + " " + h.cseq
	if h.status == 0 {
		if h.method == "ACK" {
			return false
		}
		if fromClient {
			s.fromClient[key] = true
		} else {
			s.fromServer[key] = true
		}
		return false
	}
	if h.status < 200 {
		return false
	}
	// A final answer to the other side's request
	if fromClient {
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
