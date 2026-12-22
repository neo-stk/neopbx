package phonefarm

import (
	"fmt"
	"strings"
)

// Codec names an audio codec as it appears in SDP (the encoding name of an
// rtpmap line).
type Codec string

// Codecs the farm knows.
const (
	PCMU Codec = "PCMU"
	PCMA Codec = "PCMA"
	G722 Codec = "G722"
	Opus Codec = "opus"
)

// audioCodec turns PCM samples into RTP payloads and back.
type audioCodec interface {
	codec() Codec
	// payloadType is the static RTP payload type, or the default dynamic
	// one the farm offers.
	payloadType() uint8
	// clockRate is the RTP clock rate in SDP.
	clockRate() int
	// sampleRate is the PCM sample rate the codec encodes. It differs from
	// the clock rate for G.722 (16000 against 8000).
	sampleRate() int
	encode(dst []byte, pcm []int16) []byte
	decode(dst []int16, payload []byte) []int16
}

func newAudioCodec(c Codec) (audioCodec, error) {
	// SDP names codecs without regard to case.
	switch Codec(strings.ToUpper(string(c))) {
	case PCMU:
		return g711{name: PCMU, pt: 0, enc: linearToULaw, dec: &ulawTable}, nil
	case PCMA:
		return g711{name: PCMA, pt: 8, enc: linearToALaw, dec: &alawTable}, nil
	case G722:
		return newG722(), nil
	case "OPUS":
		return newOpus()
	}
	return nil, fmt.Errorf("phonefarm: unknown codec %q", c)
}

type g711 struct {
	name Codec
	pt   uint8
	enc  func(int16) byte
	dec  *[256]int16
}

func (g g711) codec() Codec       { return g.name }
func (g g711) payloadType() uint8 { return g.pt }
func (g g711) clockRate() int     { return 8000 }
func (g g711) sampleRate() int    { return 8000 }

func (g g711) encode(dst []byte, pcm []int16) []byte {
	for _, s := range pcm {
		dst = append(dst, g.enc(s))
	}
	return dst
}

func (g g711) decode(dst []int16, payload []byte) []int16 {
	for _, b := range payload {
		dst = append(dst, g.dec[b])
	}
	return dst
}

var ulawTable, alawTable [256]int16

func init() {
	for i := range 256 {
		ulawTable[i] = ulawToLinear(byte(i))
		alawTable[i] = alawToLinear(byte(i))
	}
}

// linearToULaw is the ITU-T G.711 mu-law encoder (the classic Sun
// reference implementation).
func linearToULaw(s int16) byte {
	const bias = 0x84
	const clip = 32635
	x := int(s)
	sign := 0
	if x < 0 {
		x = -x
		sign = 0x80
	}
	if x > clip {
		x = clip
	}
	x += bias
	exp := 7
	for mask := 0x4000; x&mask == 0 && exp > 0; mask >>= 1 {
		exp--
	}
	mant := (x >> (exp + 3)) & 0x0F
	return ^byte(sign | exp<<4 | mant)
}

func ulawToLinear(u byte) int16 {
	u = ^u
	sign := u & 0x80
	exp := (u >> 4) & 0x07
	mant := int(u & 0x0F)
	x := ((mant << 3) + 0x84) << exp
	x -= 0x84
	if sign != 0 {
		return int16(-x)
	}
	return int16(x)
}

var alawSegEnd = [8]int{0x1F, 0x3F, 0x7F, 0xFF, 0x1FF, 0x3FF, 0x7FF, 0xFFF}

// linearToALaw is the ITU-T G.711 A-law encoder (the classic Sun reference
// implementation).
func linearToALaw(s int16) byte {
	v := int(s) >> 3
	mask := 0xD5
	if v < 0 {
		mask = 0x55
		v = -v - 1
	}
	seg := 8
	for i, end := range alawSegEnd {
		if v <= end {
			seg = i
			break
		}
	}
	if seg >= 8 {
		return byte(0x7F ^ mask)
	}
	a := seg << 4
	if seg < 2 {
		a |= (v >> 1) & 0x0F
	} else {
		a |= (v >> seg) & 0x0F
	}
	return byte(a ^ mask)
}

func alawToLinear(a byte) int16 {
	a ^= 0x55
	t := int(a&0x0F) << 4
	seg := int(a&0x70) >> 4
	switch seg {
	case 0:
		t += 8
	case 1:
		t += 0x108
	default:
		t += 0x108
		t <<= seg - 1
	}
	if a&0x80 != 0 {
		return int16(t)
	}
	return int16(-t)
}
