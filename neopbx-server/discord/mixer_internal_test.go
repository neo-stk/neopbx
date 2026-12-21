package discord

import (
	"math"
	"math/rand"
	"slices"
	"testing"
)

// toneOpus encodes n 20 ms frames of a tone the way a Discord client
// sends them: 48 kHz stereo Opus.
func toneOpus(t *testing.T, hz float64, n int) [][]byte {
	t.Helper()
	enc, err := newEncoder()
	if err != nil {
		t.Fatal(err)
	}
	pcm := make([]int16, FrameLen*2)
	var out [][]byte
	phase := 0.0
	for f := 0; f < n; f++ {
		for i := 0; i < FrameLen; i++ {
			v := int16(6000 * math.Sin(phase))
			pcm[2*i], pcm[2*i+1] = v, v
			phase += 2 * math.Pi * hz / SampleRate
		}
		b, err := enc.Encode(pcm, FrameLen)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, append([]byte(nil), b...))
	}
	return out
}

// goertzel is the share of a signal's power at hz.
func goertzel(pcm []int16, hz float64) float64 {
	w := 2 * math.Pi * hz / SampleRate
	coeff := 2 * math.Cos(w)
	var s1, s2, total float64
	for _, x := range pcm {
		f := float64(x)
		total += f * f
		s := f + coeff*s1 - s2
		s2, s1 = s1, s
	}
	if total == 0 {
		return 0
	}
	return (s1*s1 + s2*s2 - coeff*s1*s2) / (total * float64(len(pcm)) / 2)
}

// A speaker whose frames come a little after their time, as on a busy
// server or a jittery network, is played with a little more delay instead
// of being replaced by concealment: their voice stays in the mix (#1136).
func TestASpeakerWhoseFramesComeLateIsStillHeard(t *testing.T) {
	flow := newFlowStats()
	m := newMixer(flow)
	frames := toneOpus(t, 700, 200)
	// Every 200 ms three frames stall and come together with the fourth,
	// as packets do on a busy server or a jittery network.
	deliverAt := func(k int) int {
		if r := k % 10; r >= 6 && r <= 8 {
			return k - r + 9
		}
		return k
	}
	var mixed []int16
	for tick := 0; tick < 220; tick++ {
		for k := range frames {
			if deliverAt(k) == tick {
				m.push("alice", 1, uint16(k), frames[k])
			}
		}
		if pcm := m.next(); pcm != nil && tick > 60 && tick < 190 {
			mixed = append(mixed, pcm...)
		}
	}
	c := flow.counts("alice")
	if c.Late > 2 || c.Decoded < 195 {
		t.Errorf("of 200 frames %d were played and %d came too late and were dropped; %d were made up", c.Decoded, c.Late, c.Concealed)
	}
	if level := goertzel(mixed, 700); level < 0.5 {
		t.Errorf("the speaker's tone is %.3f of what the callers hear; flow %s", level, flow)
	}
}

// A frame that is lost while later ones arrived is skipped: the delay does
// not grow for a lost packet.
func TestALostFrameIsSkipped(t *testing.T) {
	flow := newFlowStats()
	m := newMixer(flow)
	frames := toneOpus(t, 700, 60)
	for i := 0; i < 4; i++ {
		m.push("alice", 1, uint16(i), frames[i])
	}
	for i := 5; i < 60; i++ {
		m.next()
		m.push("alice", 1, uint16(i), frames[i])
	}
	for i := 0; i < 10; i++ {
		m.next()
	}
	c := flow.counts("alice")
	if c.Late != 0 || c.Decoded != 59 {
		t.Errorf("one lost frame: %s", flow)
	}
}

// playout runs a mixer against frames that arrive at fixed times, one tick
// per 20 ms, and returns each tick's delay from a frame's sending to its
// playing in ms (-1 while nothing plays) and what the callers got. at is
// when frame k arrives in ms; negative is lost. period is the sender's
// time between frames in ms.
func playout(t *testing.T, seconds int, period float64, at func(k int) float64) ([]float64, []int16, flowCounts) {
	t.Helper()
	flow := newFlowStats()
	m := newMixer(flow)
	tone := toneOpus(t, 700, 50) // whole periods in a frame: it loops
	ticks := seconds * 50
	arrive := make([][]int, ticks+1)
	for k := 0; float64(k)*period < float64(ticks*FrameMillis); k++ {
		if ms := at(k); ms >= 0 {
			if tick := int(math.Ceil(ms / FrameMillis)); tick <= ticks {
				arrive[tick] = append(arrive[tick], k)
			}
		}
	}
	var delay []float64
	var pcm []int16
	for tick := 0; tick < ticks; tick++ {
		for _, k := range arrive[tick] {
			m.push("alice", 1, uint16(k), tone[k%len(tone)])
		}
		out := m.next()
		pcm = append(pcm, out...)
		if s := m.speakers[1]; out != nil && s != nil {
			delay = append(delay, float64(tick*FrameMillis)-float64(s.next-1)*period)
		} else {
			delay = append(delay, -1)
		}
	}
	return delay, pcm, flow.counts("alice")
}

// median is the median of the delays between two seconds.
func median(delay []float64, from, to int) float64 {
	d := slices.Clone(delay[from*50 : to*50])
	slices.Sort(d)
	return d[len(d)/2]
}

// Delay a stall or a lost packet added is given back while the speaker
// goes on talking for a minute without a pause (#1222).
func TestAddedDelayGoesWhileTheSpeakerKeepsTalking(t *testing.T) {
	clean := func(k int) float64 { return float64(k * 20) }
	stall := func(k int) float64 { // 150 ms at 5 s
		if ms := float64(k * 20); ms < 5000 || ms >= 5150 {
			return ms
		}
		return 5150
	}
	rnd := rand.New(rand.NewSource(1))
	lost, jitter := make([]bool, 4000), make([]float64, 4000)
	for i := range lost {
		lost[i], jitter[i] = rnd.Float64() < 0.2, rnd.Float64()*80
	}
	for _, tc := range []struct {
		name   string
		period float64
		at     func(k int) float64
		most   float64 // the median delay allowed in the last 40 s, ms
		played int     // of the minute's 3000 frames, at least
	}{
		{"clean", 20, clean, 40, 2990},
		{"one stall", 20, stall, 40, 2980},
		{"20 % loss", 20, func(k int) float64 {
			if lost[k] {
				return -1
			}
			return clean(k)
		}, 80, 2300},
		{"jitter to 80 ms", 20, func(k int) float64 { return clean(k) + jitter[k] }, 120, 2950},
		{"sender's clock 0.5 % fast", 19.9, func(k int) float64 { return float64(k) * 19.9 }, 80, 2980},
	} {
		t.Run(tc.name, func(t *testing.T) {
			delay, pcm, c := playout(t, 60, tc.period, tc.at)
			t.Logf("median delay %v ms before 5 s, %v at 6 to 8 s, %v at 20 to 60 s; %+v", median(delay, 1, 5), median(delay, 6, 8), median(delay, 20, 60), c)
			if d := median(delay, 20, 60); d > tc.most {
				t.Errorf("the speaker is still %v ms behind at 20 to 60 s, want at most %v", d, tc.most)
			}
			if c.Decoded < tc.played {
				t.Errorf("only %d frames were played", c.Decoded)
			}
			if tc.name == "one stall" {
				if l := goertzel(pcm[8*SampleRate:12*SampleRate], 700); l < 0.95 {
					t.Errorf("skipping frames damaged the tone: %.3f", l)
				}
			}
		})
	}
}
