package phonefarm

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"
)

// fold maps a frequency to where it lands after sampling at 8 kHz.
func fold(f float64) float64 {
	f = math.Mod(f, 8000)
	if f > 4000 {
		f = 8000 - f
	}
	return f
}

func TestToneTable(t *testing.T) {
	avoid := map[string][]float64{
		"DTMF":          append(dtmfLow[:], dtmfHigh[:]...),
		"call progress": {350, 425, 440, 480, 620},
		"SIT":           {950, 1400, 1800},
		"test tone":     {1000, 1004},
		"fax":           {1100, 2100},
		"2600 Hz":       {2600},
	}
	for i, f := range Tones {
		if math.Mod(f, 50) != 0 {
			t.Errorf("%.0f Hz is not a multiple of 50 Hz", f)
		}
		if f < 1500 || f > 3000 {
			t.Errorf("%.0f Hz is outside 1500 to 3000 Hz", f)
		}
		for name, list := range avoid {
			for _, a := range list {
				if math.Abs(f-a) < 60 {
					t.Errorf("%.0f Hz is within 60 Hz of %s %.0f Hz", f, name, a)
				}
			}
		}
		for j, g := range Tones {
			if i == j {
				continue
			}
			if math.Abs(f-g) < 100 {
				t.Errorf("%.0f Hz and %.0f Hz are closer than 100 Hz", f, g)
			}
			for _, k := range []float64{2, 3} {
				if h := fold(k * f); math.Abs(h-g) < 60 {
					t.Errorf("harmonic %.0f of %.0f Hz lands at %.0f Hz, near %.0f Hz", k, f, h, g)
				}
			}
		}
		for _, k := range []float64{2, 3} {
			for _, d := range avoid["DTMF"] {
				if h := fold(k * f); math.Abs(h-d) < 60 {
					t.Errorf("harmonic %.0f of %.0f Hz lands at %.0f Hz, near DTMF %.0f Hz", k, f, h, d)
				}
			}
		}
	}
}

func TestTonesSurviveTheCodecs(t *testing.T) {
	for _, name := range []Codec{PCMU, PCMA, G722, Opus} {
		codec, err := newAudioCodec(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range Tones {
			o := oscillator{rate: 8000}
			pcm := make([]int16, 160)
			// G.722's predictors and Opus's overlap need a few blocks to settle
			var got []int16
			for range 10 {
				o.fill(pcm, f)
				got = codec.decode(nil, codec.encode(nil, pcm))
			}
			if s := toneShare(got, 8000, f); s < 0.95 {
				t.Errorf("%s: %.0f Hz keeps only %.2f of the energy", name, f, s)
			}
			for _, g := range Tones {
				if g == f {
					continue
				}
				if s := toneShare(got, 8000, g); s > 0.01 {
					t.Errorf("%s: %.0f Hz shows %.3f at %.0f Hz", name, f, s, g)
				}
			}
		}
	}
}

func TestG711RoundTrip(t *testing.T) {
	if linearToULaw(0) != 0xFF {
		t.Errorf("mu-law of 0 is %#x, want 0xff", linearToULaw(0))
	}
	if linearToALaw(0) != 0xD5 {
		t.Errorf("A-law of 0 is %#x, want 0xd5", linearToALaw(0))
	}
	for _, name := range []Codec{PCMU, PCMA} {
		codec, _ := newAudioCodec(name)
		for x := -32768; x <= 32767; x += 7 {
			in := []int16{int16(x)}
			out := codec.decode(nil, codec.encode(nil, in))[0]
			// G.711 keeps about 4 bits of mantissa: the error stays within
			// 1/16 of the value plus the smallest step.
			limit := math.Abs(float64(x))/16 + 40
			if d := math.Abs(float64(out) - float64(x)); d > limit {
				t.Fatalf("%s: %d comes back as %d", name, x, out)
			}
			if x > 64 && out <= 0 || x < -64 && out >= 0 {
				t.Fatalf("%s: %d changes sign to %d", name, x, out)
			}
		}
	}
}

// feed pushes d of audio from gen into the analyser, block by block, with
// arrival times as if it came in real time and ended now.
func feed(a *analyser, d time.Duration, gen func(out []int16)) {
	n := int(d / (20 * time.Millisecond))
	start := time.Now().Add(-d)
	for i := range n {
		buf := make([]int16, 160)
		gen(buf)
		a.push(buf, start.Add(time.Duration(i+1)*20*time.Millisecond))
	}
}

func tone(freqs ...float64) func([]int16) {
	o := &oscillator{rate: 8000}
	return func(out []int16) { o.fill(out, freqs...) }
}

func shortCtx(t *testing.T, d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

func TestAnalyserHears(t *testing.T) {
	a := newAnalyser(8000, 10)
	feed(a, 300*time.Millisecond, tone(Tones[0]))
	if err := a.hears(shortCtx(t, time.Second), "test", Tones[0]); err != nil {
		t.Fatalf("does not hear its tone: %v", err)
	}
	err := a.hears(shortCtx(t, 100*time.Millisecond), "test", Tones[1])
	if err == nil {
		t.Fatal("hears a tone that is not there")
	}
	if !strings.Contains(err.Error(), "1550 Hz") {
		t.Errorf("the error does not say what was heard: %v", err)
	}
}

func TestAnalyserOldAudioDoesNotCount(t *testing.T) {
	a := newAnalyser(8000, 10)
	start := time.Now().Add(-2 * time.Second)
	gen := tone(Tones[0])
	for i := range 20 {
		buf := make([]int16, 160)
		gen(buf)
		a.push(buf, start.Add(time.Duration(i)*20*time.Millisecond))
	}
	if err := a.hears(shortCtx(t, 100*time.Millisecond), "test", Tones[0]); err == nil {
		t.Fatal("audio from two seconds ago counts as heard now")
	}

	// A tone that stopped 150 ms ago is not heard now, although its blocks
	// still fall inside the window and its slack.
	b := newAnalyser(8000, 10)
	end := time.Now().Add(-150 * time.Millisecond)
	for i := range 10 {
		buf := make([]int16, 160)
		gen(buf)
		b.push(buf, end.Add(time.Duration(i-9)*20*time.Millisecond))
	}
	if err := b.hears(shortCtx(t, 50*time.Millisecond), "test", Tones[0]); err == nil {
		t.Fatal("a tone that stopped 150 ms ago counts as heard now")
	}
}

func TestAnalyserHearsOnly(t *testing.T) {
	a := newAnalyser(8000, 10)
	feed(a, 300*time.Millisecond, tone(Tones[2]))
	if err := a.hearsOnly(shortCtx(t, time.Second), "test", Tones[2]); err != nil {
		t.Fatalf("clean tone fails: %v", err)
	}

	mixed := newAnalyser(8000, 10)
	feed(mixed, 300*time.Millisecond, tone(Tones[2], Tones[3]))
	if err := mixed.hears(shortCtx(t, time.Second), "test", Tones[2]); err != nil {
		t.Fatalf("a tone mixed with another is not heard: %v", err)
	}
	err := mixed.hearsOnly(shortCtx(t, time.Second), "test", Tones[2])
	if err == nil || !strings.Contains(err.Error(), "also 2000 Hz") {
		t.Fatalf("mixed audio passes HearsOnly: %v", err)
	}
}

func TestAnalyserSilence(t *testing.T) {
	a := newAnalyser(8000, 10)
	go func() {
		// Audio keeps arriving: silence must not be found.
		gen := tone(Tones[0])
		for range 15 {
			buf := make([]int16, 160)
			gen(buf)
			a.push(buf, time.Now())
			time.Sleep(20 * time.Millisecond)
		}
	}()
	if err := a.hearsSilence(shortCtx(t, 250*time.Millisecond), "test"); err == nil {
		t.Fatal("hears silence while a tone plays")
	}
	// Nothing arrives any more: that is silence.
	if err := a.hearsSilence(shortCtx(t, 2*time.Second), "test"); err != nil {
		t.Fatalf("no packets is not silence: %v", err)
	}
	// Silent packets are silence too.
	b := newAnalyser(8000, 10)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				b.push(make([]int16, 160), time.Now())
			}
		}
	}()
	err := b.hearsSilence(shortCtx(t, 2*time.Second), "test")
	close(stop)
	<-done
	if err != nil {
		t.Fatalf("silent packets are not silence: %v", err)
	}
}

func TestAnalyserOtherAudio(t *testing.T) {
	a := newAnalyser(8000, 10)
	rng := rand.New(rand.NewPCG(1, 2))
	feed(a, 500*time.Millisecond, func(out []int16) {
		for i := range out {
			out[i] = int16(rng.NormFloat64() * 3000)
		}
	})
	if err := a.hearsUnknown(shortCtx(t, time.Second), "test"); err != nil {
		t.Fatalf("noise is not other audio: %v", err)
	}
	b := newAnalyser(8000, 10)
	feed(b, 500*time.Millisecond, tone(Tones[4]))
	if err := b.hearsUnknown(shortCtx(t, 100*time.Millisecond), "test"); err == nil {
		t.Fatal("a table tone counts as other audio")
	}
}

// A failure that heard other audio names its strongest frequencies: a
// phone's tone with a ringing tone (425 Hz) under it says 425 Hz, so a
// red test names what the caller heard besides the other party.
func TestAnalyserNamesTheFrequenciesOfOtherAudio(t *testing.T) {
	a := newAnalyser(8000, 10)
	feed(a, 500*time.Millisecond, tone(Tones[1], 425))
	err := a.hearsOnly(shortCtx(t, 100*time.Millisecond), "outside", Tones[1])
	if err == nil || !strings.Contains(err.Error(), "425 Hz") || !strings.Contains(err.Error(), "1700 Hz") {
		t.Fatalf("the failure says %v, want 1700 Hz and the other audio's 425 Hz", err)
	}
}

func TestAnalyserInbandDTMF(t *testing.T) {
	a := newAnalyser(8000, 10)
	keys := "0123456789*#ABCD"
	o := &oscillator{rate: 8000}
	for _, k := range keys {
		low, high, _ := dtmfFrequencies(k)
		for range dtmfOnTicks {
			buf := make([]int16, 160)
			o.fill(buf, low, high)
			a.push(buf, time.Now())
		}
		for range dtmfGapTicks {
			buf := make([]int16, 160)
			o.fill(buf)
			a.push(buf, time.Now())
		}
	}
	if got := a.inband(); got != keys {
		t.Fatalf("in-band DTMF: got %q, want %q", got, keys)
	}
	// A table tone is not DTMF.
	b := newAnalyser(8000, 10)
	feed(b, time.Second, tone(Tones...))
	if got := b.inband(); got != "" {
		t.Fatalf("table tones read as DTMF %q", got)
	}
}

func TestSDPRoundTrip(t *testing.T) {
	m := &sdpAudio{sessionID: 7, version: 2, addr: []byte{203, 0, 113, 5}, port: 10002, direction: SendOnly, ptime: 20,
		formats: []sdpFormat{{pt: 8, name: "PCMA", clock: 8000}, {pt: 101, name: "telephone-event", clock: 8000}}}
	got, err := parseSDP(m.marshal())
	if err != nil {
		t.Fatal(err)
	}
	if got.addr.String() != "203.0.113.5" || got.port != 10002 || got.direction != SendOnly || got.version != 2 {
		t.Fatalf("parsed %+v", got)
	}
	if len(got.formats) != 2 || got.formats[0].name != "PCMA" || got.formats[1].pt != 101 {
		t.Fatalf("formats %+v", got.formats)
	}
	asterisk := "v=0\r\no=- 1 2 IN IP4 203.0.113.9\r\ns=Asterisk\r\nc=IN IP4 203.0.113.9\r\nt=0 0\r\n" +
		"m=audio 10050 RTP/AVP 0 101\r\na=rtpmap:101 telephone-event/8000\r\na=fmtp:101 0-16\r\na=ptime:20\r\na=inactive\r\n"
	got, err = parseSDP([]byte(asterisk))
	if err != nil {
		t.Fatal(err)
	}
	if got.formats[0].name != "PCMU" || got.direction != Inactive || got.addr.String() != "203.0.113.9" {
		t.Fatalf("parsed %+v", got)
	}
	srtp := strings.Replace(asterisk, "RTP/AVP", "RTP/SAVP", 1) + "a=crypto:2 AES_CM_128_HMAC_SHA1_80 inline:" + strings.Repeat("A", 40) + "\r\n"
	got, _ = parseSDP([]byte(srtp))
	if !got.srtp() || got.unsupported != "" {
		t.Fatalf("SDES offer read as %+v", got)
	}
	if c, ok := pickCrypto(got); !ok || c.tag != 2 || len(c.key) != sdesKeyLen {
		t.Fatalf("crypto %+v", got.crypto)
	}
	dtls, _ := parseSDP([]byte(strings.Replace(asterisk, "RTP/AVP", "UDP/TLS/RTP/SAVPF", 1)))
	if (&Phone{}).mediaProblem(dtls) == "" {
		t.Fatal("a phone on plain RTP takes a DTLS offer")
	}
	if (&Phone{cfg: Config{Media: DTLSSRTP}}).mediaProblem(dtls) == "" {
		t.Fatal("a DTLS phone takes an offer without fingerprint and ICE")
	}
}

// The G.722 port codes and decodes exactly like the C code it comes from
// (Asterisk's codecs/g722 in 8 kHz mode, testdata/g722_reference.txt), and
// every table tone survives a round trip (#7).
func TestG722MatchesTheReference(t *testing.T) {
	b, err := os.ReadFile("testdata/g722_reference.txt")
	if err != nil {
		t.Fatal(err)
	}
	var in []int16
	var codes []byte
	var out []int16
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		var x, c, y int
		if _, err := fmt.Sscanf(line, "%d %d %d", &x, &c, &y); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		in, codes, out = append(in, int16(x)), append(codes, byte(c)), append(out, int16(y))
	}
	g := newG722()
	got := g.encode(nil, in)
	for i := range codes {
		if got[i] != codes[i] {
			t.Fatalf("code %d is %d, the reference says %d", i, got[i], codes[i])
		}
	}
	dec := g.decode(nil, codes)
	for i := range out {
		if dec[i] != out[i] {
			t.Fatalf("decoded sample %d is %d, the reference says %d", i, dec[i], out[i])
		}
	}

	for _, hz := range Tones {
		g := newG722()
		o := oscillator{rate: 8000}
		pcm := make([]int16, 160)
		var got []int16
		// The ADPCM adapts within a few milliseconds; the second second
		// is judged.
		for range 100 {
			o.fill(pcm, hz)
			got = g.decode(nil, g.encode(nil, pcm))
		}
		if s := toneShare(got, 8000, hz); s < 0.95 {
			t.Errorf("%.0f Hz keeps only %.2f of the energy through G.722", hz, s)
		}
		for _, other := range Tones {
			if other != hz && toneShare(got, 8000, other) > 0.01 {
				t.Errorf("%.0f Hz shows %.3f at %.0f Hz through G.722", hz, toneShare(got, 8000, other), other)
			}
		}
	}
}

func TestALatePacketAcrossTheWrapIsNotLost(t *testing.T) {
	for _, c := range []struct {
		seqs []uint16
		lost int
	}{
		{[]uint16{65534, 0, 65535, 1, 2}, 0},
		{[]uint16{65534, 65535, 2, 3}, 2},
		{[]uint16{10, 12, 11, 13}, 0},
	} {
		m := &mediaSession{ssrcs: map[uint32]*ssrcState{}}
		for _, seq := range c.seqs {
			m.countLocked("192.0.2.1:4000", 1, seq)
		}
		if m.stats.PacketsLost != c.lost {
			t.Errorf("%v: %d packets lost, want %d", c.seqs, m.stats.PacketsLost, c.lost)
		}
	}
}
