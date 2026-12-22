package main

import (
	"context"
	"io"
	"math"
	"testing"
	"time"
)

func synthBlock(freqHz, amp float64) []int16 {
	out := make([]int16, blockSamples)
	for i := range blockSamples {
		t := float64(i) / audioRate
		out[i] = int16(math.Round(amp * math.Sin(2*math.Pi*freqHz*t)))
	}
	return out
}

func TestSpeakerAnalyserToneAndSilence(t *testing.T) {
	a := newSpeakerAnalyser()
	for range stableBlocks {
		a.push(synthBlock(1550, toneAmp), time.Now())
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := a.HearsOnly(ctx, 1550); err != nil {
		t.Fatalf("expected 1550 Hz: %v", err)
	}

	shortCtx, shortCancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer shortCancel()
	if err := a.HearsOnly(shortCtx, 1700); err == nil {
		t.Fatal("expected mismatch for 1700 Hz while playing 1550 Hz")
	}

	for range stableBlocks {
		a.push(make([]int16, blockSamples), time.Now())
	}
	if err := a.HearsSilence(ctx); err != nil {
		t.Fatalf("expected silence: %v", err)
	}
}

func TestSpeakerAnalyserToneBurstAndAudio(t *testing.T) {
	a := newSpeakerAnalyser()
	before := time.Now().Add(-time.Second)
	// Old frames of the ring-back frequency must not count.
	for range 20 {
		a.push(synthBlock(425, toneAmp), before)
	}
	since := time.Now()
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer shortCancel()
	if err := a.HearsToneBurst(shortCtx, since, 425, 15); err == nil {
		t.Fatal("frames from before since counted as ring-back")
	}

	// A run that is too short, then silence, is no ring-back either.
	for range 10 {
		a.push(synthBlock(425, toneAmp), time.Now())
	}
	for range 5 {
		a.push(make([]int16, blockSamples), time.Now())
	}
	shortCtx2, shortCancel2 := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer shortCancel2()
	if err := a.HearsToneBurst(shortCtx2, since, 425, 15); err == nil {
		t.Fatal("a 200 ms burst counted as a 300 ms one")
	}

	// Another frequency is not ring-back but is audio.
	for range 20 {
		a.push(synthBlock(1550, toneAmp), time.Now())
	}
	shortCtx3, shortCancel3 := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer shortCancel3()
	if err := a.HearsToneBurst(shortCtx3, since, 425, 15); err == nil {
		t.Fatal("1550 Hz counted as 425 Hz ring-back")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := a.HearsAudio(ctx, since, 15); err != nil {
		t.Fatalf("expected audio: %v", err)
	}

	for range 16 {
		a.push(synthBlock(425, toneAmp), time.Now())
	}
	if err := a.HearsToneBurst(ctx, since, 425, 15); err != nil {
		t.Fatalf("expected a ring-back burst: %v", err)
	}
}

func TestHearsAudioAcrossShortGaps(t *testing.T) {
	push := func(a *speakerAnalyser, loud, silent int) {
		for range 6 {
			for range loud {
				a.push(synthBlock(280, toneAmp), time.Now())
			}
			for range silent {
				a.push(make([]int16, blockSamples), time.Now())
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	// A voicemail with an underrun after every 200 ms
	a := newSpeakerAnalyser()
	since := time.Now()
	push(a, 10, 3)
	if err := a.HearsAudio(ctx, since, ringBlocks); err != nil {
		t.Fatalf("a voicemail with short gaps: %v", err)
	}
	// Clicks far apart are no sound that plays
	a = newSpeakerAnalyser()
	since = time.Now()
	push(a, 5, 20)
	if err := a.HearsAudio(ctx, since, ringBlocks); err == nil {
		t.Fatal("clicks 400 ms apart counted as audio")
	}
}

func TestToneBurstUnderOtherSound(t *testing.T) {
	a := newSpeakerAnalyser()
	since := time.Now()
	mixed := func() []int16 {
		tone := synthBlock(425, toneAmp)
		under := synthBlock(1100, toneAmp*0.8)
		out := make([]int16, len(tone))
		for i := range tone {
			out[i] = tone[i]/2 + under[i]/2
		}
		return out
	}
	for range 16 {
		a.push(mixed(), time.Now())
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := a.HearsToneBurst(ctx, since, 425, 15); err != nil {
		t.Fatalf("425 Hz strongest under other sound: %v", err)
	}
	if peak, _ := peakFrequency(synthBlock(1550, toneAmp), audioRate); peak < 1530 || peak > 1570 {
		t.Fatalf("peak of 1550 Hz: %.0f", peak)
	}
}

func TestToneBurstRejectsNeighbourBinsAndBroadbandNoise(t *testing.T) {
	// 400 Hz and 450 Hz are exact 50 Hz DFT bins adjacent to 425 Hz (zeros of 425 Hz Goertzel);
	// neither may pass as 425 Hz ring-back.
	for _, wrongHz := range []float64{400, 450} {
		a := newSpeakerAnalyser()
		since := time.Now()
		for range 20 {
			a.push(synthBlock(wrongHz, toneAmp), time.Now())
		}
		shortCtx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
		err := a.HearsToneBurst(shortCtx, since, 425, 15)
		cancel()
		if err == nil {
			t.Fatalf("%.0f Hz falsely passed as 425 Hz ring-back", wrongHz)
		}
	}

	// Broadband pseudo-random noise well above silenceRMS must not pass HearsToneBurst.
	a := newSpeakerAnalyser()
	since := time.Now()
	var seed uint32 = 0x12345678
	for range 20 {
		block := make([]int16, blockSamples)
		for i := range block {
			seed ^= seed << 13
			seed ^= seed >> 17
			seed ^= seed << 5
			block[i] = int16(int32(seed%8000) - 4000)
		}
		a.push(block, time.Now())
	}
	shortCtx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if err := a.HearsToneBurst(shortCtx, since, 425, 15); err == nil {
		t.Fatal("broadband noise falsely passed as 425 Hz ring-back")
	}
}

func TestToneBurstHandlesEmulatorResamplingJitterAndRejectsChoppedClicks(t *testing.T) {
	// QEMU's 44.1 kHz PulseAudio resampling and software-rendering stalls can
	// bend a 20 ms window's apparent peak by up to 20 Hz and insert 40-60 ms
	// (2-3 frame) zero-fill underruns inside a 1 s ring-back burst.
	a := newSpeakerAnalyser()
	since := time.Now()
	mixedShifted := func(freq float64) []int16 {
		tone := synthBlock(freq, toneAmp)
		under := synthBlock(1100, toneAmp*0.85)
		out := make([]int16, len(tone))
		for i := range tone {
			out[i] = tone[i]/2 + under[i]/2
		}
		return out
	}
	for i := range 20 {
		if i == 7 || i == 8 || i == 15 || i == 16 || i == 17 {
			// Two multi-frame (40 ms and 60 ms) DMA underruns mid-burst, leaving 15 tone frames.
			a.push(make([]int16, blockSamples), time.Now())
			continue
		}
		hz := 425.0
		if i%3 == 1 {
			hz = 405.0
		} else if i%3 == 2 {
			hz = 445.0
		}
		a.push(mixedShifted(hz), time.Now())
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := a.HearsToneBurst(ctx, since, 425, 15); err != nil {
		t.Fatalf("expected jittered 425 Hz burst with multi-frame emulator underruns to pass: %v", err)
	}

	// Alternating 20 ms clicks separated by silence must never accumulate a burst.
	chopped := newSpeakerAnalyser()
	sinceChopped := time.Now()
	for range 20 {
		chopped.push(synthBlock(425, toneAmp), time.Now())
		chopped.push(make([]int16, blockSamples), time.Now())
	}
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer shortCancel()
	if err := chopped.HearsToneBurst(shortCtx, sinceChopped, 425, 15); err == nil {
		t.Fatal("alternating 20 ms clicks falsely passed as a continuous 300 ms burst")
	}

	// Two separate short bursts separated by > 120 ms (7 silent frames) must not merge.
	split := newSpeakerAnalyser()
	sinceSplit := time.Now()
	for range 8 {
		split.push(synthBlock(425, toneAmp), time.Now())
	}
	for range 7 {
		split.push(make([]int16, blockSamples), time.Now())
	}
	for range 8 {
		split.push(synthBlock(425, toneAmp), time.Now())
	}
	shortCtx2, shortCancel2 := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer shortCancel2()
	if err := split.HearsToneBurst(shortCtx2, sinceSplit, 425, 15); err == nil {
		t.Fatal("two short bursts separated by 140 ms silence falsely merged")
	}
}

func TestWriteToneStreamMaintainsPhaseContinuousLead(t *testing.T) {
	a := newSpeakerAnalyser()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		writeToneStream(ctx, pw, 2700)
	}()
	go func() {
		defer pr.Close()
		a.readFrom(ctx, pr)
	}()
	if err := a.HearsOnly(ctx, 2700); err != nil {
		t.Fatalf("expected continuous 2700 Hz stream from writeToneStream: %v", err)
	}
}
