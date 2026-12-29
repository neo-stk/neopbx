package phonefarm

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pion/srtp/v3"
)

// RTPStats are the basics of a call's media stream that a test may assert on.
type RTPStats struct {
	// PacketsSent counts audio and DTMF packets this phone sent.
	PacketsSent int
	// PacketsReceived counts every RTP packet received, of any payload type.
	PacketsReceived int
	// PacketsLost is the number of packets missing from the sequence
	// numbers received, summed over all senders (SSRCs).
	PacketsLost int
	// Sources lists the addresses media came from, in the order they first
	// sent, as host:port.
	Sources []string
	// SSRCs is the number of distinct senders seen.
	SSRCs int
}

// LastSource is the address of the newest media source, or "".
func (s RTPStats) LastSource() string {
	if len(s.Sources) == 0 {
		return ""
	}
	return s.Sources[len(s.Sources)-1]
}

// DTMFMode chooses how a phone sends DTMF.
type DTMFMode int

const (
	// DTMFRFC4733 sends DTMF as RTP events (RFC 4733), the default.
	DTMFRFC4733 DTMFMode = iota
	// DTMFInband sends DTMF as dual tones in the audio.
	DTMFInband
	// DTMFInfo sends DTMF as SIP INFO requests (application/dtmf-relay).
	DTMFInfo
)

// DTMF timing: a key sounds for 100 ms and is followed by a 60 ms gap.
const (
	dtmfOnTicks  = 5
	dtmfGapTicks = 3
)

type dtmfJob struct {
	key   rune
	code  uint8
	mode  DTMFMode
	tick  int
	ts    uint32
	low   float64
	high  float64
	done  chan struct{}
	ended bool
	// on is how many ticks the key sounds.
	on int
}

type ssrcState struct {
	base, highest uint32 // extended sequence numbers
	received      int
	lastEventTS   uint32
	haveEvent     bool
}

// mediaSession is one RTP stream: it sends this phone's tone and DTMF and
// analyses what it receives.
type mediaSession struct {
	logf  func(format string, args ...any)
	conn  *net.UDPConn
	laddr *net.UDPAddr
	an    *analyser

	mu        sync.Mutex
	changed   chan struct{}
	remote    *net.UDPAddr
	sdpRemote *net.UDPAddr // the address in the far side's SDP
	symmetric bool         // send to where the far side's RTP comes from
	send      audioCodec
	sendPT    uint8 // payload type of the chosen codec toward the far side
	eventPT   int   // payload type of telephone-event toward the far side, -1 if none
	eventRate int   // its clock rate
	recv      map[uint8]audioCodec
	recvEvent map[uint8]bool
	sending   bool // the negotiated direction lets this side send
	paused    bool // a test stopped sending packets on purpose
	muted     bool // packets carry silence instead of the tone
	sendWith  func(pkt []byte, from *net.UDPConn, to *net.UDPAddr)
	tones     []float64
	osc       oscillator
	jobs      []*dtmfJob
	ssrc      uint32
	seq       uint16
	ts        uint32
	stats     RTPStats
	ssrcs     map[uint32]*ssrcState
	digits    []rune
	inbandSet int
	// keyLengths is how long each key received as an RFC 4733 event was, at 8 kHz
	keyLengths []time.Duration

	// SDES-SRTP. localKey is this side's master key and salt, cryptoTag
	// the tag of the a=crypto line in use, remoteKey the far side's key.
	// enc protects what this side sends, dec checks and opens what it
	// receives; nil until the keys are agreed.
	sdes      bool
	localKey  []byte
	cryptoTag int
	remoteKey []byte
	enc, dec  *srtp.Context
	// early counts the packets that came before the keys were agreed: the
	// far side finishes the handshake first and speaks at once. rejected
	// counts the ones the keys do not open: a wrong key or a broken tag.
	early, rejected int

	// dtls is set for a phone with DTLSSRTP: enc and dec then come from
	// the handshake, which starts with the first agreed SDP.
	dtls        *dtlsMedia
	dtlsStarted bool

	stop     chan struct{}
	received chan struct{} // closed when the last receive loop is over
	wg       sync.WaitGroup
}

func newMediaSession(ip net.IP, tone float64, window int, sec MediaSecurity, stack DTLSStack, logf func(string, ...any)) (*mediaSession, error) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: ip})
	if err != nil {
		return nil, fmt.Errorf("phonefarm: open RTP socket: %w", err)
	}
	var b [10]byte
	_, _ = rand.Read(b[:])
	m := &mediaSession{
		logf:      logf,
		conn:      conn,
		laddr:     conn.LocalAddr().(*net.UDPAddr),
		an:        newAnalyser(8000, window),
		changed:   make(chan struct{}),
		eventPT:   -1,
		recv:      map[uint8]audioCodec{},
		recvEvent: map[uint8]bool{},
		tones:     []float64{tone},
		osc:       oscillator{rate: 8000},
		ssrc:      binary.BigEndian.Uint32(b[0:4]),
		seq:       binary.BigEndian.Uint16(b[4:6]),
		ts:        binary.BigEndian.Uint32(b[6:10]),
		ssrcs:     map[uint32]*ssrcState{},
		stop:      make(chan struct{}),
		cryptoTag: 1,
	}
	switch sec {
	case SDESSRTP:
		m.sdes = true
		m.localKey = newSDESKey()
	case DTLSSRTP:
		m.dtls = newDTLSMedia(stack)
	}
	m.startReceivingLocked()
	m.wg.Add(1)
	go m.sendLoop()
	return m, nil
}

// close stops both loops and closes the socket. It is safe to call twice.
func (m *mediaSession) close() {
	m.mu.Lock()
	select {
	case <-m.stop:
		m.mu.Unlock()
		return
	default:
	}
	close(m.stop)
	for _, j := range m.jobs {
		close(j.done)
	}
	m.jobs = nil
	conn := m.conn
	m.mu.Unlock()
	_ = conn.Close()
	if m.dtls != nil {
		_ = m.dtls.in.Close()
	}
	m.wg.Wait()
}

// socket is the media socket and its address.
func (m *mediaSession) socket() (*net.UDPConn, *net.UDPAddr) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conn, m.laddr
}

// move replaces the media socket by one with another port. With restart the
// next offer has a new ICE login.
func (m *mediaSession) move(restart bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case <-m.stop:
		return errors.New("phonefarm: media is closed")
	default:
	}
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: m.laddr.IP})
	if err != nil {
		return fmt.Errorf("phonefarm: open RTP socket: %w", err)
	}
	old := m.conn
	m.conn, m.laddr = conn, conn.LocalAddr().(*net.UDPAddr)
	if restart {
		m.dtls.login, m.dtls.restart = newICELogin(), true
	}
	m.logf("media: moved to %s", m.laddr)
	m.startReceivingLocked()
	return old.Close()
}

// startReceivingLocked reads from the media socket, once the loop of the
// socket before is over: the decoders take one packet at a time.
func (m *mediaSession) startReceivingLocked() {
	conn, before, done := m.conn, m.received, make(chan struct{})
	m.received = done
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer close(done)
		if before != nil {
			<-before
		}
		m.receiveLoop(conn)
	}()
}

// secured tells whether audio goes only as SRTP.
func (m *mediaSession) secured() bool { return m.sdes || m.dtls != nil }

func (m *mediaSession) notifyLocked() {
	close(m.changed)
	m.changed = make(chan struct{})
}

// offer builds the local SDP for an offer with the given codecs.
func (m *mediaSession) localSDP(codecs []audioCodec, dir Direction, id, version uint64) *sdpAudio {
	_, at := m.socket()
	s := &sdpAudio{sessionID: id, version: version, addr: at.IP, port: at.Port, direction: dir, ptime: 20}
	for _, c := range codecs {
		s.formats = append(s.formats, sdpFormat{pt: c.payloadType(), name: string(c.codec()), clock: c.clockRate()})
	}
	s.formats = append(s.formats, sdpFormat{pt: telephoneEventPT, name: "telephone-event", clock: 8000})
	if _, ok := s.find(string(Opus)); ok {
		s.formats = append(s.formats, sdpFormat{pt: telephoneEventPT48, name: "telephone-event", clock: 48000})
	}
	m.secure(s, true)
	return s
}

// secure adds this side's SDES key, or its DTLS and ICE part, to an offer
// or answer it sends.
func (m *mediaSession) secure(s *sdpAudio, offer bool) {
	m.mu.Lock()
	if m.dtls != nil {
		m.dtls.describe(s, offer)
	}
	m.mu.Unlock()
	if !m.sdes {
		return
	}
	m.mu.Lock()
	tag := m.cryptoTag
	m.mu.Unlock()
	s.profile = "RTP/SAVP"
	s.crypto = []sdpCrypto{{tag: tag, suite: sdesSuite, key: m.localKey}}
}

// answerDTLS takes what an answer repeats or decides from a DTLS offer: the
// stream's name and, the first time, the DTLS roles.
func (m *mediaSession) answerDTLS(offer *sdpAudio) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if offer.mid != "" {
		m.dtls.mid = offer.mid
	}
	if m.dtls.role == "" {
		m.dtls.role = answerSetup(offer.setup)
	}
}

// useCryptoTag answers an offer's a=crypto line with its tag.
func (m *mediaSession) useCryptoTag(tag int) {
	m.mu.Lock()
	m.cryptoTag = tag
	m.mu.Unlock()
}

// applyKeysLocked sets up SRTP from the far side's SDP.
func (m *mediaSession) applyKeysLocked(remote *sdpAudio) error {
	if m.dtls != nil {
		return m.startDTLSLocked(remote)
	}
	if !m.sdes {
		if remote.srtp() {
			return errors.New("phonefarm: the far side uses SRTP and this phone does not")
		}
		return nil
	}
	c, ok := pickCrypto(remote)
	if !ok || !remote.srtp() {
		return fmt.Errorf("phonefarm: the far side sent no usable %s key", sdesSuite)
	}
	if m.enc == nil {
		enc, err := srtpContext(m.localKey)
		if err != nil {
			return err
		}
		m.enc = enc
	}
	if !bytes.Equal(c.key, m.remoteKey) {
		dec, err := srtpContext(c.key)
		if err != nil {
			return err
		}
		m.dec, m.remoteKey = dec, c.key
		m.logf("media: SRTP with %s, crypto tag %d", sdesSuite, c.tag)
	}
	return nil
}

// apply sets what the far side's SDP says: where to send, which codec and
// which payload types to expect. local is the SDP this side sent (offer or
// answer); remote is the far side's. send tells whether to send audio.
func (m *mediaSession) apply(remote *sdpAudio, local *sdpAudio, send bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var chosen audioCodec
	// The first codec in the answer is the one both sides use. When this
	// side answered, its own SDP lists only the chosen codec first.
	for _, f := range local.formats {
		if _, ok := remote.find(f.name); !ok {
			continue
		}
		if m.send != nil && strings.EqualFold(string(m.send.codec()), f.name) {
			// A codec with state goes on where it was
			chosen = m.send
			break
		}
		c, err := newAudioCodec(Codec(f.name))
		if err != nil {
			continue
		}
		chosen = c
		break
	}
	if chosen == nil {
		return fmt.Errorf("phonefarm: no common codec with the far side")
	}
	if err := m.applyKeysLocked(remote); err != nil {
		return err
	}
	rf, _ := remote.find(string(chosen.codec()))
	m.send = chosen
	m.sendPT = rf.pt
	m.eventPT = -1
	if ev, ok := remote.findEvent(chosen.clockRate()); ok {
		m.eventPT, m.eventRate = int(ev.pt), ev.clock
	}
	for _, f := range append(append([]sdpFormat{}, remote.formats...), local.formats...) {
		if strings.EqualFold(f.name, "telephone-event") {
			m.recvEvent[f.pt] = true
			continue
		}
		if c := m.recv[f.pt]; c != nil && strings.EqualFold(string(c.codec()), f.name) {
			continue
		}
		if c, err := newAudioCodec(Codec(f.name)); err == nil {
			m.recv[f.pt] = c
		}
	}
	if m.dtls == nil { // with ICE the far side's nomination says where to send
		addr := &net.UDPAddr{IP: remote.addr, Port: remote.port}
		if !m.symmetric || m.sdpRemote == nil || m.sdpRemote.String() != addr.String() {
			m.remote = addr
		}
		m.sdpRemote = addr
	}
	m.sending = send
	m.logf("media: %s/%d with %s, far side %s, sending %v", chosen.codec(), rf.pt, net.JoinHostPort(remote.addr.String(), strconv.Itoa(remote.port)), remote.direction, send)
	m.notifyLocked()
	return nil
}

// setSending allows or stops sending and returns whether it was allowed.
func (m *mediaSession) setSending(ok bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	was := m.sending
	m.sending = ok
	return was
}

func (m *mediaSession) setTones(hz ...float64) {
	m.mu.Lock()
	m.tones = append([]float64(nil), hz...)
	m.mu.Unlock()
}

func (m *mediaSession) setMuted(on bool) {
	m.mu.Lock()
	m.muted = on
	m.mu.Unlock()
}

func (m *mediaSession) setPaused(on bool) {
	m.mu.Lock()
	m.paused = on
	m.mu.Unlock()
}

// sendLoop sends one packet every 20 ms while sending is allowed.
func (m *mediaSession) sendLoop() {
	defer m.wg.Done()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	pcm := make([]int16, 160)
	buf := make([]byte, 0, 12+320)
	for {
		select {
		case <-m.stop:
			return
		case <-tick.C:
		}
		m.mu.Lock()
		pkts := m.nextPacketsLocked(pcm, buf)
		remote, conn, sendWith := m.remote, m.conn, m.sendWith
		if m.enc != nil {
			for i, p := range pkts {
				sp, err := m.enc.EncryptRTP(nil, p, nil)
				if err != nil {
					m.logf("media: SRTP protect failed: %v", err)
					pkts = nil
					break
				}
				pkts[i] = sp
			}
		} else if m.secured() {
			pkts = nil // no keys yet: nothing goes out in the clear
		}
		m.mu.Unlock()
		for _, p := range pkts {
			if sendWith != nil {
				sendWith(p, conn, remote)
				continue
			}
			if _, err := conn.WriteToUDP(p, remote); err != nil && !errors.Is(err, net.ErrClosed) { // the media ended or moved
				m.logf("media: send failed: %v", err)
			}
		}
	}
}

// nextPacketsLocked builds the packets of one 20 ms tick.
func (m *mediaSession) nextPacketsLocked(pcm []int16, buf []byte) [][]byte {
	ts := m.ts
	if m.send != nil {
		m.ts += uint32(m.send.clockRate() / 50)
	} else {
		m.ts += 160
	}
	if m.remote == nil || m.send == nil || !m.sending || m.paused {
		return nil
	}
	if len(m.jobs) > 0 {
		j := m.jobs[0]
		if j.mode == DTMFRFC4733 && m.eventPT >= 0 {
			return m.eventPacketsLocked(j, ts)
		}
		freqs := []float64{j.low, j.high}
		if j.tick >= j.on {
			freqs = nil
		}
		m.osc.fill(pcm, freqs...)
		j.tick++
		if j.tick >= j.on+dtmfGapTicks {
			m.finishJobLocked()
		}
		return [][]byte{m.audioPacketLocked(pcm, buf, ts, false)}
	}
	if m.muted {
		m.osc.fill(pcm)
	} else {
		m.osc.fill(pcm, m.tones...)
	}
	return [][]byte{m.audioPacketLocked(pcm, buf, ts, false)}
}

func (m *mediaSession) finishJobLocked() {
	j := m.jobs[0]
	m.jobs = m.jobs[1:]
	close(j.done)
}

func (m *mediaSession) header(buf []byte, pt uint8, marker bool, ts uint32) []byte {
	b := buf[:12]
	b[0] = 0x80
	b[1] = pt & 0x7F
	if marker {
		b[1] |= 0x80
	}
	binary.BigEndian.PutUint16(b[2:], m.seq)
	binary.BigEndian.PutUint32(b[4:], ts)
	binary.BigEndian.PutUint32(b[8:], m.ssrc)
	m.seq++
	m.stats.PacketsSent++
	return b
}

func (m *mediaSession) audioPacketLocked(pcm []int16, buf []byte, ts uint32, marker bool) []byte {
	b := m.header(buf, m.sendPT, marker, ts)
	b = m.send.encode(b, pcm)
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

// eventPacketsLocked sends a DTMF key as RFC 4733 events: one packet per
// tick while it sounds with a growing duration, then three end packets, then a
// gap of normal audio.
func (m *mediaSession) eventPacketsLocked(j *dtmfJob, ts uint32) [][]byte {
	if j.tick == 0 {
		j.ts = ts
	}
	var out [][]byte
	perTick := m.eventRate / 50
	switch {
	case j.tick < j.on:
		out = append(out, m.eventPacketLocked(j, uint16((j.tick+1)*perTick), false, j.tick == 0))
	case j.tick == j.on:
		for range 3 {
			out = append(out, m.eventPacketLocked(j, uint16(j.on*perTick), true, false))
		}
	default:
		pcm := make([]int16, 160)
		if m.muted {
			m.osc.fill(pcm)
		} else {
			m.osc.fill(pcm, m.tones...)
		}
		out = append(out, m.audioPacketLocked(pcm, make([]byte, 0, 12+320), ts, false))
	}
	j.tick++
	if j.tick > j.on+dtmfGapTicks {
		m.finishJobLocked()
	}
	return out
}

func (m *mediaSession) eventPacketLocked(j *dtmfJob, duration uint16, end, marker bool) []byte {
	b := m.header(make([]byte, 12, 16), uint8(m.eventPT), marker, j.ts)
	flags := byte(10) // volume -10 dBm0
	if end {
		flags |= 0x80
	}
	b = append(b, j.code, flags, byte(duration>>8), byte(duration))
	return b
}

// queueDTMF sends keys one after the other and waits until they are sent.
func (m *mediaSession) queueDTMF(ctx context.Context, keys string, mode DTMFMode, on int) error {
	var jobs []*dtmfJob
	for _, k := range keys {
		code, err := dtmfEventCode(k)
		if err != nil {
			return err
		}
		low, high, _ := dtmfFrequencies(k)
		jobs = append(jobs, &dtmfJob{key: k, code: code, mode: mode, low: low, high: high, on: on, done: make(chan struct{})})
	}
	m.mu.Lock()
	select {
	case <-m.stop:
		m.mu.Unlock()
		return errors.New("phonefarm: media is closed")
	default:
	}
	if mode == DTMFRFC4733 && m.eventPT < 0 && m.send != nil {
		m.mu.Unlock()
		return errors.New("phonefarm: the far side did not accept telephone-event; use in-band DTMF")
	}
	m.jobs = append(m.jobs, jobs...)
	m.mu.Unlock()
	for _, j := range jobs {
		select {
		case <-j.done:
		case <-ctx.Done():
			return fmt.Errorf("phonefarm: sending DTMF %q: %w", keys, ctx.Err())
		}
	}
	return nil
}

// receiveLoop reads RTP until the socket closes.
func (m *mediaSession) receiveLoop(conn *net.UDPConn) {
	buf := make([]byte, 2048)
	var pcm []int16
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		now := time.Now()
		pkt := buf[:n]
		if m.dtls != nil && n > 1 && m.receiveMuxed(conn, pkt, from) {
			continue
		}
		if n < 12 || pkt[0]>>6 != 2 {
			continue
		}
		if m.secured() {
			m.mu.Lock()
			if m.dec == nil {
				m.early++
				if m.early == 1 {
					m.logf("media: an SRTP packet came before the keys")
				}
				m.mu.Unlock()
				continue
			}
			var err error
			pkt, err = m.dec.DecryptRTP(nil, pkt, nil)
			if err != nil {
				// Not ours, or not authentic: dropped, as a phone does.
				m.rejected++
				if m.rejected == 1 {
					m.logf("media: dropped an SRTP packet: %v", err)
				}
				m.mu.Unlock()
				continue
			}
			m.mu.Unlock()
		}
		pt := pkt[1] & 0x7F
		seq := binary.BigEndian.Uint16(pkt[2:])
		ts := binary.BigEndian.Uint32(pkt[4:])
		ssrc := binary.BigEndian.Uint32(pkt[8:])
		payload, ok := rtpPayload(pkt)
		if !ok {
			continue
		}
		m.mu.Lock()
		m.countLocked(from.String(), ssrc, seq)
		if m.symmetric && m.dtls == nil && m.remote != nil && m.remote.String() != from.String() {
			m.logf("media: sending to %s, where the far side's audio comes from", from)
			m.remote = from
		}
		var codec audioCodec
		if m.recvEvent[pt] {
			m.eventLocked(ssrc, ts, payload)
		} else {
			codec = m.recv[pt]
			if codec == nil {
				// Before the answer arrives (early media), accept the
				// static G.711 types.
				if c, ok := staticCodec(pt); ok {
					codec = c
				}
			}
		}
		m.notifyLocked()
		m.mu.Unlock()
		if codec != nil {
			pcm = codec.decode(pcm[:0], payload)
			m.an.push(pcm, now)
			in := m.an.inband()
			m.mu.Lock()
			if len(in) > m.inbandSet {
				for _, k := range in[m.inbandSet:] {
					m.digits = append(m.digits, k)
					m.logf("media: received DTMF %c (in-band)", k)
				}
				m.inbandSet = len(in)
				m.notifyLocked()
			}
			m.mu.Unlock()
		}
	}
}

func staticCodec(pt uint8) (audioCodec, bool) {
	switch pt {
	case 0:
		c, _ := newAudioCodec(PCMU)
		return c, true
	case 8:
		c, _ := newAudioCodec(PCMA)
		return c, true
	case 9:
		c, _ := newAudioCodec(G722)
		return c, true
	}
	return nil, false
}

// rtpPayload strips the RTP header, CSRCs, extension and padding.
func rtpPayload(pkt []byte) ([]byte, bool) {
	cc := int(pkt[0] & 0x0F)
	off := 12 + 4*cc
	if len(pkt) < off {
		return nil, false
	}
	if pkt[0]&0x10 != 0 {
		if len(pkt) < off+4 {
			return nil, false
		}
		off += 4 + 4*int(binary.BigEndian.Uint16(pkt[off+2:]))
		if len(pkt) < off {
			return nil, false
		}
	}
	end := len(pkt)
	if pkt[0]&0x20 != 0 {
		pad := int(pkt[end-1])
		if pad == 0 || end-pad < off {
			return nil, false
		}
		end -= pad
	}
	return pkt[off:end], true
}

func (m *mediaSession) countLocked(from string, ssrc uint32, seq uint16) {
	m.stats.PacketsReceived++
	known := false
	for _, s := range m.stats.Sources {
		if s == from {
			known = true
			break
		}
	}
	if !known || m.stats.LastSource() != from {
		if known {
			// Move a returning source to the end so LastSource is right.
			out := m.stats.Sources[:0]
			for _, s := range m.stats.Sources {
				if s != from {
					out = append(out, s)
				}
			}
			m.stats.Sources = out
		}
		m.stats.Sources = append(m.stats.Sources, from)
	}
	st := m.ssrcs[ssrc]
	if st == nil {
		st = &ssrcState{base: uint32(seq), highest: uint32(seq)}
		m.ssrcs[ssrc] = st
		m.stats.SSRCs = len(m.ssrcs)
	} else if ahead := int16(seq - uint16(st.highest)); ahead > 0 {
		// The nearer way round: a late packet from before a wrap is behind
		st.highest += uint32(ahead)
	}
	st.received++
	lost := 0
	for _, s := range m.ssrcs {
		if l := int(s.highest-s.base+1) - s.received; l > 0 {
			lost += l
		}
	}
	m.stats.PacketsLost = lost
}

// eventLocked records an RFC 4733 key once per event (one timestamp).
func (m *mediaSession) eventLocked(ssrc, ts uint32, payload []byte) {
	if len(payload) < 4 {
		return
	}
	st := m.ssrcs[ssrc]
	length := time.Duration(binary.BigEndian.Uint16(payload[2:])) * time.Second / 8000
	if st.haveEvent && st.lastEventTS == ts {
		if n := len(m.keyLengths); n > 0 {
			m.keyLengths[n-1] = max(m.keyLengths[n-1], length)
		}
		return
	}
	key := dtmfEventKey(payload[0])
	if key == 0 {
		return
	}
	st.haveEvent, st.lastEventTS = true, ts
	m.digits = append(m.digits, key)
	m.keyLengths = append(m.keyLengths, length)
	m.logf("media: received DTMF %c (RFC 4733)", key)
}

func (m *mediaSession) snapshot() RTPStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.stats
	s.Sources = append([]string(nil), m.stats.Sources...)
	return s
}

func (m *mediaSession) receivedDTMF() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return string(m.digits)
}

// waitDTMF waits until the received keys end with want.
func (m *mediaSession) waitDTMF(ctx context.Context, who, want string) error {
	for {
		m.mu.Lock()
		got := string(m.digits)
		ch := m.changed
		m.mu.Unlock()
		if strings.HasSuffix(got, want) {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return fmt.Errorf("%s did not receive DTMF %q: %w; received %q", who, want, ctx.Err(), got)
		}
	}
}
