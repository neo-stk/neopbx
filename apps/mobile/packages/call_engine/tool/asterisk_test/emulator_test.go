package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// blocksOf lays out a second and a half of blocks that end now, made by
// gen(i) for block i.
func blocksOf(gen func(i int) []int16) []keptBlock {
	n := 75
	now := time.Now()
	out := make([]keptBlock, n)
	for i := range n {
		out[i] = keptBlock{at: now.Add(-time.Duration(n-1-i) * 20 * time.Millisecond), samples: gen(i)}
	}
	return out
}

func silent() []int16 { return make([]int16, blockSamples) }

func noise(seed *uint32) []int16 {
	block := make([]int16, blockSamples)
	for i := range block {
		*seed ^= *seed << 13
		*seed ^= *seed >> 17
		*seed ^= *seed << 5
		block[i] = int16(int32(*seed%8000) - 4000)
	}
	return block
}

// mixed is tone a with tone b under it at share of a's level.
func mixed(a, b, share float64) []int16 {
	x, y := synthBlock(a, toneAmp/2), synthBlock(b, toneAmp/2*share)
	for i := range x {
		x[i] += y[i]
	}
	return x
}

// The patterns of the failed runs of #853 pass, and what a broken app
// sends does not.
func TestTheEmulatorRuleTakesDropsAndWobbleButNotABrokenApp(t *testing.T) {
	var seed uint32 = 0x2468ace1
	wobble := []float64{-35, -20, 0, 15, 30, 10, -25}
	cases := []struct {
		name   string
		target float64
		block  func(i int) []int16
		want   bool
	}{
		{"clean tone", 2700, func(int) []int16 { return synthBlock(2700, toneAmp) }, true},
		{"microphone cuts out five milliseconds into a block", engineToneHz, func(index int) []int16 {
			block := synthBlock(engineToneHz, toneAmp)
			if index%5 == 0 {
				clear(block[blockSamples/4:])
			}
			return block
		}, true},
		{"phone B under the microphone", engineToneHz, func(int) []int16 { return mixed(engineToneHz, phoneBToneHz, 0.5) }, false},
		// The microphone of run 48156188395: tone blocks, then silence
		{"tone with dropouts", 2700, func(i int) []int16 {
			if i%5 >= 3 {
				return silent()
			}
			return synthBlock(2700, toneAmp)
		}, true},
		// Its speaker: the tone 35 Hz off either way
		{"wobbling tone", 1550, func(i int) []int16 { return synthBlock(1550+wobble[i%len(wobble)], toneAmp) }, true},
		{"silence", 2700, func(int) []int16 { return silent() }, false},
		{"mostly silence", 2700, func(i int) []int16 {
			if i%5 == 0 {
				return synthBlock(2700, toneAmp)
			}
			return silent()
		}, false},
		{"the other party's tone", 2700, func(int) []int16 { return synthBlock(1550, toneAmp) }, false},
		{"the next test tone", 2700, func(int) []int16 { return synthBlock(2800, toneAmp) }, false},
		{"both tones", 2700, func(int) []int16 { return mixed(2700, 1550, 1) }, false},
		// The strongest frequency is right, but the other party is in it
		{"the other party's tone under it", 2700, func(int) []int16 { return mixed(2700, 1550, 0.5) }, false},
		// 150 Hz off and no test tone: the wrong sound, not a wobble
		{"a tone 150 Hz off", 2700, func(int) []int16 { return synthBlock(2550, toneAmp) }, false},
		{"noise", 2700, func(int) []int16 { return noise(&seed) }, false},
	}
	for _, c := range cases {
		j := newToneJudge(audioRate, c.target)
		got, summary := j.heard(blocksOf(c.block), time.Now())
		if got != c.want {
			t.Errorf("%s: heard %v, want %v (%s)", c.name, got, c.want, summary)
		}
	}

	// Audio that stopped half a second ago is not heard now
	j := newToneJudge(audioRate, 2700)
	if ok, summary := j.heard(blocksOf(func(int) []int16 { return synthBlock(2700, toneAmp) }), time.Now().Add(500*time.Millisecond)); ok {
		t.Errorf("stale tone heard (%s)", summary)
	}
}

// Without CALL_ENGINE_EMULATOR_AUDIO=1 the strict check alone decides;
// with it, the emulator rule can pass where the strict check would not,
// and an error names what the last second showed.
func TestThroughEmulatorIsStrictUnlessSwitchedOn(t *testing.T) {
	dropouts := blocksOf(func(i int) []int16 {
		if i%5 >= 3 {
			return silent()
		}
		return synthBlock(2700, toneAmp)
	})
	fresh := func() ([]keptBlock, int) {
		// Move the blocks so the newest is always new
		shift := time.Since(dropouts[len(dropouts)-1].at)
		out := make([]keptBlock, len(dropouts))
		for i, b := range dropouts {
			out[i] = keptBlock{at: b.at.Add(shift), samples: b.samples}
		}
		return out, audioRate
	}
	strictFails := func(ctx context.Context) error {
		<-ctx.Done()
		return errors.New("did not hear only 2700 Hz")
	}

	t.Setenv("CALL_ENGINE_EMULATOR_AUDIO", "")
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	if err := throughEmulator(ctx, 2700, strictFails, fresh); err == nil {
		t.Fatal("passed without the switch")
	}

	t.Setenv("CALL_ENGINE_EMULATOR_AUDIO", "1")
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	if err := throughEmulator(ctx2, 2700, strictFails, fresh); err != nil {
		t.Fatalf("the emulator rule did not pass dropouts: %v", err)
	}

	silence := func() ([]keptBlock, int) {
		return blocksOf(func(int) []int16 { return silent() }), audioRate
	}
	ctx3, cancel3 := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel3()
	err := throughEmulator(ctx3, 2700, strictFails, silence)
	if err == nil || !strings.Contains(err.Error(), "0 of 50 blocks audible") {
		t.Fatalf("silence: %v", err)
	}
}
