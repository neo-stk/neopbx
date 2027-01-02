package sbc

import (
	"container/list"
	"crypto/sha256"
	"slices"
	"time"
)

// The calls a Media relays audio for, and which of them get ports.
//
// Asterisk answers an INVITE with 401 until it has the right password, and
// with 100 Trying once it takes the call. A phone's call is known from that
// answer on, and only a known call has ports of its own. Until then the
// gateway notes where the phone wants its audio. The server's end has to
// name a port to Asterisk with the INVITE, so it opens a limited number for
// calls that wait. Over it the oldest gives way, and gets its port back when
// Asterisk answers.
const (
	// MaxMediaLines is how many m= lines of a call get ports. An offer of
	// audio, video, a shared screen and a fax has four.
	MaxMediaLines = 8
	// maxWaiting is how many calls wait for their first answer in a queue,
	// maxEarly how many media sessions the server's end keeps open for them.
	maxWaiting = 4096
	maxEarly   = 256
	// unanswered is when SIP gives up an INVITE nobody answers (RFC 3261,
	// timer B).
	unanswered = 32 * time.Second
	// silent is when a phone that Asterisk calls should have answered
	// something, if only that it rings.
	silent = 3 * time.Second
	// forgotten is when a call without a message or a packet is over: its
	// BYE got lost.
	forgotten = 24 * time.Hour
	// fairShare is how many sessions one owner keeps when others find no
	// free ports, maxEmergencies how many of its calls count as emergency
	// calls at the same time.
	fairShare      = 16
	maxEmergencies = 16
	// discardPort stands in the SDP for a line without ports of its own.
	// With 0 the other side would refuse the call.
	discardPort = 9
)

// queue holds the calls of phones that Asterisk has not answered yet, and
// the media sessions open for them, the oldest first. Emergency calls have
// one of their own, so other calls never take a place from them.
type queue struct{ calls, sessions list.List }

// call is a call as its SIP messages tell it.
type call struct {
	key [sha256.Size]byte
	// fromPhone is a call a phone started.
	fromPhone bool
	// owner is who the call's ports count for: the user a phone calls as,
	// which Asterisk checked with the password, or the address on the LAN
	// that Asterisk calls. The two never look the same. Calls with two
	// different INVITEs of one CSeq count together, for "".
	owner     string
	emergency bool
	// cseq numbers the INVITE that waits for its answer; heard is one that
	// got a first answer, answered a call that was taken.
	cseq            uint64
	heard, answered bool
	// restored is a call from before this end started (Media.Restore), whose INVITE it
	// did not see.
	restored    bool
	began, last time.Time
	lines       [MaxMediaLines]*session
	// queue is where the call waits for its first answer, at waiting.
	queue   *queue
	waiting *list.Element
}

// known reports whether Asterisk stands behind the call: it started it, or
// it took the phone's INVITE.
func (c *call) known() bool { return !c.fromPhone || c.heard }

// follow notes what a message says about its call. It returns the call,
// nil when the message belongs to none, and whether the message ends it.
// m.mu is held, here and in everything below.
func (m *Media) follow(flow string, msg *Message, fromPhone bool) (c *call, over bool) {
	now := time.Now()
	key := sha256.Sum256([]byte(msg.CallID()))
	invite, seq := msg.callMethod() == "INVITE", msg.cseq()
	c = m.calls[key]
	if c != nil && c.queue != nil && fromPhone && msg.Request && invite && seq > c.cseq {
		// The phone asks anew, with its password say. The call is what this
		// INVITE says, not the one before
		m.end(c)
		c = nil
	}
	if c == nil {
		// Also an INVITE inside a call this end does not know, after a
		// restart of the gateway
		if !msg.Request || !invite || m.closed {
			return nil, false
		}
		return m.begin(&call{key: key, fromPhone: fromPhone, cseq: seq, began: now, last: now}, flow, msg), false
	}
	c.last = now
	switch {
	case msg.Request && invite && c.queue != nil:
		if owner, emergency := m.caller(msg); fromPhone && seq == c.cseq && (owner != c.owner || emergency != c.emergency) {
			// Not the same INVITE sent again: the answer fits both
			c.owner, c.emergency = "", false
		}
	case msg.Request && invite && c.restored:
		// The INVITE that started it reached the other side before this end was there,
		// so it is one in a call that was answered
		c.heard, c.answered = true, true
	case msg.Request && invite:
		// A phone's next INVITE changes nothing before the call is answered:
		// the refusal of the one Asterisk took still ends it
		if !fromPhone && !c.fromPhone && seq > c.cseq {
			c.cseq, c.began = seq, now
		}
	case msg.Request:
		over = msg.Method == "BYE" || (msg.Method == "CANCEL" && !c.answered)
	case invite && fromPhone != c.fromPhone && !c.answered:
		// A phone sends its INVITE again with the password. A late 401 to
		// the first one says nothing about the second
		switch {
		case msg.Status >= 300:
			over = seq == c.cseq || c.restored
		case c.queue == nil || seq == c.cseq:
			m.hear(c)
			c.answered = msg.Status >= 200
		}
	}
	return c, over
}

// caller is who a phone's INVITE counts for, and whether it dials an
// emergency number.
func (m *Media) caller(msg *Message) (owner string, emergency bool) {
	user := msg.FromUser()
	return "user " + user[:min(len(user), 64)], m.Emergency != nil && m.Emergency(Dialled(msg))
}

func (m *Media) init() {
	if m.calls == nil {
		m.calls, m.sessions, m.claimed = map[[sha256.Size]byte]*call{}, map[uint32]*session{}, map[int]bool{}
	}
}

func (m *Media) begin(c *call, flow string, msg *Message) *call {
	m.init()
	if at, _, ok := ParseFlow(flow); ok {
		c.owner = at.Addr().Unmap().String()
	}
	if c.fromPhone {
		c.owner, c.emergency = m.caller(msg)
		c.queue = &m.ordinary
		if c.emergency {
			c.queue = &m.urgent
		}
		if c.queue.calls.Len() >= maxWaiting {
			m.end(c.queue.calls.Front().Value.(*call))
		}
		c.waiting = c.queue.calls.PushBack(c)
	}
	m.calls[c.key] = c
	return c
}

// hear makes a call known: its lines get their ports, or keep them.
func (m *Media) hear(c *call) {
	c.heard = true
	if c.queue == nil {
		return
	}
	n := 0
	for _, s := range m.sessions {
		if o := s.call; o != c && o.known() && o.emergency && o.owner == c.owner {
			n++
		}
	}
	c.emergency = c.emergency && n < maxEmergencies
	q := c.queue
	q.calls.Remove(c.waiting)
	c.queue = nil
	for _, s := range c.lines {
		switch {
		case s == nil:
		case s.early == nil:
			m.open(s)
		default:
			q.sessions.Remove(s.early)
			s.early = nil
			if !m.room(0) && !m.spare(c) {
				m.shut(s)
			}
		}
	}
}

// line is a call's session for an m= line, nil for one too many.
func (m *Media) line(c *call, callID string, index int) *session {
	if index >= MaxMediaLines {
		return nil
	}
	if c.lines[index] == nil {
		c.lines[index] = &session{id: SessionID(callID, index), call: c}
	}
	return c.lines[index]
}

// open gives a session its sockets unless it has them, and reports whether
// it has them now.
func (m *Media) open(s *session) bool {
	switch {
	case s.rtp != nil:
		return true
	case m.sessions[s.id] != nil: // the same id in another call
		return false
	case s.call.known():
		return m.room(1) && m.bind(s) || m.spare(s.call) && m.bind(s)
	case m.Phones:
		return false
	}
	q := s.call.queue
	if q.sessions.Len() >= maxEarly {
		m.shut(q.sessions.Front().Value.(*session))
	}
	if !m.bind(s) {
		return false
	}
	s.early = q.sessions.PushBack(s)
	return true
}

// size is how many sessions of known calls may be open at once, 0 for any
// number.
func (m *Media) size() int {
	if m.PortLo == 0 {
		return m.Max
	}
	return (m.PortHi - m.PortLo + 1) / 2
}

// room reports whether n more sessions of known calls fit.
func (m *Media) room(n int) bool {
	known := len(m.sessions) - m.ordinary.sessions.Len() - m.urgent.sessions.Len()
	return m.size() == 0 || known+n <= m.size()
}

// spare closes one session for a call that finds no free ports: of a call
// to a phone that stays silent, the oldest first, else of an owner that
// holds more than its share, one that rings before one that is up. An
// emergency call takes the ports of any ordinary call, and gives its own
// only to another emergency call.
func (m *Media) spare(c *call) bool {
	share := fairShare
	if n := m.size(); n > 0 {
		share = min(share, n/2)
	}
	held := map[string]int{}
	for _, s := range m.sessions {
		if s.call.known() {
			held[s.call.owner]++
		}
	}
	var pick *session
	var best [4]int64
	for _, s := range m.sessions {
		o, n := s.call, held[s.call.owner]
		greedy := n > share && n > held[c.owner]+1
		score := [4]int64{0, 0, int64(n), o.began.UnixNano()}
		if !o.answered {
			score[1] = 1
		}
		switch {
		case o == c || !o.known():
			continue
		case !o.heard && time.Since(o.began) > silent:
			score = [4]int64{3, 0, 0, -o.began.UnixNano()}
		case !o.emergency && (greedy || c.emergency):
			score[0] = 2
		case greedy && c.emergency:
			score[0] = 1
		default:
			continue
		}
		if pick == nil || slices.Compare(score[:], best[:]) > 0 {
			pick, best = s, score
		}
	}
	if pick == nil {
		return false
	}
	m.shut(pick)
	return true
}

// end forgets a call and closes its sessions.
func (m *Media) end(c *call) {
	for _, s := range c.lines {
		if s != nil {
			m.shut(s)
			delete(m.claimed, s.port)
		}
	}
	if c.queue != nil {
		c.queue.calls.Remove(c.waiting)
	}
	delete(m.calls, c.key)
}
