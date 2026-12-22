package discord

import (
	"math"

	"github.com/darui3018823/opus"
)

// The audio the bridge hands Asterisk and takes from it: 16 kHz, 16-bit
// mono, 20 ms per packet. A phone line carries at most wideband speech, so
// 16 kHz loses nothing a caller could hear, and Opus encodes and decodes
// at that rate itself, so nothing is resampled in Go.
const (
	SampleRate  = 16000
	FrameMillis = 20
	FrameLen    = SampleRate * FrameMillis / 1000 // samples per frame
	// opusClock is RTP's clock for Opus, always 48 kHz.
	opusClock = 48000
)

// Jitter buffer settings: playout starts with this many frames buffered
// (or once the first frame waited that long), at most maxBuffered frames
// are kept (older ones are dropped to keep the delay low), and after
// concealLimit missing frames in a row the speaker counts as silent.
const (
	startFrames  = 3
	maxBuffered  = 10
	concealLimit = 5
)

// Giving delay back: a late frame makes a speaker's delay grow, and only a
// pause would end it. So the buffer notes the fewest frames it held after a
// playout during shrinkWindow; what it held beyond a fresh start's
// (startFrames less the one played) nobody needed in that time and is
// skipped, one frame per shrinkEvery at most. A lost or a quiet frame goes
// first; after shrinkWait a louder one is faded into the next.
const (
	shrinkWindow = 150 // 3 s
	shrinkEvery  = 10  // 200 ms
	shrinkWait   = 25  // 500 ms
	// quietShare of the speaker's usual loudness counts as quiet.
	quietShare = 0.25
)

// speaker is one person in the channel: a jitter buffer and a decoder.
type speaker struct {
	user     string
	flow     *flowStats
	dec      *opus.Decoder
	frames   map[uint16][]byte
	next     uint16
	playing  bool
	waited   int
	missing  int
	lastSeen int // tick of the last frame that arrived
	pcm      []int16

	newest  uint16 // the newest frame that arrived, while playing or waiting to
	watched int    // playouts since the watch of the backlog began
	lowest  int    // the smallest backlog in them
	excess  int    // frames to skip
	since   int    // playouts since the last skip, or since one became due
	level   float64
}

func newSpeaker(user string, flow *flowStats) (*speaker, error) {
	dec, err := opus.NewDecoder(SampleRate, 1)
	if err != nil {
		return nil, err
	}
	return &speaker{user: user, flow: flow, dec: dec, frames: map[uint16][]byte{}, pcm: make([]int16, FrameLen*6)}, nil
}

func (s *speaker) count(fn func(c *flowCounts)) { s.flow.add(s.user, fn) }

// seqBefore reports whether a comes before b in RTP's wrapping order.
func seqBefore(a, b uint16) bool { return a != b && b-a < 0x8000 }

// push stores a frame that arrived.
func (s *speaker) push(seq uint16, data []byte, tick int) {
	s.lastSeen = tick
	if s.playing && seqBefore(seq, s.next) {
		if s.next-seq > 1000 {
			// The sender started over (a new stream): follow it.
			s.reset()
		} else {
			s.count(func(c *flowCounts) { c.Late++ })
			return // too late
		}
	}
	if len(s.frames) == 0 && !s.playing {
		s.next, s.newest = seq, seq
		s.waited = 0
	} else if !s.playing && seqBefore(seq, s.next) {
		s.next = seq
	}
	if seqBefore(s.newest, seq) {
		s.newest = seq
	}
	s.frames[seq] = append([]byte(nil), data...)
	s.count(func(c *flowCounts) { c.Buffered++ })
	for len(s.frames) > maxBuffered {
		// Too much delay: skip the oldest frame.
		if _, ok := s.frames[s.next]; ok {
			delete(s.frames, s.next)
			s.count(func(c *flowCounts) { c.Overflow++ })
		}
		s.next++
	}
}

func (s *speaker) reset() {
	s.frames = map[uint16][]byte{}
	s.playing, s.waited, s.missing = false, 0, 0
	s.watched, s.excess, s.since = 0, 0, 0
}

// backlog is how many frames, lost ones included, wait to be played.
func (s *speaker) backlog() int {
	if seqBefore(s.newest, s.next) {
		return 0
	}
	return int(s.newest-s.next) + 1
}

// watch notes the backlog after a playout and says after shrinkWindow how
// much of it was never needed.
func (s *speaker) watch() {
	n := s.backlog()
	if s.excess > 0 {
		s.since++
		s.excess = min(s.excess, max(0, n-(startFrames-1)))
		return
	}
	if s.watched == 0 || n < s.lowest {
		s.lowest = n
	}
	if s.watched++; s.watched >= shrinkWindow {
		s.excess, s.since, s.watched = max(0, s.lowest-(startFrames-1)), shrinkEvery, 0
	}
}

// skipped notes that a frame was left out.
func (s *speaker) skipped() {
	s.next++
	s.excess--
	s.since = 0
	s.count(func(c *flowCounts) { c.Skipped++ })
}

// shrink leaves out the frame just decoded, n samples in pcm, when one is
// due: the next frame is decoded too and this one fades into it, so there
// is no step.
func (s *speaker) shrink(n int) int {
	loud := rms(s.pcm[:n])
	quiet := loud < gateLevel || loud < quietShare*s.level
	s.level += (loud - s.level) / 50
	if s.excess <= 0 || s.since < shrinkEvery || (!quiet && s.since < shrinkWait) || n != FrameLen {
		return n
	}
	data, ok := s.frames[s.next+1]
	if !ok {
		return n
	}
	first := append([]int16(nil), s.pcm[:n]...)
	m, err := s.dec.Decode(data, s.pcm)
	delete(s.frames, s.next+1)
	s.skipped()
	if err != nil || m != FrameLen {
		copy(s.pcm, first)
		return n
	}
	for i, v := range first {
		s.pcm[i] = int16((int(v)*(n-i) + int(s.pcm[i])*i) / n)
	}
	return n
}

// pull gives the speaker's next 20 ms, or nil while it says nothing.
func (s *speaker) pull() []int16 {
	if !s.playing {
		if len(s.frames) == 0 {
			return nil
		}
		s.waited++
		if len(s.frames) < startFrames && s.waited < startFrames {
			return nil
		}
		s.playing = true
	}
	data, ok := s.frames[s.next]
	if !ok && len(s.frames) > 0 && s.excess > 0 && s.since >= shrinkEvery {
		// This frame is lost and the delay is to shrink: go on with the
		// next instead of filling the gap.
		s.skipped()
		data, ok = s.frames[s.next]
	}
	var n int
	var err error
	switch {
	case ok:
		delete(s.frames, s.next)
		s.missing = 0
		n, err = s.dec.Decode(data, s.pcm)
		s.count(func(c *flowCounts) { c.Decoded++ })
		if err == nil && n > 0 {
			n = s.shrink(n)
		}
	case len(s.frames) == 0 && s.missing+1 >= concealLimit:
		// Nothing more came: the person stopped talking.
		s.reset()
		s.count(func(c *flowCounts) { c.Restarts++ })
		return nil
	case len(s.frames) == 0:
		// Nothing newer came either: the frame is late, not lost. Fill the
		// gap and keep waiting for it, so it plays when it comes and the
		// speaker's delay grows by one frame (maxBuffered bounds it).
		// Skipping it would drop every following frame as too late for a
		// speaker whose packets come a little behind.
		s.missing++
		s.count(func(c *flowCounts) { c.Concealed++ })
		s.watch()
		n, err = s.dec.DecodePLC(s.pcm[:FrameLen], FrameLen)
		return s.out(n, err)
	default:
		// Later frames came and this one did not: it is lost.
		s.missing++
		s.count(func(c *flowCounts) { c.Concealed++ })
		if fec, okNext := s.frames[s.next+1]; okNext {
			n, err = s.dec.DecodeFECWithDuration(fec, s.pcm, FrameLen)
		} else {
			n, err = s.dec.DecodePLC(s.pcm[:FrameLen], FrameLen)
		}
	}
	s.next++
	s.watch()
	return s.out(n, err)
}

// out is the 20 ms the decoder gave.
func (s *speaker) out(n int, err error) []int16 {
	if err != nil || n <= 0 {
		return make([]int16, FrameLen)
	}
	if n != FrameLen {
		// A frame of another length than 20 ms: take the first 20 ms, or
		// pad with silence.
		out := make([]int16, FrameLen)
		copy(out, s.pcm[:min(n, FrameLen)])
		return out
	}
	return s.pcm[:FrameLen]
}

// mixer sums the speakers of a channel into one signal for the phone.
type mixer struct {
	speakers map[uint32]*speaker
	tick     int
	out      []int32
	flow     *flowStats
}

func newMixer(flow *flowStats) *mixer {
	return &mixer{speakers: map[uint32]*speaker{}, out: make([]int32, FrameLen), flow: flow}
}

// push hands the mixer a frame of one speaker.
func (m *mixer) push(user string, ssrc uint32, seq uint16, data []byte) {
	s := m.speakers[ssrc]
	if s == nil {
		var err error
		if s, err = newSpeaker(user, m.flow); err != nil {
			return
		}
		m.speakers[ssrc] = s
	}
	s.push(seq, data, m.tick)
}

// drop forgets a speaker that left.
func (m *mixer) drop(ssrc uint32) { delete(m.speakers, ssrc) }

// next mixes the next 20 ms; it returns nil when nobody speaks.
func (m *mixer) next() []int16 {
	m.tick++
	clear(m.out)
	any := false
	for ssrc, s := range m.speakers {
		pcm := s.pull()
		if pcm == nil {
			if m.tick-s.lastSeen > 50*60 {
				// Silent for a minute: free its decoder.
				delete(m.speakers, ssrc)
			}
			continue
		}
		any = true
		s.count(func(c *flowCounts) { c.Mixed++ })
		for i, v := range pcm {
			m.out[i] += int32(v)
		}
	}
	if !any {
		return nil
	}
	pcm := make([]int16, FrameLen)
	for i, v := range m.out {
		pcm[i] = int16(max(-32768, min(32767, v)))
	}
	return pcm
}

// The speech gate decides when the bot speaks in the channel: a frame
// louder than gateLevel (RMS of 16-bit samples, about -46 dBFS) opens it,
// it stays open gateHold frames after the last loud one, and when it
// opens the last gatePreroll frames go out first so the first syllable
// is not cut. While it is closed the bot sends nothing and Discord shows
// it as silent.
const (
	gateLevel   = 160
	gateHold    = 25 // 500 ms
	gatePreroll = 5  // 100 ms
)

type gate struct {
	open    bool
	hold    int
	preroll [][]byte
}

// feed takes one encoded frame with its loudness and returns the frames
// to send now (none while closed).
func (g *gate) feed(frame []byte, rms float64) [][]byte {
	loud := rms >= gateLevel
	if loud {
		g.hold = gateHold
	}
	if !g.open {
		g.preroll = append(g.preroll, frame)
		if len(g.preroll) > gatePreroll {
			g.preroll = g.preroll[1:]
		}
		if !loud {
			return nil
		}
		g.open = true
		out := g.preroll
		g.preroll = nil
		return out
	}
	if !loud {
		g.hold--
		if g.hold <= 0 {
			g.open = false
			return nil
		}
	}
	return [][]byte{frame}
}

// rms is the loudness of a frame.
func rms(pcm []int16) float64 {
	if len(pcm) == 0 {
		return 0
	}
	var sum float64
	for _, v := range pcm {
		f := float64(v)
		sum += f * f
	}
	return math.Sqrt(sum / float64(len(pcm)))
}

// newEncoder makes the Opus encoder for the phone's side: 16 kHz input,
// two channels as Discord asks (the same signal on both), speech mode,
// 32 kbit/s, in-band error correction for lost packets.
func newEncoder() (*opus.Encoder, error) {
	enc, err := opus.NewEncoder(SampleRate, 2, opus.ApplicationVOIP)
	if err != nil {
		return nil, err
	}
	if err := enc.SetBitrate(32000); err != nil {
		return nil, err
	}
	enc.SetInbandFEC(true)
	enc.SetPacketLossPerc(10)
	return enc, nil
}
