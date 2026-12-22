package phonefarm

import "github.com/darui3018823/opus"

// opusCodec is Opus as the farm speaks it: mono, 20 ms packets, the RTP
// clock at 48 kHz as RFC 7587 asks. Opus codes audio of any of its sample
// rates into the same bitstream, so the phones keep their 8 kHz audio
// path: the encoder takes 8 kHz samples, and the decoder gives the part
// below 4 kHz, where every tone of the farm lies, of whatever the far side
// sends. Both ends keep state from packet to packet.
type opusCodec struct {
	enc *opus.Encoder
	dec *opus.Decoder
	pcm []int16
}

func newOpus() (*opusCodec, error) {
	enc, err := opus.NewEncoder(opus.SampleRate8kHz, 1, opus.ApplicationVOIP)
	if err != nil {
		return nil, err
	}
	dec, err := opus.NewDecoder(opus.SampleRate8kHz, 1)
	if err != nil {
		return nil, err
	}
	// The longest Opus packet holds 120 ms.
	return &opusCodec{enc: enc, dec: dec, pcm: make([]int16, 8*120)}, nil
}

func (*opusCodec) codec() Codec       { return Opus }
func (*opusCodec) payloadType() uint8 { return 111 }
func (*opusCodec) clockRate() int     { return 48000 }
func (*opusCodec) sampleRate() int    { return 8000 }

// encode and decode add nothing for audio the codec refuses: the far side
// or the phone then hears nothing, and the audio check fails.
func (o *opusCodec) encode(dst []byte, pcm []int16) []byte {
	pkt, err := o.enc.Encode(pcm, len(pcm))
	if err != nil {
		return dst
	}
	return append(dst, pkt...)
}

func (o *opusCodec) decode(dst []int16, payload []byte) []int16 {
	n, err := o.dec.Decode(payload, o.pcm)
	if err != nil {
		return dst
	}
	return append(dst, o.pcm[:n]...)
}
