package phonefarm

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"slices"
	"time"

	"github.com/pion/srtp/v3"
	"github.com/pion/transport/v5/packetio"
)

// DTLSStack does the DTLS handshakes of a phone with DTLSSRTP. Package
// phonefarm/farmdtls has one. It is not part of this package because the
// server's real-network test uses the farm, and the server needs no DTLS.
type DTLSStack interface {
	// Fingerprint is the SHA-256 fingerprint of the phone's certificate
	// as SDP writes it: AB:CD:...
	Fingerprint() string
	// Handshake shakes hands over conn with remote, as the client or the
	// server, and refuses a far side whose certificate does not have the
	// fingerprint. It ends when ctx does.
	Handshake(ctx context.Context, conn net.PacketConn, remote net.Addr, client bool, fingerprint string) (*DTLSSession, error)
}

// DTLSSession is a finished handshake: the SRTP keys both sides agreed on.
type DTLSSession struct {
	Profile               srtp.ProtectionProfile
	LocalKey, LocalSalt   []byte
	RemoteKey, RemoteSalt []byte
	Close                 func() error
}

// dtlsMedia is what a media session with DTLS-SRTP holds besides the SRTP
// contexts. The media session's mu guards the fields below in.
type dtlsMedia struct {
	stack DTLSStack
	login iceLogin
	in    *packetio.Buffer // DTLS packets for the handshake

	mid       string
	role      string        // this side's a=setup once agreed: active or passive
	peer      *net.UDPAddr  // the address ICE nominated
	nominated chan struct{} // closed when an address is nominated
	settled   bool          // nominated is closed
	restart   bool          // this side offered a new ICE login

	// controlling is set for the side that placed the call; it sends
	// checks to the far side's candidates and remembers what for.
	controlling bool
	remote      iceLogin
	candidates  []*net.UDPAddr
	valid       *net.UDPAddr      // the candidate that answered first
	checks      map[[12]byte]bool // sent checks; true for a nomination
}

func newDTLSMedia(stack DTLSStack) *dtlsMedia {
	return &dtlsMedia{stack: stack, login: newICELogin(), in: packetio.NewBuffer(), mid: "0", nominated: make(chan struct{}), checks: map[[12]byte]bool{}}
}

// describe adds this side's part to an SDP it sends. offer tells whether
// the SDP is an offer, which leaves the DTLS roles to the far side.
func (d *dtlsMedia) describe(s *sdpAudio, offer bool) {
	s.profile = profileDTLS
	s.ice = d.login
	s.fingerprint = d.stack.Fingerprint()
	s.mid, s.rtcpMux = d.mid, true
	s.setup = d.role
	if offer {
		s.setup = "actpass"
	}
}

// dtlsProblem says why an SDP with DTLS-SRTP cannot be taken, or "".
func (s *sdpAudio) dtlsProblem() string {
	switch {
	case s.fingerprint == "":
		return "DTLS-SRTP without a sha-256 fingerprint"
	case s.ice.ufrag == "" || s.ice.pwd == "" || len(s.candidates) == 0:
		return "DTLS-SRTP without ICE"
	case !s.rtcpMux:
		return "DTLS-SRTP without rtcp-mux"
	}
	return ""
}

// startDTLSLocked agrees the DTLS role from the far side's SDP and starts
// the handshake, once for the call: later offers keep the connection.
func (m *mediaSession) startDTLSLocked(remote *sdpAudio) error {
	d := m.dtls
	if !remote.dtls() {
		return errors.New("phonefarm: the far side does not use DTLS-SRTP and this phone does")
	}
	if why := remote.dtlsProblem(); why != "" {
		return errors.New("phonefarm: the far side sent " + why)
	}
	select {
	case <-m.stop:
		return errors.New("phonefarm: media is closed")
	default:
	}
	if m.dtlsStarted {
		if d.restart {
			// The keys stay, only the address is found anew.
			d.restart, d.settled, d.nominated = false, false, make(chan struct{})
			d.remote, d.candidates, d.valid, d.checks = remote.ice, remote.candidates, nil, map[[12]byte]bool{}
			m.startNominatingLocked()
		}
		return nil
	}
	if d.role == "" { // this side offered
		d.role, d.controlling = answerSetup(remote.setup), true
	}
	d.remote, d.candidates = remote.ice, remote.candidates
	m.dtlsStarted = true
	client, fingerprint := d.role == "active", remote.fingerprint
	m.startNominatingLocked()
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.shakeHands(client, fingerprint)
	}()
	return nil
}

func (m *mediaSession) startNominatingLocked() {
	if !m.dtls.controlling {
		return
	}
	done := m.dtls.nominated
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.nominate(done)
	}()
}

// answerSetup is the DTLS role that goes with the far side's a=setup: this
// side is the client unless the far side wants to be.
func answerSetup(remote string) string {
	if remote == "active" {
		return "passive"
	}
	return "active"
}

// nominate checks the far side's candidates until one is nominated,
// which closes done.
func (m *mediaSession) nominate(done <-chan struct{}) {
	d := m.dtls
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		m.mu.Lock()
		to, nominating := d.candidates, d.valid != nil
		if nominating {
			to = []*net.UDPAddr{d.valid}
		}
		var id [12]byte
		_, _ = rand.Read(id[:])
		d.checks[id] = nominating
		pkt, conn := d.remote.check(d.login, id, nominating), m.conn
		m.mu.Unlock()
		for _, a := range to {
			_, _ = conn.WriteToUDP(pkt, a)
		}
		select {
		case <-done:
			return
		case <-m.stop:
			return
		case <-tick.C:
		}
	}
}

// checkAnswered takes the answer to one of this side's checks.
func (m *mediaSession) checkAnswered(pkt []byte, from *net.UDPAddr) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.dtls
	id, ok := d.remote.answered(pkt)
	nomination, sent := d.checks[id]
	switch {
	case !ok || !sent:
	case nomination:
		m.nominateLocked(from)
	case d.valid == nil:
		d.valid = from
	}
}

// shakeHands waits for ICE's nomination, does the DTLS
// handshake and sets the SRTP keys. The DTLS connection stays up until the
// media ends.
func (m *mediaSession) shakeHands(client bool, fingerprint string) {
	select {
	case <-m.dtls.nominated:
	case <-m.stop:
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() {
		select {
		case <-m.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	s, err := m.dtls.stack.Handshake(ctx, dtlsConn{m}, m.dtlsPeer(), client, fingerprint)
	if err != nil {
		m.logf("media: DTLS handshake failed: %v", err)
		return
	}
	defer s.Close()
	enc, err := srtp.CreateContext(s.LocalKey, s.LocalSalt, s.Profile)
	var dec *srtp.Context
	if err == nil {
		dec, err = srtp.CreateContext(s.RemoteKey, s.RemoteSalt, s.Profile)
	}
	if err != nil {
		m.logf("media: SRTP keys from DTLS: %v", err)
		return
	}
	m.mu.Lock()
	m.enc, m.dec = enc, dec
	m.notifyLocked()
	m.mu.Unlock()
	role := "server"
	if client {
		role = "client"
	}
	m.logf("media: DTLS-SRTP as the DTLS %s with %s", role, s.Profile)
	<-m.stop
}

func (m *mediaSession) dtlsPeer() *net.UDPAddr {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dtls.peer
}

// receiveMuxed takes the packets that share the socket with SRTP, told
// apart by their first byte (RFC 7983), and reports whether pkt was one.
func (m *mediaSession) receiveMuxed(conn *net.UDPConn, pkt []byte, from *net.UDPAddr) bool {
	d := m.dtls
	switch b := pkt[0]; {
	case b < 4:
		answer, nominated, ok := d.login.answerCheck(pkt, from)
		m.mu.Lock()
		if ok && d.controlling && !slices.ContainsFunc(d.candidates, func(c *net.UDPAddr) bool { return c.IP.Equal(from.IP) && c.Port == from.Port }) {
			// A far side behind a NAT is reached where its check came from (a
			// peer-reflexive candidate, RFC 8445 7.3.1.3)
			d.candidates = append(slices.Clone(d.candidates), from)
		}
		m.mu.Unlock()
		if !ok {
			m.checkAnswered(pkt, from)
			return true
		}
		_, _ = conn.WriteToUDP(answer, from)
		if !nominated {
			return true
		}
		m.mu.Lock()
		m.nominateLocked(from)
		m.mu.Unlock()
		return true
	case b >= 20 && b < 64:
		_, _ = d.in.Write(pkt, nil)
		return true
	case b >= 128 && b < 192:
		// RTCP next to RTP (RFC 5761); the farm does not read it.
		return pkt[1] >= 192 && pkt[1] < 224
	}
	return true
}

// nominateLocked makes addr the address this side sends to.
func (m *mediaSession) nominateLocked(addr *net.UDPAddr) {
	d := m.dtls
	if d.peer == nil || d.peer.String() != addr.String() {
		m.logf("media: ICE nominated %s", addr)
	}
	d.peer, m.remote = addr, addr
	if !d.settled {
		d.settled = true
		close(d.nominated)
	}
}

// dtlsConn is the packet connection a DTLS handshake runs over: the DTLS
// packets of the media socket.
type dtlsConn struct{ m *mediaSession }

func (c dtlsConn) ReadFrom(b []byte) (int, net.Addr, error) {
	n, _, err := c.m.dtls.in.Read(b, nil)
	return n, c.m.dtlsPeer(), err
}

func (c dtlsConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	conn, _ := c.m.socket()
	n, err := conn.WriteToUDP(b, c.m.dtlsPeer())
	if err != nil {
		return n, fmt.Errorf("phonefarm: send DTLS: %w", err)
	}
	return n, nil
}

func (c dtlsConn) Close() error                      { return c.m.dtls.in.Close() }
func (c dtlsConn) LocalAddr() net.Addr               { _, a := c.m.socket(); return a }
func (c dtlsConn) SetDeadline(t time.Time) error     { return c.m.dtls.in.SetReadDeadline(t) }
func (c dtlsConn) SetReadDeadline(t time.Time) error { return c.m.dtls.in.SetReadDeadline(t) }
func (c dtlsConn) SetWriteDeadline(time.Time) error  { return nil }
