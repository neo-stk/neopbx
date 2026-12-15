package main

// The Android emulator's audio (#853). Between the app and PulseAudio the
// emulator drops blocks of audio and plays the rest a little fast or slow
// when the runner is busy: the microphone's tone arrives as clean blocks
// with silence between them, and the speaker's tone wobbles by up to
// 40 Hz around its frequency. The strict check, a tone in every block of
// 200 ms in a row, then fails although the app carries the right audio
// both ways, and passes on the next run.
//
// With CALL_ENGINE_EMULATOR_AUDIO=1 (the Android scripts set it), a check of
// audio through the emulator also passes when a window of one second shows
// the tone the way the emulator delivers it:
//
//   - at least half of the blocks are audible: an app that sends or plays
//     nothing fails;
//   - in at least 80 % of the audible blocks the strongest frequency is
//     within 50 Hz of the tone: an app that sends another tone (the other
//     party's, or its own back) or noise fails. The app's tone (2200 Hz)
//     is 200 Hz from the nearest other test tone (2000 Hz): at 2700 Hz, the
//     next tone 100 Hz away took the spread of a cut-off block for a mix;
//   - another test tone is in at most 10 % of the audible blocks: an app
//     that mixes the other party's tone in fails.
//
// The newest block must be fresh, so audio that stopped does not pass.

import (
	"context"
	"fmt"
	"math"
	"os"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

const (
	emulatorWindow      = 50 // 1 s
	emulatorMinAudible  = 0.5
	emulatorMinNear     = 0.8
	emulatorNearHz      = 50.0
	emulatorMaxOther    = 0.1
	emulatorFreshBlocks = 200 * time.Millisecond
)

func emulatorAudio() bool { return os.Getenv("CALL_ENGINE_EMULATOR_AUDIO") == "1" }

// blockVerdict is what one block shows, worked out once per block: the
// peak search runs 641 Goertzel filters.
type blockVerdict struct {
	audible bool
	near    bool
	other   bool
}

// toneJudge applies the emulator rule to blocks as they come.
type toneJudge struct {
	rate   float64
	target float64
	known  []float64
	mu     sync.Mutex
	seen   map[time.Time]blockVerdict
}

func newToneJudge(rate, target float64) *toneJudge {
	return &toneJudge{rate: rate, target: target, known: phonefarm.Tones, seen: map[time.Time]blockVerdict{}}
}

func (j *toneJudge) verdict(b keptBlock) blockVerdict {
	if v, ok := j.seen[b.at]; ok {
		return v
	}
	v := blockVerdict{audible: blockRMS(b.samples) >= silenceRMS}
	if v.audible {
		peak, _ := peakFrequency(b.samples, j.rate)
		v.near = math.Abs(peak-j.target) <= emulatorNearHz
		for _, t := range j.known {
			if math.Abs(t-j.target) < 1 {
				continue
			}
			if toneShare(b.samples, j.rate, t) > otherShare {
				v.other = true
				break
			}
		}
	}
	j.seen[b.at] = v
	return v
}

// heard reports whether the last second of blocks shows the tone, and a
// summary for the error message.
func (j *toneJudge) heard(blocks []keptBlock, now time.Time) (bool, string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(blocks) < emulatorWindow {
		return false, fmt.Sprintf("%d blocks", len(blocks))
	}
	w := blocks[len(blocks)-emulatorWindow:]
	if now.Sub(w[len(w)-1].at) > emulatorFreshBlocks {
		return false, "no fresh audio"
	}
	keep := make(map[time.Time]blockVerdict, emulatorWindow)
	audible, near, other := 0, 0, 0
	for _, b := range w {
		v := j.verdict(b)
		keep[b.at] = v
		if !v.audible {
			continue
		}
		audible++
		if v.near {
			near++
		}
		if v.other {
			other++
		}
	}
	j.seen = keep
	summary := fmt.Sprintf("last second: %d of %d blocks audible, %d of them at %.0f Hz, %d with another test tone",
		audible, len(w), near, j.target, other)
	ok := float64(audible) >= emulatorMinAudible*float64(len(w)) &&
		float64(near) >= emulatorMinNear*float64(audible) &&
		float64(other) <= emulatorMaxOther*float64(audible)
	return ok, summary
}

// throughEmulator waits for strict, the usual check, or for the emulator
// rule on the blocks blocks returns, whichever passes first. Without
// CALL_ENGINE_EMULATOR_AUDIO=1 it is strict alone.
func throughEmulator(ctx context.Context, target float64, strict func(context.Context) error,
	blocks func() ([]keptBlock, int)) error {
	if !emulatorAudio() {
		return strict(ctx)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	strictErr := make(chan error, 1)
	go func() { strictErr <- strict(ctx) }()

	var judge *toneJudge
	last := ""
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-strictErr:
			if err == nil {
				return nil
			}
			if ctx.Err() == nil {
				// The strict check failed at once (two tones heard):
				// that is a fault the emulator does not cause
				return err
			}
			return fmt.Errorf("%w; %s", err, last)
		case <-tick.C:
			bs, rate := blocks()
			if rate == 0 {
				continue
			}
			if judge == nil {
				judge = newToneJudge(float64(rate), target)
			}
			ok, summary := judge.heard(bs, time.Now())
			last = summary
			if ok {
				fmt.Fprintf(os.Stderr, "asterisk_test: %.0f Hz heard through the emulator (%s)\n", target, summary)
				return nil
			}
		case <-ctx.Done():
			err := <-strictErr
			if err == nil {
				return nil
			}
			return fmt.Errorf("%w; %s", err, last)
		}
	}
}
