package sbc

import (
	"container/list"
	"crypto/sha256"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// Media relays the audio of one end of the tunnel: a pair of UDP sockets
// (RTP and RTCP) per media session toward the end's own party, the phones
// on the gateway, Asterisk on the server. What arrives on a socket goes
// into the tunnel with Send; what comes out of the tunnel goes to the
// party from the socket of its session (Deliver).
//
// Each end learns where its party wants media from the SDP that comes
// from its side (Learn), and rewrites the SDP that goes to its side so the
// party sends to the session's socket (Rewrite). docs/sbc.md, "Audio" and
// "Ports".
type Media struct {
	// Phones is true on the gateway, whose own party is the site's phones,
	// and false on the server, whose own party is Asterisk.
	Phones bool
	// Bind is the address the sockets are bound to; Advertise the one the
	// SDP names (the gateway binds to the LAN address it advertises, the
	// server to the site's loopback address).
	Bind, Advertise netip.Addr
	// PortLo and PortHi limit the ports; 0 takes any the system gives, for
	// at most Max sessions of calls Asterisk took (0 is no limit).
	PortLo, PortHi int
	Max            int
	// Emergency reports whether a dialled number is an emergency number;
	// nil knows none.
	Emergency func(dialled string) bool
	// Target, when valid, replaces the address of every SDP this end
	// learns from: the server always sends to its own Asterisk, whatever
	// address Asterisk names in its SDP.
	Target netip.Addr
	// Send puts a datagram into the tunnel.
	Send func(datagram []byte)
	// Missed hears of audio from the tunnel that has nowhere to go: its call may be
	// one from before this end started (Restore). It must not wait or call back.
	Missed func()
	// Idle ends a session that saw no packet for this long; 0 is 5 minutes.
	Idle time.Duration

	mu sync.Mutex
	// sessions are the ones with sockets.
	sessions map[uint32]*session
	calls    map[[sha256.Size]byte]*call
	// claimed are the ports an SDP named for a call that is there, also
	// while its socket is closed.
	claimed          map[int]bool
	ordinary, urgent queue
	closed           bool

	PacketsIn, PacketsOut, BytesIn, BytesOut atomic.Uint64
}

type session struct {
	id   uint32
	call *call
	// port is the RTP port the session has, or had when its sockets were
	// closed: it opens there again, where the party sends to.
	port int
	// early is its place in the queue of a call that waits.
	early *list.Element
	last  atomic.Int64

	// mu guards the sockets, which also need Media.mu to change, and where
	// the party takes and sends RTP and RTCP.
	mu                sync.Mutex
	rtp, rtcp         *net.UDPConn
	rtpPeer, rtcpPeer peer
	// out are the packets on their way to the party.
	out chan outgoing
}

// outgoing is a packet for a session's party. Each session writes its own,
// so Deliver, which serves them all, never waits.
type outgoing struct {
	c      *net.UDPConn
	to     netip.AddrPort
	packet []byte
}

// maxOut is how many packets wait for a party, more than a second of audio.
// Further ones are dropped.
const maxOut = 64

// peer is where a session's party wants its packets: the address its SDP
// names, or the port of that host they come from. Once some came from the
// named port, those from another one are of another call, whose port the
// session has now.
type peer struct {
	at, named netip.AddrPort
	firm      bool
}

func (p *peer) name(at netip.AddrPort) {
	if p.named != at {
		*p = peer{at: at, named: at}
	}
}

// follow reports whether a packet from there is the party's.
func (p *peer) follow(from netip.AddrPort) bool {
	if !p.at.IsValid() || p.at.Addr() != from.Addr() || (p.firm && from != p.named) {
		return false
	}
	p.at, p.firm = from, from == p.named
	return true
}

// ErrNoPorts is a port range with no free pair left.
var ErrNoPorts = errors.New("sbc: no free media ports")

// Sessions is the number of open media sessions.
func (m *Media) Sessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// Busy reports whether a call is there, also one still without ports.
func (m *Media) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)+m.ordinary.calls.Len()+m.urgent.calls.Len() > 0
}

// bind opens a session's sockets, at the ports it had before if they are
// free.
func (m *Media) bind(s *session) bool {
	if s.port != 0 && s.call.known() {
		// Asterisk sends there already: a call it has not answered gives
		// the port back
		for _, o := range m.sessions {
			if o.early != nil && o.port >= s.port-1 && o.port <= s.port+1 {
				m.shut(o)
			}
		}
	}
	rtp, rtcp, err := m.listenPair(s.port)
	if err != nil {
		return false
	}
	delete(m.claimed, s.port)
	s.port = rtp.LocalAddr().(*net.UDPAddr).Port
	m.claimed[s.port] = true
	s.last.Store(time.Now().UnixNano())
	s.mu.Lock()
	s.rtp, s.rtcp, s.out = rtp, rtcp, make(chan outgoing, maxOut)
	go m.write(s.out)
	s.mu.Unlock()
	m.sessions[s.id] = s
	go m.read(s, rtp, false)
	go m.read(s, rtcp, true)
	return true
}

// shut closes a session's sockets. Its call may open them again.
func (m *Media) shut(s *session) {
	if s.rtp == nil {
		return
	}
	if s.early != nil {
		s.call.queue.sessions.Remove(s.early)
		s.early = nil
	}
	delete(m.sessions, s.id)
	s.mu.Lock()
	s.rtp.Close()
	s.rtcp.Close()
	close(s.out)
	s.rtp, s.rtcp = nil, nil
	s.mu.Unlock()
}

// listenPair binds an RTP socket on an even port and the RTCP socket on
// the next one, on prefer if it is free.
func (m *Media) listenPair(prefer int) (*net.UDPConn, *net.UDPConn, error) {
	bind := m.Bind
	if !bind.IsValid() {
		bind = netip.IPv4Unspecified()
	}
	listen := func(port int) (*net.UDPConn, error) {
		return net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(bind, uint16(port))))
	}
	pair := func(port int) (*net.UDPConn, *net.UDPConn, error) {
		rtp, err := listen(port)
		if err != nil {
			return nil, nil, err
		}
		rtcp, err := listen(rtp.LocalAddr().(*net.UDPAddr).Port + 1)
		if err != nil {
			rtp.Close()
			return nil, nil, ErrNoPorts
		}
		return rtp, rtcp, nil
	}
	if prefer != 0 {
		if rtp, rtcp, err := pair(prefer); err == nil {
			return rtp, rtcp, nil
		}
	}
	if m.PortLo == 0 {
		for try := range 50 {
			rtp, rtcp, err := pair(0)
			if err == ErrNoPorts {
				continue
			}
			if err != nil {
				return nil, nil, err
			}
			// Pairs from an even port never overlap. Asterisk may still send
			// another call's audio to a claimed one
			if port := rtp.LocalAddr().(*net.UDPAddr).Port; (port%2 == 1 && try < 40) || (m.claimed[port] && try < 10) {
				rtp.Close()
				rtcp.Close()
				continue
			}
			return rtp, rtcp, nil
		}
		return nil, nil, ErrNoPorts
	}
	pairs := (m.PortHi - m.PortLo + 1) / 2
	start := rand.IntN(pairs)
	for i := range pairs {
		port := m.PortLo + 2*((start+i)%pairs)
		if m.PortLo%2 == 1 {
			port++
		}
		if port+1 > m.PortHi {
			continue
		}
		if rtp, rtcp, err := pair(port); err == nil {
			return rtp, rtcp, nil
		}
	}
	return nil, nil, ErrNoPorts
}

// read sends what the party sends to a socket into the tunnel. The party
// may send from another port than its SDP names (a phone behind its own
// NAT, Asterisk's RTCP); the session follows the source port as long as
// the address is the one it learned.
func (m *Media) read(s *session, c *net.UDPConn, rtcp bool) {
	buf := make([]byte, 2048)
	for {
		n, from, err := c.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		s.mu.Lock()
		p := &s.rtpPeer
		if rtcp {
			p = &s.rtcpPeer
		}
		// A phone may send from another port than it names. Asterisk never does: what comes
		// from another of its ports is of an older call that had this port
		ours := (!m.Target.IsValid() || from == p.named) && p.follow(from)
		s.mu.Unlock()
		if !ours {
			continue
		}
		s.last.Store(time.Now().UnixNano())
		m.PacketsOut.Add(1)
		m.BytesOut.Add(uint64(n))
		if m.Send != nil {
			m.Send(Datagram(s.id, rtcp, buf[:n]))
		}
	}
}

// Deliver sends a datagram from the tunnel to the party, from its
// session's socket, without waiting for it. A session this end has not
// opened yet drops it.
func (m *Media) Deliver(datagram []byte) {
	id, rtcp, packet, err := ParseDatagram(datagram)
	if err != nil {
		return
	}
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		if m.Missed != nil {
			m.Missed()
		}
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, c := s.rtpPeer.at, s.rtp
	if rtcp {
		t, c = s.rtcpPeer.at, s.rtcp
	}
	if !t.IsValid() && m.Missed != nil {
		m.Missed()
	}
	if !t.IsValid() || c == nil {
		return
	}
	s.last.Store(time.Now().UnixNano())
	select {
	case s.out <- outgoing{c, t, packet}:
	default:
	}
}

// write sends a session's packets to its party until the session is shut.
func (m *Media) write(out <-chan outgoing) {
	for o := range out {
		// Counted before the write, so a reader that saw the packet arrive
		// also sees it counted.
		m.PacketsIn.Add(1)
		m.BytesIn.Add(uint64(len(o.packet)))
		if _, err := o.c.WriteToUDPAddrPort(o.packet, o.to); err != nil {
			m.PacketsIn.Add(^uint64(0))
			m.BytesIn.Add(^uint64(len(o.packet) - 1))
		}
	}
}

// Learn takes a message of this end's own party, on its way into the
// tunnel: what it says about its call, and where it wants the audio of each
// media line. flow is the phone's (ParseFlow).
func (m *Media) Learn(flow string, msg *Message) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, over := m.follow(flow, msg, m.Phones)
	if c != nil && msg.negotiates() {
		for _, ml := range MediaLines(msg.Body) {
			s := m.line(c, msg.CallID(), ml.Index)
			if s == nil {
				break
			}
			if ml.Port == 0 || !ml.Addr.IsValid() {
				continue
			}
			addr := ml.Addr.Unmap()
			if m.Target.IsValid() {
				addr = m.Target
			}
			s.mu.Lock()
			s.rtpPeer.name(netip.AddrPortFrom(addr, uint16(ml.Port)))
			s.rtcpPeer.name(netip.AddrPortFrom(addr, uint16(ml.RTCPPort)))
			s.mu.Unlock()
			m.open(s)
		}
	}
	if over {
		m.end(c)
	}
}

// Stream is the audio or video of a call that was there before this end started: the
// index of its m= line, the port this end had for it, 0 before the call is answered, and
// where the party takes it.
type Stream struct {
	Index int
	Port  int
	Party netip.AddrPort
}

// Before is a call from before this end started, as its party still has it.
type Before struct {
	CallID string
	// FromPhone is a call a phone started, Answered one that is up.
	FromPhone, Answered bool
	// Owner is who its ports count for, Dialled the number that was called.
	Owner, Dialled string
	Streams        []Stream
}

// Restore takes a call back: the party sends its audio to the port it knows, so the call
// gets that one again. What this end knows of the call already stays. opened says
// that the call has ports now that it did not have, and same that they are the old ones.
func (m *Media) Restore(b Before) (opened, same bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || b.CallID == "" {
		return false, false
	}
	m.init()
	key := sha256.Sum256([]byte(b.CallID))
	c := m.calls[key]
	if c == nil {
		// heard: the party has the call, so it is no INVITE that nobody answers
		now := time.Now()
		c = &call{key: key, fromPhone: b.FromPhone, owner: b.Owner, heard: true, answered: b.Answered, restored: true,
			emergency: m.Emergency != nil && m.Emergency(b.Dialled), began: now, last: now}
		m.calls[key] = c
	}
	if !c.known() {
		return false, false // the phone asks anew, with ports of its own
	}
	for _, st := range b.Streams {
		s := m.line(c, b.CallID, st.Index)
		if s == nil || !st.Party.IsValid() {
			continue
		}
		s.mu.Lock()
		if !s.rtpPeer.at.IsValid() {
			s.rtpPeer.name(st.Party)
			s.rtcpPeer.name(netip.AddrPortFrom(st.Party.Addr(), st.Party.Port()+1))
		}
		s.mu.Unlock()
		if s.port == 0 && st.Port != 0 {
			s.port = st.Port
			if m.open(s) {
				same = s.port == st.Port && (same || !opened)
				opened = true
			}
		}
	}
	return opened, same
}

// SetAdvertise changes the address the SDP names, for the calls to come.
func (m *Media) SetAdvertise(a netip.Addr) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Advertise = a
}

// Rewrite takes a message from the tunnel for this end's own party: what
// it says about its call, and it points the SDP at the sessions' sockets,
// opening them. A line that gets none names a port nobody listens on, so
// the call goes on instead of being refused; a line over MaxMediaLines is
// turned off.
func (m *Media) Rewrite(flow string, msg *Message) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, over := m.follow(flow, msg, !m.Phones)
	if msg.negotiates() {
		adv := m.Advertise
		if !adv.IsValid() {
			adv = m.Bind
		}
		msg.Body = RewriteSDP(msg.Body, func(index int) (Local, bool) {
			l := Local{Addr: adv, Port: discardPort, RTCPPort: discardPort}
			if c != nil {
				if s := m.line(c, msg.CallID(), index); s != nil && m.open(s) {
					l.Port, l.RTCPPort = s.port, s.port+1
				}
			}
			return l, index < MaxMediaLines
		})
	}
	if over {
		m.end(c)
	}
}

// Sweep ends the calls nobody answers, closes the sockets of those without
// a packet or a message for Idle, and forgets the ones that are long over.
func (m *Media) Sweep(now time.Time) {
	idle := m.Idle
	if idle <= 0 {
		idle = 5 * time.Minute
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.calls {
		last := c.last
		for _, s := range c.lines {
			if s != nil {
				if t := time.Unix(0, s.last.Load()); t.After(last) {
					last = t
				}
			}
		}
		switch quiet := now.Sub(last); {
		case !c.heard && now.Sub(c.began) >= unanswered, quiet >= forgotten:
			m.end(c)
		case quiet >= idle:
			for _, s := range c.lines {
				if s != nil {
					m.shut(s)
				}
			}
		}
	}
}

// Close ends every call; later ones get no ports.
func (m *Media) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for _, c := range m.calls {
		m.end(c)
	}
}
