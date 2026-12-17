package phonefarm

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// Thresholds of the audio checks. Shares are fractions of a block's energy.
const (
	// silenceRMS is the level below which a block counts as silence, about
	// -47 dBFS. Decoded G.711 silence is 0 (mu-law) or 8 (A-law).
	silenceRMS = 150
	// presentShare is the least share of a tone that Hears accepts. Two
	// mixed tones of equal level give 0.5 each, three give a third each.
	presentShare = 0.25
	// onlyShare is the least share HearsOnly wants of its tone.
	onlyShare = 0.8
	// otherShare is the most share HearsOnly allows of any other table tone.
	otherShare = 0.05
	// unknownShare is the most share of all table tones together in a block
	// that counts as unknown audio (music, a prompt).
	unknownShare = 0.5
	// keepFrames is how much received audio the analyser keeps, in blocks.
	keepFrames = 250
)

// frame is one analysis block of received audio (20 ms).
type frame struct {
	at      time.Time
	samples []int16
	level   float64
}

// analyser keeps the last few seconds of received audio in 20 ms blocks and
// lets callers wait for conditions on it. It also detects in-band DTMF.
type analyser struct {
	rate   float64
	block  int
	window int // blocks a condition must hold to count as stable

	mu      sync.Mutex
	changed chan struct{}
	pending []int16
	frames  []frame
	known   []float64 // tones of other phones, for HearsOnly and unknown audio

	inbandDigits []rune
	dtmfCand     rune
	dtmfRun      int
	dtmfLatched  rune
}

func newAnalyser(rate int, window int) *analyser {
	if window <= 0 {
		window = 10
	}
	return &analyser{
		rate:    float64(rate),
		block:   rate / 50,
		window:  window,
		changed: make(chan struct{}),
		known:   Tones,
	}
}

// push adds decoded samples that arrived at time at.
func (a *analyser) push(samples []int16, at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pending = append(a.pending, samples...)
	added := false
	for len(a.pending) >= a.block {
		s := make([]int16, a.block)
		copy(s, a.pending[:a.block])
		a.pending = a.pending[a.block:]
		f := frame{at: at, samples: s, level: rms(s)}
		a.frames = append(a.frames, f)
		if len(a.frames) > keepFrames {
			a.frames = a.frames[len(a.frames)-keepFrames:]
		}
		a.detectInband(f)
		added = true
	}
	if added {
		close(a.changed)
		a.changed = make(chan struct{})
	}
}

// detectInband looks for a DTMF key in a block. A key counts once it is seen
// in two blocks in a row, and again only after a block without it.
func (a *analyser) detectInband(f frame) {
	key := rune(0)
	if f.level >= silenceRMS {
		bl, bh := -1, -1
		var sl, sh float64
		for i, fr := range dtmfLow {
			if s := toneShare(f.samples, a.rate, fr); s > sl {
				sl, bl = s, i
			}
		}
		for i, fr := range dtmfHigh {
			if s := toneShare(f.samples, a.rate, fr); s > sh {
				sh, bh = s, i
			}
		}
		if sl >= 0.25 && sh >= 0.25 && sl+sh >= 0.7 {
			key = dtmfKeys[bl][bh]
		}
	}
	if key == 0 {
		a.dtmfCand, a.dtmfRun, a.dtmfLatched = 0, 0, 0
		return
	}
	if key == a.dtmfCand {
		a.dtmfRun++
	} else {
		a.dtmfCand, a.dtmfRun = key, 1
	}
	if a.dtmfRun >= 2 && a.dtmfLatched != key {
		a.dtmfLatched = key
		a.inbandDigits = append(a.inbandDigits, key)
	}
}

// wait calls check with the kept frames whenever new audio arrives (and at
// least every 20 ms, so time-based conditions work without audio) until it
// reports done or an error, or ctx ends. On a timeout the error carries the
// description of what was heard.
func (a *analyser) wait(ctx context.Context, what string, check func(frames []frame, now time.Time) (bool, error)) error {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		a.mu.Lock()
		frames := a.frames
		ch := a.changed
		done, err := check(frames, time.Now())
		var heard string
		if !done && err == nil && ctx.Err() != nil {
			heard = a.describeLocked(time.Now())
		}
		a.mu.Unlock()
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if heard != "" {
			return fmt.Errorf("%s: %w; heard %s", what, ctx.Err(), heard)
		}
		select {
		case <-ch:
		case <-tick.C:
		case <-ctx.Done():
		}
	}
}

// freshLimit is how old the newest block may be for the audio to count as
// what the phone hears now: five packet times, room for jitter.
const freshLimit = 100 * time.Millisecond

// recent returns the last n frames if there are n of them, all arrived
// within the stable window before now (with slack for jitter) and the newest
// is fresh. Otherwise it returns nil: the audio is too old to say anything
// about now, such as a tone that stopped a moment ago.
func (a *analyser) recent(frames []frame, now time.Time, n int) []frame {
	if len(frames) < n {
		return nil
	}
	last := frames[len(frames)-n:]
	limit := time.Duration(n)*20*time.Millisecond + 150*time.Millisecond
	if now.Sub(last[0].at) > limit || now.Sub(last[n-1].at) > freshLimit {
		return nil
	}
	return last
}

// describeLocked summarises the last stable window for error messages.
func (a *analyser) describeLocked(now time.Time) string {
	if len(a.frames) == 0 {
		return "no audio at all"
	}
	age := now.Sub(a.frames[len(a.frames)-1].at)
	if len(a.frames) < a.window || age > time.Duration(a.window)*20*time.Millisecond {
		return fmt.Sprintf("no audio for %d ms", age.Milliseconds())
	}
	last := a.frames[len(a.frames)-a.window:]
	stale := ""
	if age > freshLimit {
		stale = fmt.Sprintf(", ended %d ms ago", age.Milliseconds())
	}
	var level float64
	shares := make([]float64, len(a.known))
	for _, f := range last {
		level += f.level
		for i, t := range a.known {
			shares[i] += toneShare(f.samples, a.rate, t)
		}
	}
	level /= float64(len(last))
	if level < silenceRMS {
		return fmt.Sprintf("silence (%.0f dBFS)%s", dbfs(level), stale)
	}
	var parts []string
	var sum float64
	for i, t := range a.known {
		s := shares[i] / float64(len(last))
		sum += s
		if s >= 0.02 {
			parts = append(parts, fmt.Sprintf("%.0f Hz %.0f%%", t, s*100))
		}
	}
	// Audio no known tone explains is named from a fifth of the energy
	// on, with its strongest frequencies
	if 1-sum >= 0.2 {
		other := fmt.Sprintf("other audio %.0f%%", (1-sum)*100)
		if peaks := a.otherPeaks(last); peaks != "" {
			other += " (" + peaks + ")"
		}
		parts = append(parts, other)
	}
	return fmt.Sprintf("%s at %.0f dBFS%s", strings.Join(parts, ", "), dbfs(level), stale)
}

// otherPeaks names the strongest frequencies of the audio that is no
// known tone, in 25 Hz steps from 100 to 3975 Hz, so a failure says what
// the other audio was: a ringing tone, music, another phone's tone off
// its table. Up to three local peaks of 3 % or more, strongest first.
func (a *analyser) otherPeaks(frames []frame) string {
	type bin struct{ hz, share float64 }
	var bins []bin
	for hz := 100.0; hz < 4000 && hz < a.rate/2; hz += 25 {
		var s float64
		for _, f := range frames {
			s += toneShare(f.samples, a.rate, hz)
		}
		bins = append(bins, bin{hz, s / float64(len(frames))})
	}
	near := func(hz float64) bool {
		for _, t := range a.known {
			if math.Abs(t-hz) < 60 {
				return true
			}
		}
		return false
	}
	var peaks []bin
	for i, b := range bins {
		if b.share < 0.03 || near(b.hz) {
			continue
		}
		if (i > 0 && bins[i-1].share > b.share) || (i+1 < len(bins) && bins[i+1].share >= b.share) {
			continue
		}
		peaks = append(peaks, b)
	}
	sort.Slice(peaks, func(i, j int) bool { return peaks[i].share > peaks[j].share })
	var out []string
	for i, p := range peaks {
		if i == 3 {
			break
		}
		out = append(out, fmt.Sprintf("%.0f Hz %.0f%%", p.hz, p.share*100))
	}
	return strings.Join(out, ", ")
}

func dbfs(level float64) float64 {
	if level <= 0 {
		return -96
	}
	return 20 * math.Log10(level/32768)
}

// hears waits until freq is present in every block of a stable window.
func (a *analyser) hears(ctx context.Context, who string, freq float64) error {
	return a.wait(ctx, fmt.Sprintf("%s did not hear %.0f Hz", who, freq), func(frames []frame, now time.Time) (bool, error) {
		last := a.recent(frames, now, a.window)
		if last == nil {
			return false, nil
		}
		for _, f := range last {
			if f.level < silenceRMS || toneShare(f.samples, a.rate, freq) < presentShare {
				return false, nil
			}
		}
		return true, nil
	})
}

// hearsOnly waits until freq is present and no other table tone is, for a
// stable window. It fails at once when freq is heard together with another
// table tone for a stable window.
func (a *analyser) hearsOnly(ctx context.Context, who string, freq float64) error {
	return a.wait(ctx, fmt.Sprintf("%s did not hear only %.0f Hz", who, freq), func(frames []frame, now time.Time) (bool, error) {
		last := a.recent(frames, now, a.window)
		if last == nil {
			return false, nil
		}
		clean := true
		mixed := map[float64]int{}
		for _, f := range last {
			if f.level < silenceRMS || toneShare(f.samples, a.rate, freq) < presentShare {
				return false, nil
			}
			if toneShare(f.samples, a.rate, freq) < onlyShare {
				clean = false
			}
			for _, t := range a.known {
				if t == freq {
					continue
				}
				if toneShare(f.samples, a.rate, t) >= otherShare {
					clean = false
					mixed[t]++
				}
			}
		}
		for t, n := range mixed {
			if n == len(last) {
				return false, fmt.Errorf("%s hears %.0f Hz but also %.0f Hz", who, freq, t)
			}
		}
		return clean, nil
	})
}

// stopsHearing waits until a whole window after the call has none of freq,
// for a party that left a conference.
func (a *analyser) stopsHearing(ctx context.Context, who string, freq float64) error {
	start := time.Now()
	return a.wait(ctx, fmt.Sprintf("%s still hears %.0f Hz", who, freq), func(frames []frame, now time.Time) (bool, error) {
		last := a.recent(frames, now, a.window)
		if last == nil || last[0].at.Before(start) {
			return false, nil
		}
		for _, f := range last {
			if f.level >= silenceRMS && toneShare(f.samples, a.rate, freq) >= otherShare {
				return false, nil
			}
		}
		return true, nil
	})
}

// hearsSilence waits until no audible block arrived for a stable window
// that starts after the call to hearsSilence. Missing packets count as
// silence.
func (a *analyser) hearsSilence(ctx context.Context, who string) error {
	start := time.Now()
	span := time.Duration(a.window) * 20 * time.Millisecond
	return a.wait(ctx, fmt.Sprintf("%s did not hear silence", who), func(frames []frame, now time.Time) (bool, error) {
		from := now.Add(-span)
		if from.Before(start) {
			return false, nil
		}
		for i := len(frames) - 1; i >= 0 && !frames[i].at.Before(from); i-- {
			if frames[i].level >= silenceRMS {
				return false, nil
			}
		}
		return true, nil
	})
}

// hearsUnknown waits until audio that is not a table tone (music on hold,
// a prompt, a ring-back tone) fills at least half of the blocks of a
// stable window. Such audio pauses, so it does not need every block.
func (a *analyser) hearsUnknown(ctx context.Context, who string) error {
	return a.wait(ctx, fmt.Sprintf("%s did not hear other audio", who), func(frames []frame, now time.Time) (bool, error) {
		n := 2 * a.window
		last := a.recent(frames, now, n)
		if last == nil {
			return false, nil
		}
		count := 0
		for _, f := range last {
			if f.level < silenceRMS {
				continue
			}
			var sum float64
			for _, t := range a.known {
				sum += toneShare(f.samples, a.rate, t)
			}
			if sum < unknownShare {
				count++
			}
		}
		return count >= a.window, nil
	})
}

// inband returns the in-band DTMF keys detected so far.
func (a *analyser) inband() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return string(a.inbandDigits)
}
