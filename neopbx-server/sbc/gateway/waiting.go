package gateway

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// waiting are the calls phones began and the server has not answered at all,
// not even with 100 Trying. They go to the next tunnel when the one they went
// into ends, and get 503 once the gateway gives the server up for them.
//
// Such a call may have reached Asterisk all the same, only its answer did not
// come back. The phone has given up then, so the gateway takes the call back:
// it sends the CANCEL as soon as there is a tunnel, and the phone gets none of
// the answers. If somebody answered the call by then, nobody confirms it (ACK),
// and Asterisk hangs up 32 seconds after the answer.
type waiting struct {
	mu    sync.Mutex
	calls map[string]*waitingCall
	// other names the calls the site's own line may have by the phone's address
	// without its port: a phone on TCP may send its INVITE again over a new
	// connection.
	other map[string]string
	// moving are the tries at the line whose INVITE the server answered with a
	// challenge, by the phone's address and the Call-ID: the phone calls again with
	// its password, and the try goes on with that call.
	moving map[string]*lineTry
	// ordinary and emergency are what the calls of each kind take, so other
	// calls never take a place from an emergency call.
	ordinary, emergency room
}

type room struct{ calls, bytes int }

type waitingCall struct {
	newCall
	refusal []byte    // what the phone was told, nil while the call waits
	at      time.Time // of the INVITE, then of the refusal
	due     bool      // the server is to get the INVITE, or its CANCEL once refused
	sent    bool      // the INVITE went into a tunnel
	settled bool      // the server answered the CANCEL or refused the INVITE
	// trying is a call the site's own line has now, tried one it did not take;
	// giveUp ends the try.
	trying, tried bool
	try           *lineTry
	line          bool // the call is the line's
	// server is a call the server took from the line's try, if only with 100, and may
	// dial now. When it refuses it after all, refused has the line dial it once more,
	// after before, its first try, is over at the device.
	server, refused bool
	before          *lineTry
	// woke is a call the line dials once more, since its device was only late.
	woke  bool
	other string
}

// lineTry is a call the site's own line dials. waiting.mu guards it.
type lineTry struct {
	key string // of the INVITE it is for, "" while the phone calls again
	// number and seq are the number and the CSeq of the INVITE the server answered
	// with a challenge: the phone's next one has the same number and a higher CSeq.
	number string
	seq    uint64
	giveUp func(server bool)
	// moves tells the line's call of the phone's new INVITE.
	moves func(flow string, invite []byte)
	// moved is closed once that INVITE is here or does not come, rings that the line
	// rings and waits for it.
	moved chan struct{}
	rings bool
	// device is the try's call at the device, nil when it dialled none.
	device func() *deviceCall
}

// newCall is a phone's INVITE of a new call.
type newCall struct {
	flow      string
	emergency bool
	invite    []byte
	cancel    []byte // takes the INVITE back at the server
	// away and ended are the 503 and the 487 to the INVITE
	away, ended []byte
	answer      func([]byte)
	// number is the emergency number the site's own line may be called with, ""
	// without one, and raw the INVITE as the phone sent it.
	number string
	raw    []byte
}

func (c *newCall) size() int {
	return len(c.raw) + len(c.invite) + len(c.cancel) + len(c.away) + len(c.ended)
}

const (
	// phoneWaits is how long a phone sends its INVITE again (SIP's timer B).
	phoneWaits = 32 * time.Second
	// oweLimit is how long a CANCEL waits for a tunnel: the server's end keeps
	// a site's calls as long.
	oweLimit = 2 * time.Minute
	// maxWaiting and maxWaitingBytes are how many calls of a kind are kept;
	// further ones go on without: they get 503 only while there is no tunnel.
	maxWaiting = 256
	// lineAlone is how long the site's own line has a call for itself while the
	// server is silent. If nothing rings by then the call goes into the silent
	// tunnel as well: the line may only stand still.
	lineAlone = 5 * time.Second
	// phoneCallsAgain is how long a phone has to answer the server's challenge with
	// a new INVITE until the line's try for it ends.
	phoneCallsAgain = 5 * time.Second
	// serverTries is how long the gateway remembers a call the server took from the line
	// and neither answers nor refuses.
	serverTries     = 10 * time.Minute
	maxWaitingBytes = 2 << 20
)

// begins reports whether a message is the INVITE of a new call.
func begins(m *sbc.Message) bool {
	return m.Request && m.Method == "INVITE" && !strings.Contains(strings.ToLower(m.Header("To")), ";tag=")
}

// callKey names an INVITE, its answers, its CANCEL and the ACK of a refusal.
func callKey(flow string, m *sbc.Message) string {
	seq, _, _ := strings.Cut(strings.TrimSpace(m.Header("CSeq")), " ")
	return flow + "|" + m.CallID() + "|" + seq
}

// otherKey is callKey for a phone whose port may have changed.
func otherKey(flow string, m *sbc.Message) string {
	at, _, _ := sbc.ParseFlow(flow)
	return callKey(at.Addr().String(), m)
}

// find is the call a message belongs to. w.mu is held.
func (w *waiting) find(flow string, m *sbc.Message) (string, *waitingCall) {
	key := callKey(flow, m)
	if c := w.calls[key]; c != nil || len(w.other) == 0 {
		return key, c
	}
	if k, ok := w.other[otherKey(flow, m)]; ok {
		return k, w.calls[k]
	}
	return key, nil
}

func (w *waiting) room(c *waitingCall) *room {
	if c.emergency {
		return &w.emergency
	}
	return &w.ordinary
}

// drop forgets a call. w.mu is held.
func (w *waiting) drop(key string) {
	c := w.calls[key]
	r := w.room(c)
	r.calls--
	r.bytes -= c.size()
	delete(w.calls, key)
	if c.other != "" && w.other[c.other] == key {
		delete(w.other, c.other)
	}
}

// note keeps the INVITE of a new call, or the same one sent again, for the
// server. It returns false when there is no room.
func (w *waiting) note(m *sbc.Message, n newCall) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	key, c := w.find(n.flow, m)
	if c != nil {
		c.due, c.answer = true, n.answer
		return true
	}
	c = &waitingCall{newCall: n, at: time.Now(), due: true}
	r := w.room(c)
	if r.calls >= maxWaiting || r.bytes+c.size() > maxWaitingBytes {
		return false
	}
	t := w.moving[tryKey(n.flow, m)]
	switch {
	case t == nil:
	case m.CSeqNumber() <= t.seq:
		// The INVITE from before the challenge once more: the phone is done with it, so
		// the line does not try it
		c.tried = true
	case n.number == t.number:
		delete(w.moving, tryKey(n.flow, m))
		t.key, c.try, c.trying = key, t, true
		t.moves(n.flow, n.raw)
		// While the line rings already the server does not get the call at all
		c.due = !t.rings
		close(t.moved)
	}
	if w.calls == nil {
		w.calls = map[string]*waitingCall{}
	}
	w.calls[key] = c
	if n.number != "" {
		if w.other == nil {
			w.other = map[string]string{}
		}
		c.other = otherKey(n.flow, m)
		w.other[c.other] = key
	}
	r.calls++
	r.bytes += c.size()
	return true
}

// has reports whether a message is the INVITE of a call that still waits.
func (w *waiting) has(flow string, m *sbc.Message) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, c := w.find(flow, m)
	return c != nil && c.refusal == nil
}

// answered takes an answer of the server to an INVITE or a CANCEL. It reports
// whether the phone should not get it, because the gateway answered the call.
func (w *waiting) answered(flow string, m *sbc.Message) (late bool) {
	method := m.CSeqMethod()
	if m.Request || method != "INVITE" && method != "CANCEL" {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	key, c := w.find(flow, m)
	if c == nil {
		return false
	}
	if c.refusal == nil {
		if c.trying && m.Status >= 300 && m.Status != 401 && m.Status != 407 {
			// The server can't take the call, as while it starts: the line goes
			// on, and the server gets the call again if that fails
			c.due = false
			return true
		}
		if c.server && refusedByServer(m.Status) {
			// Its lines did not take the call: the site's own gets it again, and the phone
			// hears nothing of the refusal
			c.server, c.refused, c.sent, c.due = false, true, false, false
			return true
		}
		t := c.try
		switch {
		case t != nil && (m.Status == 401 || m.Status == 407):
			w.challenged(tryKey(flow, m), t, c.number, m.CSeqNumber())
		case t != nil:
			t.giveUp(true)
			if m.Status < 200 {
				// The server may dial from now on, so the line must not
				c.try, c.trying, c.due = nil, false, false
				if c.before == nil {
					c.server, c.before = true, t
					return false
				}
			}
		case c.server && m.Status < 200:
			return false
		}
		w.drop(key)
		return false
	}
	if m.Status >= 300 || method == "CANCEL" {
		c.settled, c.due = true, false
	}
	return true
}

// refusedByServer reports whether a final answer says that the server could not place a
// call. Nobody takes a call again that somebody refused or hung up.
func refusedByServer(status int) bool {
	switch status {
	case 401, 407, 486, 487, 600, 603:
		return false
	}
	return status >= 300
}

// repeated takes a phone's message of a call the gateway answered: the INVITE
// again gets the same answer, a CANCEL its 200, and the ACK goes nowhere.
func (w *waiting) repeated(flow string, m *sbc.Message, answer func([]byte)) bool {
	if !m.Request || m.Method != "ACK" && m.Method != "CANCEL" && !begins(m) {
		return false
	}
	w.mu.Lock()
	_, c := w.find(flow, m)
	var refusal []byte
	if c != nil {
		refusal = c.refusal
	}
	w.mu.Unlock()
	switch {
	case refusal == nil:
		return false
	case m.Method == "INVITE":
		answer(refusal)
	case m.Method == "CANCEL":
		answer(sbc.Response(m, 200, "OK"))
	}
	return true
}

// cancelled takes the phone's own CANCEL of a call that waits: the phone gets
// its answers at once, and the server the CANCEL if it may have the call. A
// later tunnel then does not bring it a call its phone gave up.
func (w *waiting) cancelled(flow string, m *sbc.Message, answer func([]byte)) bool {
	if !m.Request || m.Method != "CANCEL" {
		return false
	}
	w.mu.Lock()
	key, c := w.find(flow, m)
	if c == nil || c.refusal != nil {
		w.mu.Unlock()
		return false
	}
	if c.server { // which answers it
		w.drop(key)
		w.mu.Unlock()
		return false
	}
	c.close(c.ended)
	w.mu.Unlock()
	answer(sbc.Response(m, 200, "OK"))
	answer(c.ended)
	return true
}

// close ends the wait of a call with what its phone is told.
func (c *waitingCall) close(refusal []byte) {
	c.refusal, c.at = refusal, time.Now()
	c.due, c.settled = c.sent, !c.sent
	if c.try != nil {
		c.try.giveUp(false)
	}
}

// ofLine reports whether a message belongs to a call the site's own line took.
func (w *waiting) ofLine(flow string, m *sbc.Message) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, c := w.find(flow, m)
	return c != nil && c.line
}

// divert are the calls the site's own line may try, which it does now: with away all
// that wait, else the ones the server refused.
func (w *waiting) divert(away bool) map[string]*waitingCall {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := map[string]*waitingCall{}
	for key, c := range w.calls {
		if c.refusal == nil && c.number != "" && !c.trying && !c.tried && (c.refused || away && !c.server) {
			c.trying, c.refused = true, false
			out[key] = c
		}
	}
	return out
}

// tryKey names a phone's tries at a call, whatever number its INVITE has.
func tryKey(flow string, m *sbc.Message) string {
	at, _, _ := sbc.ParseFlow(flow)
	return at.Addr().String() + "|" + m.CallID()
}

// challenged keeps a try at the line for the phone's next INVITE, which follows the
// one with this number and CSeq. w.mu is held.
func (w *waiting) challenged(key string, t *lineTry, number string, seq uint64) {
	if w.moving == nil {
		w.moving = map[string]*lineTry{}
	}
	if old := w.moving[key]; old != nil {
		old.giveUp(false)
		close(old.moved)
	}
	moved := make(chan struct{})
	w.moving[key], t.key, t.moved = t, "", moved
	t.number, t.seq = number, seq
	time.AfterFunc(phoneCallsAgain, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.moving[key] == t && t.moved == moved {
			delete(w.moving, key)
			t.giveUp(false)
			close(moved)
		}
	})
}

// tries notes the line's try at a call, and ends it when the server answered or
// the phone hung up in between.
func (w *waiting) tries(key string, t *lineTry) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.calls[key]
	if c == nil || c.refusal != nil || !c.trying {
		t.giveUp(c == nil || c.refusal == nil)
		return
	}
	t.key, c.try = key, t
}

// untried has a call wait for the server again. With later the line may try it
// once more.
func (w *waiting) untried(t *lineTry, later bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for key, x := range w.moving {
		if x == t { // the phone's next INVITE is a call as any other
			delete(w.moving, key)
			close(t.moved)
			return
		}
	}
	if c := w.calls[t.key]; c != nil && c.try != t {
		return // the server has it meanwhile
	}
	w.waits(t.key, later)
}

// why says what has the line dial a call again, "" for its first try.
func (c *waitingCall) why() string {
	switch {
	case c.before != nil:
		return "the server refused it"
	case c.woke:
		return "the line's device is there again"
	}
	return ""
}

// wakes keeps a call waiting for a device that said nothing to its try. nil when the call
// is over, somebody has it, or it waited once already.
func (w *waiting) wakes(t *lineTry) (string, *waitingCall) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.calls[t.key]
	if c == nil || c.refusal != nil || c.try != t || c.woke {
		return "", nil
	}
	c.try, c.woke, c.due = nil, true, true
	return t.key, c
}

// still reports whether a call that waits for the device waits yet, and nobody has it.
func (w *waiting) still(key string, c *waitingCall) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.calls[key] == c && c.refusal == nil && !c.server
}

// unbegun is untried for a call the line did not even begin.
func (w *waiting) unbegun(key string, later bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.waits(key, later)
}

func (w *waiting) waits(key string, later bool) {
	if c := w.calls[key]; c != nil && c.refusal == nil && !c.server {
		c.trying, c.tried, c.try = false, !later, nil
		c.due = true
	}
}

// open reports whether a call still waits for somebody to take it.
func (w *waiting) open(c *waitingCall) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return c.refusal == nil
}

// lost ends the wait of a call that neither the server nor the line took. It returns
// what its phone hears, nil when the call is over already or somebody has it.
func (w *waiting) lost(c *waitingCall) []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	if c.refusal != nil || c.server {
		return nil
	}
	c.trying, c.try = false, nil
	c.close(c.away)
	return c.away
}

// taken makes a call the line's: the server's answers do not reach the phone any
// more, and it gets the CANCEL. own is told under the lock, so that no message of
// the phone falls between the two. While the phone calls again for a challenge of the
// server, it waits for that INVITE. nil when the server answered it first or the
// phone gave up.
func (w *waiting) taken(t *lineTry, own func()) *waitingCall {
	w.mu.Lock()
	defer w.mu.Unlock()
	for t.key == "" {
		t.rings = true
		moved := t.moved
		w.mu.Unlock()
		<-moved
		w.mu.Lock()
		if t.key == "" && t.moved == moved {
			return nil // no INVITE came
		}
	}
	c := w.calls[t.key]
	if c == nil || c.refusal != nil || c.try != t {
		return nil
	}
	c.try, c.trying, c.line = nil, false, true
	c.close(c.away)
	own()
	return c
}

// refuse answers the calls that wait with 503 and returns them; emergency calls
// only with all set.
func (w *waiting) refuse(all bool) []*waitingCall {
	return w.refuseIf(func(c *waitingCall) bool { return all || !c.emergency })
}

func (w *waiting) refuseIf(is func(*waitingCall) bool) []*waitingCall {
	var list []*waitingCall
	w.mu.Lock()
	for _, c := range w.calls {
		if c.refusal == nil && !c.trying && !c.server && !c.refused && is(c) {
			c.close(c.away)
			list = append(list, c)
		}
	}
	w.mu.Unlock()
	for _, c := range list {
		c.answer(c.away)
	}
	return list
}

// tidy refuses calls whose phones stopped asking, which must not reach the
// server any more, returns them, and forgets the ones that are over.
func (w *waiting) tidy(now time.Time) []*waitingCall {
	w.mu.Lock()
	for key, c := range w.calls {
		if age := now.Sub(c.at); c.refusal != nil && (age > oweLimit || c.settled && age > phoneWaits) || c.server && age > serverTries {
			w.drop(key)
		}
	}
	w.mu.Unlock()
	return w.refuseIf(func(c *waitingCall) bool { return now.Sub(c.at) > phoneWaits })
}

// again is for a new tunnel: the server is to get every INVITE that still
// waits, whose phone may be long in sending it again, and every CANCEL it has
// not answered.
func (w *waiting) again() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range w.calls {
		c.due = !c.settled && !c.server
	}
}

// deliver puts what the server is to get into a tunnel, emergency calls first,
// until put takes no more. A call the site's own line tries goes there too, unless
// the server is away.
func (w *waiting) deliver(put func(sbc.Frame) bool, away bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var due []*waitingCall
	for _, c := range w.calls {
		if c.due && !(c.trying && away && time.Since(c.at) < lineAlone) {
			due = append(due, c)
		}
	}
	rank := func(c *waitingCall) int {
		if c.emergency && c.refusal == nil {
			return 0
		}
		return 1
	}
	slices.SortFunc(due, func(a, b *waitingCall) int { return cmp.Or(rank(a)-rank(b), a.at.Compare(b.at)) })
	for _, c := range due {
		msg := c.invite
		if c.refusal != nil {
			msg = c.cancel
		}
		if !put(sbc.SIPFrame(c.flow, msg)) {
			return
		}
		c.due, c.sent = false, true
	}
}
