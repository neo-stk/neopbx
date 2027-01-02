package speech

import (
	"encoding/binary"
	"errors"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/audio"
)

// SampleRate is the rate every engine gets: Whisper works on 16 kHz.
const SampleRate = 16000

// Channel is one channel of a recording, ready for an engine.
type Channel struct {
	// Number is 1 for the first channel, 2 for the second; 0 for audio
	// that was mono or mixed.
	Number     int
	WAV        []byte
	DurationMS int64
	// Silent is set when the channel holds no speech at all (a party
	// that never spoke, a paused span): engines tend to invent words for
	// silence, so it is skipped.
	Silent bool
}

// ErrAudio says the audio is not a WAV file this package reads.
var ErrAudio = errors.New("speech: the audio is not a WAV file this server reads")

// PrepareMono reads a WAV file of any form audio.ReadWAV reads, mixes it
// to mono and writes it as 16 kHz 16-bit PCM. max limits how long it may
// play; zero means no limit.
func PrepareMono(wav []byte, max time.Duration) (Channel, error) {
	s, err := audio.ReadWAV(wav, max)
	if errors.Is(err, audio.ErrTooLong) {
		return Channel{}, ErrTooLong
	}
	if err != nil {
		return Channel{}, ErrAudio
	}
	return channelOf(0, s), nil
}

// SplitChannels reads a WAV file and gives each channel by itself as 16
// kHz mono, so the speech of each party of a stereo recording becomes its
// own transcript. A file with one channel gives one Channel numbered 0; a
// form other than 16-bit PCM is mixed to mono.
func SplitChannels(wav []byte, max time.Duration) ([]Channel, error) {
	rate, channels, pcm, ok := pcm16(wav)
	if !ok || channels < 2 {
		c, err := PrepareMono(wav, max)
		if err != nil {
			return nil, err
		}
		return []Channel{c}, nil
	}
	frames := len(pcm) / channels
	if rate <= 0 || frames == 0 {
		return nil, ErrAudio
	}
	if max > 0 && time.Duration(int64(frames)*int64(time.Second)/int64(rate)) > max {
		return nil, ErrTooLong
	}
	out := make([]Channel, 0, channels)
	for ch := range channels {
		samples := make([]float64, frames)
		for i := range frames {
			samples[i] = float64(pcm[i*channels+ch]) / 32768
		}
		out = append(out, channelOf(ch+1, audio.Signal{Rate: rate, Samples: samples}))
	}
	return out, nil
}

func channelOf(n int, s audio.Signal) Channel {
	if s.Rate != SampleRate {
		s = audio.Resample(s, SampleRate)
	}
	return Channel{Number: n, WAV: audio.WAV(s), DurationMS: s.DurationMS(), Silent: silent(s)}
}

// silent reports whether a signal never rises above -50 dBFS in any
// 20 ms block: no speech to transcribe.
func silent(s audio.Signal) bool {
	block := s.Rate / 50
	if block <= 0 {
		return true
	}
	limit := 0.00316 // -50 dBFS
	for i := 0; i+block <= len(s.Samples); i += block {
		var sum float64
		for _, v := range s.Samples[i : i+block] {
			sum += v * v
		}
		if sum/float64(block) > limit*limit {
			return false
		}
	}
	return true
}

// pcm16 reads a 16-bit PCM WAV file with its channels interleaved.
func pcm16(data []byte) (rate, channels int, pcm []int16, ok bool) {
	if !audio.IsWAV(data) {
		return 0, 0, nil, false
	}
	var format, bits int
	var body []byte
	for p := 12; p+8 <= len(data); {
		id := string(data[p : p+4])
		size := int(binary.LittleEndian.Uint32(data[p+4 : p+8]))
		start := p + 8
		end := start + size
		if end > len(data) {
			if id != "data" {
				return 0, 0, nil, false
			}
			end = len(data)
		}
		switch id {
		case "fmt ":
			if size < 16 {
				return 0, 0, nil, false
			}
			format = int(binary.LittleEndian.Uint16(data[start : start+2]))
			channels = int(binary.LittleEndian.Uint16(data[start+2 : start+4]))
			rate = int(binary.LittleEndian.Uint32(data[start+4 : start+8]))
			bits = int(binary.LittleEndian.Uint16(data[start+14 : start+16]))
		case "data":
			body = data[start:end]
		}
		p = start + size + size%2
	}
	if format != 1 || bits != 16 || channels < 1 || channels > 8 || body == nil {
		return 0, 0, nil, false
	}
	pcm = make([]int16, len(body)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(body[2*i:]))
	}
	return rate, channels, pcm, true
}

// StereoWAV writes 16-bit PCM channels of the same rate as one WAV file
// with a channel each, the longest one deciding the length. Tests and the
// sample tools use it.
func StereoWAV(rate int, channels ...[]int16) []byte {
	n := 0
	for _, c := range channels {
		n = max(n, len(c))
	}
	k := len(channels)
	body := make([]byte, n*k*2)
	for i := range n {
		for c, ch := range channels {
			var v int16
			if i < len(ch) {
				v = ch[i]
			}
			binary.LittleEndian.PutUint16(body[(i*k+c)*2:], uint16(v))
		}
	}
	head := make([]byte, 44)
	copy(head[0:], "RIFF")
	binary.LittleEndian.PutUint32(head[4:], uint32(36+len(body)))
	copy(head[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(head[16:], 16)
	binary.LittleEndian.PutUint16(head[20:], 1)
	binary.LittleEndian.PutUint16(head[22:], uint16(k))
	binary.LittleEndian.PutUint32(head[24:], uint32(rate))
	binary.LittleEndian.PutUint32(head[28:], uint32(rate*k*2))
	binary.LittleEndian.PutUint16(head[32:], uint16(k*2))
	binary.LittleEndian.PutUint16(head[34:], 16)
	copy(head[36:], "data")
	binary.LittleEndian.PutUint32(head[40:], uint32(len(body)))
	return append(head, body...)
}
