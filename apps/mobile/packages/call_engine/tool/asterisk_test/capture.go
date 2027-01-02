package main

// What each party heard at a check, kept as files so a failed (or passed)
// audio check can be listened to and read block by block afterwards.
// CALL_ENGINE_AUDIO_DIR names the folder; without it nothing is kept.
//
// For every check and party there are two files: <n>-<step>-<party>.wav
// (mono 16-bit PCM) and <n>-<step>-<party>.csv with one line per 20 ms
// block: when it arrived (ms after the first block), its level in dBFS,
// the share of the expected tone and the strongest frequency with its
// share.

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/phonefarm"
)

type audioKeeper struct {
	dir string
	mu  sync.Mutex
	n   int
}

func newAudioKeeper() *audioKeeper {
	return &audioKeeper{dir: os.Getenv("CALL_ENGINE_AUDIO_DIR")}
}

// keptBlock is one block of a party's audio for the files.
type keptBlock struct {
	at      time.Time
	samples []int16
}

func callBlocks(call *phonefarm.Call) ([]keptBlock, int) {
	if call == nil {
		return nil, 0
	}
	blocks, rate := call.Received()
	out := make([]keptBlock, len(blocks))
	for i, b := range blocks {
		out[i] = keptBlock{at: b.At, samples: b.Samples}
	}
	return out, rate
}

func speakerBlocks(a *speakerAnalyser) ([]keptBlock, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]keptBlock, len(a.frames))
	for i, f := range a.frames {
		out[i] = keptBlock{at: f.at, samples: f.samples}
	}
	return out, int(a.rate)
}

// party is what one side heard at a check and the tone it should hear (0
// for none).
type party struct {
	name   string
	blocks []keptBlock
	rate   int
	want   float64
}

// keep writes the parties' audio of a check. ok says whether the check
// passed; it goes into the file names.
func (k *audioKeeper) keep(step string, ok bool, parties ...party) {
	if k == nil || k.dir == "" {
		return
	}
	k.mu.Lock()
	k.n++
	n := k.n
	k.mu.Unlock()
	if err := os.MkdirAll(k.dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "asterisk_test: audio folder: %v\n", err)
		return
	}
	result := "passed"
	if !ok {
		result = "failed"
	}
	for _, p := range parties {
		if len(p.blocks) == 0 || p.rate == 0 {
			continue
		}
		base := filepath.Join(k.dir, fmt.Sprintf("%02d-%s-%s-%s", n, step, p.name, result))
		if err := os.WriteFile(base+".wav", wav(p.blocks, p.rate), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "asterisk_test: keep audio: %v\n", err)
		}
		if err := os.WriteFile(base+".csv", []byte(blockTable(p)), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "asterisk_test: keep audio: %v\n", err)
		}
	}
}

func wav(blocks []keptBlock, rate int) []byte {
	var n int
	for _, b := range blocks {
		n += len(b.samples)
	}
	out := make([]byte, 44+2*n)
	copy(out[0:], "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(36+2*n))
	copy(out[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(out[16:], 16)
	binary.LittleEndian.PutUint16(out[20:], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:], 1) // mono
	binary.LittleEndian.PutUint32(out[24:], uint32(rate))
	binary.LittleEndian.PutUint32(out[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(out[32:], 2)
	binary.LittleEndian.PutUint16(out[34:], 16)
	copy(out[36:], "data")
	binary.LittleEndian.PutUint32(out[40:], uint32(2*n))
	i := 44
	for _, b := range blocks {
		for _, s := range b.samples {
			binary.LittleEndian.PutUint16(out[i:], uint16(s))
			i += 2
		}
	}
	return out
}

func blockTable(p party) string {
	var b strings.Builder
	fmt.Fprintf(&b, "ms,dbfs,share_%.0f_hz,peak_hz,peak_share\n", p.want)
	start := p.blocks[0].at
	for _, blk := range p.blocks {
		level := blockRMS(blk.samples)
		db := -96.0
		if level > 0 {
			db = 20 * math.Log10(level/32768)
		}
		want := 0.0
		if p.want > 0 {
			want = toneShare(blk.samples, float64(p.rate), p.want)
		}
		peak, share := peakFrequency(blk.samples, float64(p.rate))
		fmt.Fprintf(&b, "%d,%.1f,%.2f,%.0f,%.2f\n", blk.at.Sub(start).Milliseconds(), db, want, peak, share)
	}
	return b.String()
}
