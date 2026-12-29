package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"testing"
	"time"
)

func sine(rate int, hz, peakDB float64, d time.Duration) Signal {
	n := int(int64(rate) * int64(d) / int64(time.Second))
	a := math.Pow(10, peakDB/20)
	out := make([]float64, n)
	for i := range out {
		out[i] = a * math.Sin(2*math.Pi*hz*float64(i)/float64(rate))
	}
	return Signal{Rate: rate, Samples: out}
}

// level is the RMS level in dBFS of a frequency in the signal (Goertzel),
// measured as the level of a sine of that peak.
func level(s Signal, hz float64) float64 {
	w := 2 * math.Pi * hz / float64(s.Rate)
	var re, im float64
	for i, v := range s.Samples {
		re += v * math.Cos(w*float64(i))
		im += v * math.Sin(w*float64(i))
	}
	amp := 2 * math.Hypot(re, im) / float64(len(s.Samples))
	return DB(amp)
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestG722EncoderMatchesSpandsp(t *testing.T) {
	in := ReadSLN(read(t, "g722-input.sln16"))
	want := read(t, "g722-reference.g722")
	got := NewG722Encoder().Encode(nil, in)
	if !bytes.Equal(got, want) {
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("byte %d of %d differs: %#02x, spandsp %#02x", i, len(want), got[i], want[i])
			}
		}
		t.Fatalf("%d bytes, spandsp %d", len(got), len(want))
	}
	// Fed in pieces, the encoder keeps its state
	e := NewG722Encoder()
	var pieces []byte
	for i := 0; i < len(in); i += 320 {
		pieces = e.Encode(pieces, in[i:min(len(in), i+320)])
	}
	if !bytes.Equal(pieces, want) {
		t.Error("encoding in pieces differs from one go")
	}
}

func TestG722DecoderMatchesSpandsp(t *testing.T) {
	want := ReadSLN(read(t, "g722-reference-decoded.sln16"))
	got := NewG722Decoder().Decode(nil, read(t, "g722-reference.g722"))
	if len(got) != len(want) {
		t.Fatalf("%d samples, spandsp %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("sample %d differs: %d, spandsp %d", i, got[i], want[i])
		}
	}
}

func TestG711KnownValues(t *testing.T) {
	for _, tc := range []struct {
		in         int16
		ulaw, alaw byte
	}{
		{0, 0xFF, 0xD5},
		{-1, 0x7F, 0x55},
		{1000, 0xCE, 0xFA},
		{-1000, 0x4E, 0x7A},
		{32767, 0x80, 0xAA},
		{-32768, 0x00, 0x2A},
	} {
		if got := ULaw(tc.in); got != tc.ulaw {
			t.Errorf("ULaw(%d) = %#02x, want %#02x", tc.in, got, tc.ulaw)
		}
		if got := ALaw(tc.in); got != tc.alaw {
			t.Errorf("ALaw(%d) = %#02x, want %#02x", tc.in, got, tc.alaw)
		}
	}
	// Every code decodes to a value that encodes to the same code
	for b := range 256 {
		if got := ULaw(ULawLinear(byte(b))); got != byte(b) && !(b == 0x7F && got == 0xFF) {
			t.Errorf("mu-law %#02x decodes to %d and encodes to %#02x", b, ULawLinear(byte(b)), got)
		}
		if got := ALaw(ALawLinear(byte(b))); got != byte(b) {
			t.Errorf("A-law %#02x decodes to %d and encodes to %#02x", b, ALawLinear(byte(b)), got)
		}
	}
}

func TestResampleKeepsThePassbandAndRemovesWhatWouldFoldBack(t *testing.T) {
	for _, tc := range []struct{ from, to int }{{22050, 8000}, {22050, 16000}, {44100, 8000}, {48000, 16000}, {8000, 16000}, {16000, 48000}} {
		in := sine(tc.from, 1000, -6, time.Second)
		out := Resample(in, tc.to)
		if want := len(in.Samples) * tc.to / tc.from; abs(len(out.Samples)-want) > 1 {
			t.Errorf("%d to %d: %d samples, want %d", tc.from, tc.to, len(out.Samples), want)
		}
		// Leave the edges out, where the filter sees zeros
		mid := Signal{Rate: tc.to, Samples: out.Samples[tc.to/10 : len(out.Samples)-tc.to/10]}
		if got := level(mid, 1000); math.Abs(got+6) > 0.1 {
			t.Errorf("%d to %d: 1 kHz at %.2f dB, want -6", tc.from, tc.to, got)
		}
	}
	// 6 kHz is above 4 kHz: down to 8 kHz it would fold back to 2 kHz
	out := Resample(sine(22050, 6000, -6, time.Second), 8000)
	mid := Signal{Rate: 8000, Samples: out.Samples[800:7200]}
	if got := level(mid, 2000); got > -66 {
		t.Errorf("6 kHz folded back to 2 kHz at %.1f dB", got)
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func TestLoudnessOfASine(t *testing.T) {
	// A 1 kHz sine with its peak at -20 dBFS in one channel: its mean
	// square is -23.01 dB, K-weighting adds 0.69 dB at 1 kHz and the
	// formula takes 0.691 off again.
	for _, rate := range []int{48000, 22050, 16000, 8000} {
		got := Loudness(sine(rate, 1000, -20, 5*time.Second))
		if math.Abs(got-(-23.01)) > 0.05 {
			t.Errorf("%d Hz: %.3f LUFS, want -23.01", rate, got)
		}
	}
	// Ten seconds of silence after the tone fall under the absolute gate.
	// The blocks across the edge stay in and cost about 0.15 dB; without
	// the gate the silence would cost 4.8 dB.
	tone := sine(48000, 1000, -20, 5*time.Second)
	withSilence := Signal{Rate: 48000, Samples: append(append([]float64(nil), tone.Samples...), make([]float64, 480000)...)}
	if a, b := Loudness(tone), Loudness(withSilence); math.Abs(a-b) > 0.2 {
		t.Errorf("silence changed the loudness from %.2f to %.2f", a, b)
	}
	// A quiet part 20 dB down falls under the relative gate (without it,
	// 2.6 dB less)
	quiet := sine(48000, 1000, -40, 5*time.Second)
	mixed := Signal{Rate: 48000, Samples: append(append([]float64(nil), tone.Samples...), quiet.Samples...)}
	if a, b := Loudness(tone), Loudness(mixed); math.Abs(a-b) > 0.2 {
		t.Errorf("a part 20 dB down changed the loudness from %.2f to %.2f", a, b)
	}
	// Below -60 LUFS the absolute gate is the higher one: a part under -70
	// stays out
	faint, fainter := sine(48000, 1000, -62, 5*time.Second), sine(48000, 1000, -69, 5*time.Second)
	mixed = Signal{Rate: 48000, Samples: append(append([]float64(nil), faint.Samples...), fainter.Samples...)}
	if a, b := Loudness(faint), Loudness(mixed); math.Abs(a-b) > 0.3 {
		t.Errorf("a part under the absolute gate changed the loudness from %.2f to %.2f", a, b)
	}
	// K-weighting: 100 Hz counts less than 1 kHz, 4 kHz more
	if l100, l4k := Loudness(sine(48000, 100, -20, 5*time.Second)), Loudness(sine(48000, 4000, -20, 5*time.Second)); !(l100 < -23.2 && l4k > -21) {
		t.Errorf("100 Hz %.2f, 4 kHz %.2f LUFS: the K-weighting is off", l100, l4k)
	}
	if !math.IsInf(Loudness(Silence(8000, 1000)), -1) {
		t.Error("silence has a loudness")
	}
}

func TestNormalizeReachesTheTargetUnderTheCeiling(t *testing.T) {
	// Speech-like: a quiet tone with short loud bursts that the limiter
	// has to catch at the target
	s := sine(22050, 300, -30, 3*time.Second)
	for i := range s.Samples {
		if (i/2205)%5 == 0 {
			s.Samples[i] *= 12
		}
	}
	out := Normalize(s, -20, -3)
	if got := Loudness(out); math.Abs(got+20) > 0.6 {
		t.Errorf("loudness %.2f LUFS, want -20", got)
	}
	if p := DB(out.Peak()); p > -3+1e-9 {
		t.Errorf("peak %.2f dBFS above the ceiling", p)
	}
	// Without peaks over the ceiling the limiter leaves the gain alone
	clean := Normalize(sine(22050, 1000, -30, 3*time.Second), -23, -1)
	if got := level(clean, 1000); math.Abs(got-(-20)) > 0.05 {
		t.Errorf("clean sine at %.2f dB, want -20", got)
	}
}

func TestTrimKeepsTheSoundWithItsMargins(t *testing.T) {
	rate := 16000
	samples := make([]float64, 0, 2*rate)
	samples = append(samples, Silence(rate, 500).Samples...)
	samples = append(samples, sine(rate, 440, -12, time.Second).Samples...)
	samples = append(samples, Silence(rate, 500).Samples...)
	out := Trim(Signal{Rate: rate, Samples: samples}, -50, 20, 50)
	if got := out.DurationMS(); got < 1060 || got > 1090 {
		t.Errorf("%d ms after trimming, want about 1070", got)
	}
	if out.Samples[0] != 0 || out.Samples[len(out.Samples)-1] != 0 {
		t.Error("the ends do not fade to zero")
	}
	if got := Trim(Silence(rate, 300), -50, 20, 50); len(got.Samples) != 0 {
		t.Errorf("silence kept %d samples", len(got.Samples))
	}
}

func TestWAVReadsWhatPeopleUpload(t *testing.T) {
	// 24-bit stereo at 44.1 kHz with the right channel inverted: mixed to
	// mono it cancels, so the left channel must be read as itself
	frames := 441
	var data bytes.Buffer
	for i := range frames {
		v := int32(float64(i%100-50) / 50 * 4000000)
		for _, c := range []int32{v, v / 2} {
			data.Write([]byte{byte(c), byte(c >> 8), byte(c >> 16)})
		}
	}
	file := wavFile(1, 2, 44100, 24, data.Bytes(), true)
	s, err := ReadWAV(file, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if s.Rate != 44100 || len(s.Samples) != frames {
		t.Fatalf("%d samples at %d Hz", len(s.Samples), s.Rate)
	}
	want := float64(int32(float64(10-50)/50*4000000)+int32(float64(10-50)/50*4000000)/2) / 2 / 8388608
	if math.Abs(s.Samples[10]-want) > 1e-6 {
		t.Errorf("sample 10 is %f, want %f", s.Samples[10], want)
	}
	if _, err := ReadWAV(file, 5*time.Millisecond); !errors.Is(err, ErrTooLong) {
		t.Errorf("a 10 ms file under a 5 ms limit: %v", err)
	}

	// Round trip of the 16-bit writer
	in := sine(8000, 440, -6, 100*time.Millisecond)
	back, err := ReadWAV(WAV(in), 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := range in.Samples {
		if math.Abs(back.Samples[i]-in.Samples[i]) > 1.0/16384 {
			t.Fatalf("sample %d: %f, wrote %f", i, back.Samples[i], in.Samples[i])
		}
	}

	// mu-law WAV and 32-bit float WAV
	ulaw := wavFile(wavULaw, 1, 8000, 8, []byte{0xFF, 0x80, 0x00}, false)
	if s, err := ReadWAV(ulaw, 0); err != nil || s.Samples[1] < 0.98 || s.Samples[2] > -0.98 {
		t.Errorf("mu-law: %v %v", s.Samples, err)
	}
	var f32 bytes.Buffer
	_ = binary.Write(&f32, binary.LittleEndian, []float32{0.25, -0.5})
	if s, err := ReadWAV(wavFile(wavFloat, 1, 16000, 32, f32.Bytes(), false), 0); err != nil || s.Samples[0] != 0.25 || s.Samples[1] != -0.5 {
		t.Errorf("float: %v %v", s.Samples, err)
	}

	for name, bad := range map[string][]byte{
		"not a WAV":    []byte("hello, this is not audio at all"),
		"no data":      wavFile(1, 1, 8000, 16, nil, false)[:36],
		"12 bits":      wavFile(1, 1, 8000, 12, []byte{1, 2}, false),
		"4 kHz":        wavFile(1, 1, 4000, 16, []byte{1, 2}, false),
		"empty":        wavFile(1, 1, 8000, 16, nil, false),
		"9 channels":   wavFile(1, 9, 8000, 16, make([]byte, 18), false),
		"cut fmt":      []byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00"),
		"wrong align":  wavFileAlign(1, 1, 8000, 16, 4, []byte{1, 2, 3, 4}),
		"unknown kind": wavFile(2, 1, 8000, 4, []byte{1, 2}, false),
	} {
		if _, err := ReadWAV(bad, 0); err == nil {
			t.Errorf("%s: read without an error", name)
		}
	}
}

func wavFile(format, channels, rate, bits int, data []byte, extensible bool) []byte {
	return wavFileExt(format, channels, rate, bits, channels*bits/8, data, extensible)
}

func wavFileAlign(format, channels, rate, bits, align int, data []byte) []byte {
	return wavFileExt(format, channels, rate, bits, align, data, false)
}

func wavFileExt(format, channels, rate, bits, align int, data []byte, extensible bool) []byte {
	var fmtChunk bytes.Buffer
	tag := format
	if extensible {
		tag = wavExtensible
	}
	_ = binary.Write(&fmtChunk, binary.LittleEndian, []uint16{uint16(tag), uint16(channels)})
	_ = binary.Write(&fmtChunk, binary.LittleEndian, []uint32{uint32(rate), uint32(rate * align)})
	_ = binary.Write(&fmtChunk, binary.LittleEndian, []uint16{uint16(align), uint16(bits)})
	if extensible {
		_ = binary.Write(&fmtChunk, binary.LittleEndian, []uint16{22, uint16(bits)})
		_ = binary.Write(&fmtChunk, binary.LittleEndian, uint32(3))
		_ = binary.Write(&fmtChunk, binary.LittleEndian, uint16(format))
		fmtChunk.Write([]byte{0, 0, 0, 0, 0x10, 0, 0x80, 0, 0, 0xAA, 0, 0x38, 0x9B, 0x71})
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(4+8+fmtChunk.Len()+8+len(data)))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(fmtChunk.Len()))
	b.Write(fmtChunk.Bytes())
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(data)))
	b.Write(data)
	return b.Bytes()
}

func TestMP3IsDecoded(t *testing.T) {
	s, err := Read(read(t, "tone-440.mp3"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if s.Rate != 22050 {
		t.Errorf("rate %d", s.Rate)
	}
	if d := s.Duration(); d < 450*time.Millisecond || d > 650*time.Millisecond {
		t.Errorf("duration %v", d)
	}
	mid := Signal{Rate: s.Rate, Samples: s.Samples[2205 : 2205+6615]}
	// go-mp3 mixes to stereo and this package back to mono: the level stays
	if got := level(mid, 440); math.Abs(got-DB(0.5)) > 0.5 {
		t.Errorf("440 Hz at %.2f dB, want %.2f", got, DB(0.5))
	}
	if _, err := Read(read(t, "tone-440.mp3"), 100*time.Millisecond); !errors.Is(err, ErrTooLong) {
		t.Errorf("limit: %v", err)
	}
}

func TestEncodeWritesEveryFormatOfTheSameSound(t *testing.T) {
	s := sine(22050, 1000, -10, 500*time.Millisecond)
	e := Encode(s)
	if e.DurationMS != 500 {
		t.Errorf("duration %d ms", e.DurationMS)
	}
	if n := len(e.Files[FormatULaw]); n != 4000 {
		t.Errorf("ulaw %d bytes", n)
	}
	if n := len(e.Files[FormatG722]); n != 4000 {
		t.Errorf("g722 %d bytes", n)
	}
	decoded := map[string]Signal{
		FormatULaw:  {Rate: 8000, Samples: Float(mapBytes(e.Files[FormatULaw], ULawLinear))},
		FormatALaw:  {Rate: 8000, Samples: Float(mapBytes(e.Files[FormatALaw], ALawLinear))},
		FormatG722:  {Rate: 16000, Samples: Float(NewG722Decoder().Decode(nil, e.Files[FormatG722]))},
		FormatSLN16: DecodeSLN16(e.Files[FormatSLN16]),
	}
	for name, d := range decoded {
		mid := Signal{Rate: d.Rate, Samples: d.Samples[d.Rate/20 : len(d.Samples)-d.Rate/20]}
		if got := level(mid, 1000); math.Abs(got+10) > 0.3 {
			t.Errorf("%s: 1 kHz at %.2f dB, want -10", name, got)
		}
	}
}

func mapBytes(b []byte, f func(byte) int16) []int16 {
	out := make([]int16, len(b))
	for i, v := range b {
		out[i] = f(v)
	}
	return out
}
