package gateway

import (
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// bridge passes the audio of a call over the site's own line between the phone
// and the device, whose networks may not reach each other.
type bridge struct {
	phone, device side
	// index is the m= line that has the audio; the others are off.
	index int
}

// side is the pair of sockets toward one of the two.
type side struct {
	addr      netip.Addr // the address its SDP names
	rtp, rtcp *net.UDPConn

	mu sync.Mutex
	// to and toRTCP are where it wants its packets, and host where they come
	// from as well: a phone behind a NAT of its own sends from there.
	to, toRTCP netip.AddrPort
	host       netip.Addr
	heard      time.Time // its last packet, of sound or RTCP
}

// lastHeard is when the last packet came from the side, zero for never.
func (s *side) lastHeard() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.heard
}

func (s *side) port() int { return s.rtp.LocalAddr().(*net.UDPAddr).Port }

func (s *side) local(int) sbc.Local {
	return sbc.Local{Addr: s.addr, Port: s.port(), RTCPPort: s.port() + 1}
}

// wants takes where its SDP wants the audio.
func (s *side) wants(ml sbc.MediaLine) {
	if ml.Port == 0 || !ml.Addr.IsValid() || ml.Addr.IsUnspecified() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.to, s.toRTCP = netip.AddrPortFrom(ml.Addr.Unmap(), uint16(ml.Port)), netip.AddrPortFrom(ml.Addr.Unmap(), uint16(ml.RTCPPort))
}

// newBridge opens the sockets, from the media ports of the settings where some
// are free. phone and device are the gateway's addresses toward the two, host and
// from are where the messages of the two come from.
func newBridge(ports string, phone, device, host, from netip.Addr) (*bridge, error) {
	b := &bridge{phone: side{addr: phone, host: host}, device: side{addr: device, host: from}}
	for _, s := range []*side{&b.phone, &b.device} {
		if err := s.open(ports); err != nil {
			b.close()
			return nil, err
		}
	}
	return b, nil
}

func (s *side) open(ports string) error {
	lo, hi, err := sbc.ParsePortRange(ports)
	if err != nil {
		return err
	}
	lo += lo % 2
	pairs := (hi - lo + 1) / 2
	start := rand.IntN(pairs)
	for i := range pairs + 50 {
		port := lo + 2*((start+i)%pairs)
		if i >= pairs {
			port = 0 // any: a call without sound helps nobody
		}
		if s.pair(port) {
			return nil
		}
	}
	return sbc.ErrNoPorts
}

func (s *side) pair(port int) bool {
	rtp, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(s.addr, uint16(port))))
	if err != nil {
		return false
	}
	rtcp, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.AddrPortFrom(s.addr, uint16(rtp.LocalAddr().(*net.UDPAddr).Port+1))))
	if err != nil {
		rtp.Close()
		return false
	}
	s.rtp, s.rtcp = rtp, rtcp
	return true
}

func (b *bridge) close() {
	for _, c := range []*net.UDPConn{b.phone.rtp, b.phone.rtcp, b.device.rtp, b.device.rtcp} {
		if c != nil {
			c.Close()
		}
	}
}

func (b *bridge) start() {
	go pass(&b.phone, &b.device, false)
	go pass(&b.phone, &b.device, true)
	go pass(&b.device, &b.phone, false)
	go pass(&b.device, &b.phone, true)
}

// pass sends what comes from one side to the other. The side's packets may come
// from another port than its SDP names, which is then where it wants them too.
func pass(from, to *side, rtcp bool) {
	in, out := from.rtp, to.rtp
	if rtcp {
		in, out = from.rtcp, to.rtcp
	}
	buf := make([]byte, 2048)
	for {
		n, at, err := in.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		at = netip.AddrPortFrom(at.Addr().Unmap(), at.Port())
		from.mu.Lock()
		want := &from.to
		if rtcp {
			want = &from.toRTCP
		}
		ours := at.Addr() == want.Addr() || at.Addr() == from.host
		if ours {
			*want = at
			from.heard = time.Now()
		}
		from.mu.Unlock()
		if !ours {
			continue
		}
		to.mu.Lock()
		dst := to.to
		if rtcp {
			dst = to.toRTCP
		}
		to.mu.Unlock()
		if dst.IsValid() {
			_, _ = out.WriteToUDPAddrPort(buf[:n], dst)
		}
	}
}

// offer is the phone's SDP as the device gets it: one line of audio, at the
// gateway. false when the phone offers none.
func (b *bridge) offer(sdp []byte) ([]byte, bool) {
	lines := sbc.MediaLines(sdp)
	i := slices.IndexFunc(lines, func(l sbc.MediaLine) bool { return l.Kind == "audio" && l.Port != 0 })
	if i < 0 {
		return nil, false
	}
	b.index = lines[i].Index
	b.phone.wants(lines[i])
	return b.point(sdp, &b.device), true
}

// answer is the device's SDP as the phone gets it, and the other way round.
func (b *bridge) answer(sdp []byte, from, to *side) []byte {
	for _, l := range sbc.MediaLines(sdp) {
		if l.Index == b.index {
			from.wants(l)
		}
	}
	return b.point(sdp, to)
}

func (b *bridge) point(sdp []byte, at *side) []byte {
	return sbc.RewriteSDP(sdp, func(index int) (sbc.Local, bool) { return at.local(index), index == b.index })
}

// agreed answers a new offer inside a call with what was agreed before: hold and
// its end, or the audio at another port.
func (b *bridge) agreed(offer, before []byte, from *side) []byte {
	for _, l := range sbc.MediaLines(offer) {
		if l.Index == b.index {
			from.wants(l)
		}
	}
	if len(before) == 0 {
		return nil
	}
	way := "a=sendrecv"
	sec := -1
	for _, l := range strings.Split(strings.ReplaceAll(string(offer), "\r\n", "\n"), "\n") {
		if strings.HasPrefix(l, "m=") {
			sec++
			continue
		}
		if sec != -1 && sec != b.index {
			continue
		}
		switch l {
		case "a=sendrecv":
			way = l
		case "a=sendonly":
			way = "a=recvonly"
		case "a=recvonly":
			way = "a=sendonly"
		case "a=inactive":
			way = l
		}
	}
	var out []string
	index := -1
	for _, l := range strings.Split(strings.TrimRight(strings.ReplaceAll(string(before), "\r\n", "\n"), "\n"), "\n") {
		switch {
		case (index == -1 || index == b.index) && (l == "a=sendrecv" || l == "a=sendonly" || l == "a=recvonly" || l == "a=inactive"):
			continue
		case strings.HasPrefix(l, "m="):
			if index == b.index {
				out = append(out, way)
			}
			index++
		}
		out = append(out, l)
	}
	if index == b.index {
		out = append(out, way)
	}
	return []byte(strings.Join(out, "\r\n") + "\r\n")
}

// tone plays a tone to the device until stop closes: a test call that somebody
// takes is to hear that the line works.
func (b *bridge) tone(payload byte, stop <-chan struct{}) {
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	packet := make([]byte, 172)
	packet[0], packet[1] = 0x80, payload
	seq, stamp := uint16(rand.Uint32()), rand.Uint32()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		seq++
		packet[2], packet[3] = byte(seq>>8), byte(seq)
		packet[4], packet[5], packet[6], packet[7] = byte(stamp>>24), byte(stamp>>16), byte(stamp>>8), byte(stamp)
		stamp += 160
		wave := toneWave[payload]
		for i := range 160 {
			packet[12+i] = wave[i%len(wave)]
		}
		b.device.mu.Lock()
		to := b.device.to
		b.device.mu.Unlock()
		if to.IsValid() {
			_, _ = b.device.rtp.WriteToUDPAddrPort(packet, to)
		}
	}
}

// toneWave is a period of 1000 Hz in the two codecs every line knows, as ITU-T
// G.711 gives it (table 5 for A-law, table 6 for µ-law).
var toneWave = map[byte][]byte{
	0: {0x1e, 0x0b, 0x0b, 0x1e, 0x9e, 0x8b, 0x8b, 0x9e},
	8: {0x34, 0x21, 0x21, 0x34, 0xb4, 0xa1, 0xa1, 0xb4},
}
